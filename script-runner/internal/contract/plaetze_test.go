package contract

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// JanuaPort/januaport#2321 P1: Die Kopfzeile X-Jnpt-Run-Parallel erlaubt, dass
// dasselbe Skript neben sich selbst läuft. Nur genau einmal mit Wert "1"; alles
// andere heißt nein und ist kein Protokollfehler. Die Vertragsnummer bleibt.
func TestParseRunHeadersParallel(t *testing.T) {
	if HeaderRunParallel != "X-Jnpt-Run-Parallel" {
		t.Fatalf("Kopfzeile %q", HeaderRunParallel)
	}
	for _, tt := range []struct {
		name   string
		values []string
		want   bool
	}{
		{"fehlt", nil, false},
		{"eins", []string{"1"}, true},
		{"null", []string{"0"}, false},
		{"leer", []string{""}, false},
		{"wahr", []string{"true"}, false},
		{"zwei", []string{"2"}, false},
		{"mit Leerzeichen", []string{"1 "}, false},
		{"doppelt", []string{"1", "1"}, false},
		{"gemischt", []string{"0", "1"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := http.Header{}
			h.Set(HeaderRunToken, "jnptrun_"+strings.Repeat("A", 43))
			h.Set(HeaderRunID, "0b1e4c8a-6f2d-4b7e-9a31-2c5d7e8f9a10")
			for _, v := range tt.values {
				h.Add(HeaderRunParallel, v)
			}
			rh, err := ParseRunHeaders(h)
			if err != nil || rh.Parallel != tt.want {
				t.Fatalf("Parallel = %v, %v; want %v", rh.Parallel, err, tt.want)
			}
		})
	}
	if Version != 3 || LegacyVersion != 2 {
		t.Fatal("Vertragsnummer geändert")
	}
}

// plaetze ist additiv: unbelegt steht es nicht im Draht, die Goldens bleiben.
func TestRunnerMetaPlaetzeIsAdditive(t *testing.T) {
	off, err := json.Marshal(RunnerMeta{Contract: Version, Isolation: IsolationGVisor, Pins: []PinStatus{}})
	if err != nil || strings.Contains(string(off), "plaetze") {
		t.Fatalf("plaetze im Draht, obwohl unbelegt: %s %v", off, err)
	}
	on, err := json.Marshal(RunnerMeta{Contract: Version, Isolation: IsolationGVisor, Pins: []PinStatus{}, Plaetze: 8})
	if err != nil || !strings.Contains(string(on), `"plaetze":8`) {
		t.Fatalf("plaetze fehlt: %s %v", on, err)
	}
}
