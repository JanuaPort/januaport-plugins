//go:build linux

package fetcher

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Startreihenfolge (JanuaPort/januaport#2109): Der Abholer läuft, bevor oder
// während das Gateway den Prüfschlüssel fehlt. Danach darf der Speicherweg
// ohne 12 Minuten Sperre weiterlaufen.
func TestStorageKeyAbsenceEndsWithoutQuarantineAtAdapter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		restart bool
		outage  time.Duration
	}{
		{"same_process", false, 5 * time.Second},
		{"reboot", true, 30 * time.Second},
		{"reboot_thirty_minutes", true, 30 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newStorageFixture(t)
			x.ready()
			seq := x.state().HighestSeq
			key, err := os.ReadFile(x.keyPath)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(x.keyPath); err != nil {
				t.Fatal(err)
			}
			if tc.restart {
				x.f = New(x.f.cfg)
			}
			x.logs.Reset()
			for range 3 {
				x.f.StorageOnce()
				x.failed("fetch_failed")
				if x.state().HighestSeq != seq {
					t.Fatal("sequence lost while the key is missing", x.state().HighestSeq)
				}
			}
			if got := strings.Count(x.logs.String(), "msg=storage_key_missing"); got != 1 {
				t.Fatalf("%d storage_key_missing lines: %s", got, x.logs.String())
			}
			x.advance(tc.outage)
			x.write(x.keyPath, key)
			x.publish()
			x.f.StorageOnce()
			if len(x.state().Approved) != 1 {
				t.Fatalf("quarantine after the same key returned: %+v", x.state())
			}
		})
	}
}

// SEC A3: In der Sperre steht einmal je Beginn storage_quarantine im Log, nicht
// je Takt storage_fetch_failed. Die Entscheidung selbst bleibt unverändert.
func TestStorageQuarantineWarnsOncePerStartAtAdapter(t *testing.T) {
	x := newStorageFixture(t)
	count := func(msg string) int { return strings.Count(x.logs.String(), "level=WARN msg="+msg) }
	tick := func(quarantine, fetch int) {
		t.Helper()
		x.f.StorageOnce()
		x.failed("fetch_failed")
		if count("storage_quarantine") != quarantine || count("storage_fetch_failed") != fetch {
			t.Fatalf("want %d quarantine and %d fetch lines: %s", quarantine, fetch, x.logs.String())
		}
	}
	for range 4 {
		tick(1, 0)
		x.advance(5 * time.Second)
	}
	x.advance(12 * time.Minute)
	x.publish()
	x.f.StorageOnce()
	if len(x.state().Approved) != 1 {
		t.Fatal("no approval after quarantine", x.state())
	}
	// Außerhalb der Sperre warnt jeder Takt wie bisher.
	x.write(x.root+"/speicher/inbox/list.json", []byte("{}"))
	tick(1, 1)
	tick(1, 2)
	// Ein anderer Schlüssel beginnt eine neue Sperre: wieder genau eine Zeile.
	other := newStorageFixture(t)
	b, err := os.ReadFile(other.keyPath)
	if err != nil {
		t.Fatal(err)
	}
	x.write(x.keyPath, b)
	for range 3 {
		tick(2, 2)
	}
}
