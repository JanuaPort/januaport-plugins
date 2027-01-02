package runner

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

// JanuaPort/januaport#1431: Die HTTP-Schreibfrist folgt aus der wirksamen
// Wandzeit des Läufers, nie aus der rohen Umgebungsvariable.
func TestParseWallS(t *testing.T) {
	for _, tc := range []struct {
		env     string
		want    int
		wantErr bool
	}{
		{"", DefaultMaxWallS, false},
		{"0", DefaultMaxWallS, false},
		{"1", 1, false},
		{"300", 300, false},
		{"301", 301, false},
		{"3600", 3600, false},
		{"86400", 86400, false},
		{"86401", 0, true},
		{"-1", 0, true},
		{"abc", 0, true},
		{"30s", 0, true},
		{" 5", 0, true},
	} {
		t.Run(tc.env, func(t *testing.T) {
			got, err := ParseWallS(tc.env)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("ParseWallS(%q) = %d, %v; want %d, error=%v", tc.env, got, err, tc.want, tc.wantErr)
			}
		})
	}
}

// JanuaPort/januaport#2368: Vorgabe und Höchstwert sind 24 Stunden; der Fehlertext nennt die Spanne.
func TestWallBoundIsOneDay(t *testing.T) {
	if DefaultMaxWallS != 24*60*60 {
		t.Fatalf("DefaultMaxWallS = %d", DefaultMaxWallS)
	}
	if _, err := ParseWallS("86401"); err == nil || err.Error() != "wandzeit muss zwischen 1 und 86400 Sekunden liegen" {
		t.Fatalf("Fehlertext: %v", err)
	}
}

// Ein Lauf über fünf Minuten wird nicht bei 300 s gekappt: Die Frist der Anfragen an
// den Kern folgt aus min(Anfrage, Meldung). Gelesen am Proxy-Haken des Transports, der
// jede ausgehende Anfrage samt Kontext sieht.
func TestRunDeadlineFollowsRequestedWallBeyondFiveMinutes(t *testing.T) {
	for _, tc := range []struct {
		name             string
		maxWall, request int
		want             time.Duration
	}{
		{"eine Stunde", 0, 3600, time.Hour},
		{"ein Tag", 0, 86400, 24 * time.Hour},
		{"Anfrage über der Decke", 0, 100000, 24 * time.Hour},
		{"kleinere Einstellung des Läufers", 600, 3600, 10 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeCore{model: func(w http.ResponseWriter, _ *http.Request, _ int) { replyDone(w, "anthropic") }}
			r, _, _ := setup(t, f)
			if tc.maxWall != 0 {
				wall, err := effectiveWallS(tc.maxWall)
				if err != nil {
					t.Fatal(err)
				}
				r.cfg.MaxWallS = wall
			}
			var mu sync.Mutex
			var remaining []time.Duration
			r.transport.Proxy = func(req *http.Request) (*url.URL, error) {
				if req.URL.Path == ModelPath {
					deadline, ok := req.Context().Deadline()
					if !ok {
						deadline = time.Now()
					}
					mu.Lock()
					remaining = append(remaining, time.Until(deadline))
					mu.Unlock()
				}
				return nil, nil
			}
			q := requestFixture(t)
			q.Arguments.Limits.WallS = tc.request
			_, out := invoke(t, r, context.Background(), q, nil)
			end(t, out, "ok", 1)
			mu.Lock()
			defer mu.Unlock()
			if len(remaining) != 1 || remaining[0] > tc.want || remaining[0] < tc.want-time.Minute {
				t.Fatalf("Restfrist beim Modellaufruf %v, erwartet %v", remaining, tc.want)
			}
		})
	}
}

func TestWriteTimeoutCoversReadWallAndCleanup(t *testing.T) {
	for _, wall := range []int{1, 60, DefaultMaxWallS} {
		got := WriteTimeout(wall)
		want := ServerReadTimeout + time.Duration(wall)*time.Second + CleanupMargin
		if got != want {
			t.Errorf("WriteTimeout(%d) = %v, want %v", wall, got, want)
		}
		if got <= ServerReadTimeout+time.Duration(wall)*time.Second {
			t.Errorf("WriteTimeout(%d) = %v lässt keine Luft zum Aufräumen", wall, got)
		}
	}
}

// Ein Lauf wird nach der Wandzeit abgebrochen; danach muss die Antwort noch
// geschrieben werden können. Das gilt auch, wenn die Umgebung 0 meldet.
func TestWriteTimeoutFromEnvZeroUsesEffectiveWall(t *testing.T) {
	wall, err := ParseWallS("0")
	if err != nil {
		t.Fatal(err)
	}
	if got := WriteTimeout(wall); got < time.Duration(DefaultMaxWallS)*time.Second+ServerReadTimeout {
		t.Fatalf("Schreibfrist %v kürzer als Standard-Wandzeit plus Lesefrist", got)
	}
}
