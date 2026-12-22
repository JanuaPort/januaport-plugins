package storagepins

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
)

// Ein kurz fehlender Schlüssel (JanuaPort/januaport#2109): Er entzieht sofort
// jedes Recht, verwirft aber weder Höchststand noch angenommene Liste. Kommt
// derselbe Schlüssel zurück und besteht der Zustand die Prüfung gegen ihn, geht
// es ohne Sperre weiter (SEC A1, A2).

type keyClock struct{ t time.Time }

func (c *keyClock) now() time.Time { return c.t }

var absencePin = Pin{Name: "demo", Commit: strings.Repeat("ab", 32), Path: "scripts/demo", Algo: "sha256"}

func signPinned(t *testing.T, key ed25519.PrivateKey, seq uint64, at time.Time) []byte {
	t.Helper()
	b, e := json.Marshal(Manifest{Purpose: Purpose, Version: 1, Source: "speicher", Seq: seq, IssuedAt: at.UTC().Format(time.RFC3339), Pins: []Pin{absencePin}})
	if e != nil {
		t.Fatal(e)
	}
	if b, e = gitobjects.Canonical(b); e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(Signed{Manifest: b, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, b))})
	if e != nil {
		t.Fatal(e)
	}
	return raw
}

// publishedJournal hat die Sperre hinter sich und Sequenz 9 mit Freigabe veröffentlicht.
func publishedJournal(t *testing.T, root string, c *keyClock, p ed25519.PublicKey, k ed25519.PrivateKey) *Journal {
	t.Helper()
	j := NewJournal(root, c.now, nil)
	if e := j.SetKey(p); e != nil {
		t.Fatal(e)
	}
	c.t = c.t.Add(MaxAge + Skew + time.Second)
	signed, list, e := j.Check(signPinned(t, k, 9, c.t))
	if e != nil {
		t.Fatal(e)
	}
	approval := Approval{Name: absencePin.Name, Commit: absencePin.Commit, Path: absencePin.Path, PackageSHA256: strings.Repeat("cd", 32)}
	if e = j.Publish(signed, list, []Approval{approval}, nil); e != nil {
		t.Fatal(e)
	}
	return j
}

func diskState(t *testing.T, root string) State {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(root, "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	var s State
	if e = json.Unmarshal(b, &s); e != nil {
		t.Fatal(e)
	}
	return s
}

func setKey(t *testing.T, j *Journal, p ed25519.PublicKey) {
	t.Helper()
	if e := j.SetKey(p); e != nil {
		t.Fatal(e)
	}
}

func TestKeyAbsenceRevokesButKeepsSequence(t *testing.T) {
	for _, mode := range []string{"same_process", "restart_while_missing"} {
		t.Run(mode, func(t *testing.T) {
			c := &keyClock{time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)}
			root := t.TempDir()
			p, k := testKey(t)
			j := publishedJournal(t, root, c, p, k)
			if mode == "restart_while_missing" {
				j = NewJournal(root, c.now, nil)
			}
			setKey(t, j, nil)
			s := diskState(t, root)
			if len(s.Approved) != 0 || len(s.Failed) != 1 || s.Failed[0] != (Failure{-1, "invalid", "fetch_failed"}) {
				t.Fatalf("rights without a key: %+v", s)
			}
			if s.HighestSeq != 9 || s.Accepted == nil || s.KeyFpr != fingerprint(p) {
				t.Fatalf("sequence, list or fingerprint lost: %+v", s)
			}
			if _, _, e := j.Check(signPinned(t, k, 10, c.t)); e == nil {
				t.Fatal("list accepted without a key")
			}
		})
	}
}

func TestKeyReturnContinuesWithoutQuarantine(t *testing.T) {
	for _, tc := range []struct {
		name            string
		before, between bool
		outage          time.Duration
	}{
		{"same_process", false, false, 5 * time.Second},
		{"restart_while_missing", true, false, 30 * time.Second},
		{"restart_after_missing", false, true, 30 * time.Second},
		{"thirty_minutes", false, false, 30 * time.Minute},
		{"restart_thirty_minutes", true, false, 30 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &keyClock{time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)}
			root := t.TempDir()
			p, k := testKey(t)
			j := publishedJournal(t, root, c, p, k)
			issued := c.t
			if tc.before {
				j = NewJournal(root, c.now, nil)
			}
			setKey(t, j, nil)
			c.t = c.t.Add(tc.outage)
			if tc.between {
				j = NewJournal(root, c.now, nil)
			}
			setKey(t, j, p)
			// Die gespeicherte Liste erteilt nach der Rückkehr keine Freigabe.
			if s := diskState(t, root); len(s.Approved) != 0 || s.HighestSeq != 9 || s.Accepted == nil {
				t.Fatalf("state after return: %+v", s)
			}
			if _, _, e := j.Check(signPinned(t, k, 8, c.t)); e == nil {
				t.Fatal("lower sequence accepted after return")
			}
			if _, _, e := j.Check(signPinned(t, k, 9, issued.Add(-time.Second))); e == nil {
				t.Fatal("older envelope accepted after return")
			}
			if _, _, e := j.Check(signPinned(t, k, 9, c.t)); e != nil {
				t.Fatal("fresh list blocked after return of the same key", e)
			}
		})
	}
}

// SEC A1: Geprüft wird bei jeder Rückkehr. Ein Zustand, der geladen wurde,
// während der Schlüssel fehlte, ist noch ungeprüft.
func TestKeyReturnVerifiesStateLoadedWithoutKey(t *testing.T) {
	for _, mode := range []string{"forged_signature", "lowered_sequence", "other_fingerprint", "no_accepted_list", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			c := &keyClock{time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)}
			root := t.TempDir()
			p, k := testKey(t)
			other, attacker := testKey(t)
			publishedJournal(t, root, c, p, k)
			s := diskState(t, root)
			switch mode {
			case "forged_signature":
				var forged Signed
				if e := json.Unmarshal(signPinned(t, attacker, 1, c.t), &forged); e != nil {
					t.Fatal(e)
				}
				s.HighestSeq, s.Accepted = 1, &forged
			case "lowered_sequence":
				s.HighestSeq = 1
			case "other_fingerprint":
				s.KeyFpr = fingerprint(other)
			case "no_accepted_list":
				s.HighestSeq, s.Accepted = 1, nil
			}
			b, e := json.Marshal(s)
			if e != nil {
				t.Fatal(e)
			}
			if mode == "corrupt" {
				b = []byte("secret-canary")
			}
			if e = os.WriteFile(filepath.Join(root, "state.json"), b, 0600); e != nil {
				t.Fatal(e)
			}
			j := NewJournal(root, c.now, nil)
			setKey(t, j, nil)
			c.t = c.t.Add(30 * time.Second)
			setKey(t, j, p)
			back := c.t
			if st := diskState(t, root); st.HighestSeq != 0 || st.Accepted != nil || len(st.Approved) != 0 {
				t.Fatalf("unverified state kept: %+v", st)
			}
			// Die alte echte Liste und eine frische sind bis zum Ende der Sperre abgewiesen.
			for _, d := range []time.Duration{0, MaxAge + Skew} {
				c.t = back.Add(d)
				if _, _, e = j.Check(signPinned(t, k, 5, c.t)); e == nil {
					t.Fatal("old sequence bypassed quarantine", d)
				}
			}
			c.t = back.Add(MaxAge + Skew + time.Nanosecond)
			if _, _, e = j.Check(signPinned(t, k, 9, c.t)); e != nil {
				t.Fatal("quarantine never ends", e)
			}
		})
	}
}

func TestAbsentKeyThenOtherKeyRestartsQuarantine(t *testing.T) {
	for _, mode := range []string{"a_missing_b", "a_missing_b_a"} {
		t.Run(mode, func(t *testing.T) {
			c := &keyClock{time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)}
			root := t.TempDir()
			a, ka := testKey(t)
			b, kb := testKey(t)
			j := publishedJournal(t, root, c, a, ka)
			setKey(t, j, nil)
			setKey(t, j, b)
			key := kb
			if mode == "a_missing_b_a" {
				setKey(t, j, a)
				key = ka
			}
			if s := diskState(t, root); s.HighestSeq != 0 || s.Accepted != nil || len(s.Approved) != 0 {
				t.Fatalf("state of the old key kept: %+v", s)
			}
			c.t = c.t.Add(MaxAge + Skew)
			if _, _, e := j.Check(signPinned(t, key, 1, c.t)); e == nil {
				t.Fatal("key change bypassed quarantine")
			}
		})
	}
}

// Ein kurz fehlender Schlüssel beginnt die laufende Sperre nicht neu und kürzt sie nicht.
func TestShortKeyAbsenceNeitherExtendsNorShortensQuarantine(t *testing.T) {
	start := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	c := &keyClock{start}
	p, k := testKey(t)
	j := NewJournal(t.TempDir(), c.now, nil)
	setKey(t, j, p)
	c.t = start.Add(5 * time.Minute)
	setKey(t, j, nil)
	c.t = start.Add(6 * time.Minute)
	setKey(t, j, p)
	c.t = start.Add(MaxAge + Skew)
	signed, list, e := j.Check(signPinned(t, k, 1, c.t))
	if e == nil {
		t.Fatal("quarantine shortened")
	}
	// SEC A3: Auch Publish geht in der Sperre weiter durch Check.
	signed, list, e = Verify(signPinned(t, k, 1, c.t), p, 0, time.Time{}, c.t)
	if e != nil {
		t.Fatal(e)
	}
	if j.Publish(signed, list, nil, nil) == nil {
		t.Fatal("publish during quarantine")
	}
	c.t = start.Add(MaxAge + Skew + time.Nanosecond)
	if _, _, e = j.Check(signPinned(t, k, 1, c.t)); e != nil {
		t.Fatal("quarantine extended by a short absence", e)
	}
}

func TestKeyMissingLogsOncePerTransition(t *testing.T) {
	c := &keyClock{time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)}
	p, _ := testKey(t)
	var logs bytes.Buffer
	j := NewJournal(t.TempDir(), c.now, slog.New(slog.NewTextHandler(&logs, nil)))
	for round := 1; round <= 2; round++ {
		for range 3 {
			setKey(t, j, nil)
		}
		if got := strings.Count(logs.String(), "msg=storage_key_missing"); got != round {
			t.Fatalf("round %d: %d storage_key_missing lines: %s", round, got, logs.String())
		}
		setKey(t, j, p)
		setKey(t, j, p)
	}
}
