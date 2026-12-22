package mediator

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/fetcher"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

// SEC A2 (JanuaPort/januaport#2109): Solange der Schlüssel fehlt, gibt die
// Senke des Vermittlers nichts frei, auch wenn die behaltene Liste noch frisch
// ist. Nach der Rückkehr desselben Schlüssels geht es ohne Sperre weiter.
func TestStorageKeyAbsenceRefusesAtSinkAndRecovers(t *testing.T) {
	for _, mode := range []string{"same_process", "restart"} {
		t.Run(mode, func(t *testing.T) {
			x := newStorageAdapter(t)
			x.approve()
			dialGuard(t, x.e.sock, "key-absence", 2)
			p := x.cached(t)
			if err := x.e.m.pinSource(p).CheckStorage(); err != nil {
				t.Fatal("no approval before the outage", err)
			}
			key, err := os.ReadFile(x.keyPath)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(x.keyPath); err != nil {
				t.Fatal(err)
			}
			if mode == "restart" {
				x.f = fetcher.New(fetcher.Config{StoreDir: x.e.fx.store, KeyPath: filepath.Join(filepath.Dir(x.keyPath), "runtime-key"), StorageNow: x.now})
			}
			x.f.StorageOnce()
			b, err := os.ReadFile(filepath.Join(x.e.fx.store, "speicher/state.json"))
			if err != nil {
				t.Fatal(err)
			}
			var s storagepins.State
			if err = json.Unmarshal(b, &s); err != nil {
				t.Fatal(err)
			}
			if len(s.Approved) != 0 || len(s.Failed) != 1 || s.Failed[0].Index != -1 {
				t.Fatalf("state.json grants rights without a key: %+v", s)
			}
			if s.HighestSeq != 9 || !s.Fresh(x.now()) {
				t.Fatalf("accepted list not kept: %+v", s)
			}
			if err = x.e.m.pinSource(p).CheckStorage(); err == nil {
				t.Fatal("sink accepted a pin without a key")
			}
			if err = os.WriteFile(x.keyPath, key, 0o600); err != nil {
				t.Fatal(err)
			}
			// Erst räumt der Vermittler das entzogene Paket ab, dann holt der Bote es
			// neu, frühestens eine Minute nach dem letzten Abruf desselben Pakets.
			x.e.m.refresh(context.Background())
			x.clock.Add(int64(storageErrorInterval + time.Second))
			x.transport()
			x.f.StorageOnce()
			if err = x.e.m.pinSource(p).CheckStorage(); err != nil {
				t.Fatal("quarantine after the same key returned", err)
			}
		})
	}
}
