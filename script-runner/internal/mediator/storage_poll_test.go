//go:build linux

package mediator

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Die Verzögerung liegt innerhalb des Abrufs, vor dem echten HTTP-Transport.
// Offene Netzverbindungen würden die virtuelle Uhr von synctest anhalten.
type courierTransport func(*http.Request) (*http.Response, error)

func (f courierTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCourierRunCadence(t *testing.T) {
	for _, tc := range []struct {
		name  string
		delay time.Duration
		retry string
		want  []int
	}{
		{"sofort", 0, "", []int{0, 10, 20, 30}},
		{"langsam", 3 * time.Second, "", []int{0, 10, 20, 30}},
		{"knapp", 9 * time.Second, "", []int{0, 10, 20, 30}},
		{"FruehesWecken", 0, "", []int{0, 10, 20, 30}},
		{"Ueberlauf", 23 * time.Second, "", []int{0, 23, 33, 43}},
		{"RetryAfter", 3 * time.Second, "71", []int{0, 74, 84, 94}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			c, _, _, _ := courierFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if hits.Add(1) == 1 && tc.retry != "" {
					w.Header().Set("Retry-After", tc.retry)
				}
				_, _ = io.WriteString(w, `{"manifest":{"pins":[]}}`)
			})
			base := c.client.Transport.(*http.Transport)
			base.DisableKeepAlives = true
			synctest.Test(t, func(t *testing.T) {
				c.now = time.Now
				start := time.Now()
				if tc.name == "FruehesWecken" {
					// Beim ersten Wecken fehlt der Uhr noch eine Nanosekunde.
					c.now = func() time.Time {
						if time.Since(start) == 10*time.Second {
							return time.Now().Add(-time.Nanosecond)
						}
						return time.Now()
					}
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var active atomic.Bool
				var starts []time.Duration
				c.client.Transport = courierTransport(func(r *http.Request) (*http.Response, error) {
					if active.Swap(true) {
						t.Fatal("paralleler Listenabruf")
					}
					defer active.Store(false)
					starts = append(starts, time.Since(start))
					if len(starts) == 1 || tc.delay < 10*time.Second {
						time.Sleep(tc.delay)
					}
					if len(starts) == 1 {
						if c.mu.TryLock() {
							c.mu.Unlock()
							t.Error("gleichzeitiger Zugriff während Abruf möglich")
						}
					}
					resp, err := base.RoundTrip(r)
					if len(starts) == len(tc.want) {
						cancel()
					}
					return resp, err
				})
				c.Run(ctx)
				var want []time.Duration
				for _, s := range tc.want {
					d := time.Duration(s) * time.Second
					if tc.name == "FruehesWecken" && s > 0 {
						d += time.Nanosecond
					}
					want = append(want, d)
				}
				if !slices.Equal(starts, want) || int(hits.Load()) != len(want) {
					t.Fatalf("Starts %v, erwartet %v, HTTP %d", starts, want, hits.Load())
				}
			})
		})
	}
}

func TestCourierNewPackage(t *testing.T) {
	raw := courierList(t)
	var lists atomic.Int32
	c, _, now, _ := courierFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/pins") {
			if lists.Add(1) == 1 {
				_, _ = io.WriteString(w, `{"manifest":{"pins":[]}}`)
				return
			}
			_, _ = w.Write(raw)
			return
		}
		_, _ = io.WriteString(w, "Paket")
	})
	c.Once(t.Context())
	*now = now.Add(10 * time.Second)
	c.Once(t.Context())
	b, err := os.ReadFile(filepath.Join(c.root, "inbox/pkg", courierPackageName(t)))
	if err != nil || string(b) != "Paket" {
		t.Fatal("neues Paket fehlt nach zehn Sekunden", err)
	}
}

func TestCourierPackageBackoffAndUnchangedList(t *testing.T) {
	raw := courierList(t)
	var lists, packages atomic.Int32
	c, _, now, logs := courierFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/pins") {
			lists.Add(1)
			_, _ = w.Write(raw)
			return
		}
		packages.Add(1)
		w.WriteHeader(503)
	})
	start := *now
	c.Once(t.Context())
	*now = start.Add(10*time.Second - time.Nanosecond)
	c.Once(t.Context())
	if lists.Load() != 1 {
		t.Fatal("Liste vor Frist erneut geholt")
	}
	path := filepath.Join(c.root, "inbox/list.json")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		*now = start.Add(time.Duration(i+1) * 10 * time.Second)
		c.Once(t.Context())
		if i < 5 && packages.Load() != 1 {
			t.Fatal("Paket zu früh erneut angefordert")
		}
		after, err := os.Stat(path)
		if err != nil || !os.SameFile(before, after) {
			t.Fatal("identische Liste ersetzt")
		}
	}
	if lists.Load() != 7 || packages.Load() != 2 {
		t.Fatalf("Listen %d, Pakete %d", lists.Load(), packages.Load())
	}
	if strings.Count(logs.String(), "storage_transport_failed") != 1 {
		t.Fatal("Paketfehler zu oft gemeldet")
	}
}

func TestCourierResponseDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		retry   string
		seconds int
	}{
		{"Netz", 0, "", 60},
		{"Schluessel", 0, "", 60},
		{"Ordner", 0, "", 60},
		{"Schreiben", 200, "", 60},
		{"Lesen", 200, "", 60},
		{"Status", 503, "", 60},
		{"Kurz", 503, "12", 60},
		{"Fehlt", 404, "", 300},
		{"Laenger", 404, "321", 321},
		{"Erfolg", 200, "71", 71},
		{"Datum", 200, "Mon, 02 Nov 2026 12:01:14 GMT", 71},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			c, srv, now, logs := courierFixture(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Retry-After", tc.retry)
				if tc.name == "Lesen" {
					w.Header().Set("Content-Length", "100")
				}
				w.WriteHeader(tc.status)
			})
			switch tc.name {
			case "Netz":
				srv.Close()
			case "Schluessel":
				if err := os.Remove(c.keyPath); err != nil {
					t.Fatal(err)
				}
			case "Ordner":
				if err := os.WriteFile(c.root, nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "Schreiben":
				if err := os.MkdirAll(filepath.Join(c.root, "inbox/list.json"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			base := c.client.Transport
			var attempts int
			c.client.Transport = courierTransport(func(r *http.Request) (*http.Response, error) {
				attempts++
				*now = now.Add(3 * time.Second)
				return base.RoundTrip(r)
			})
			next := c.Once(t.Context())
			due := now.Add(time.Duration(tc.seconds) * time.Second)
			if !next.Equal(due) {
				t.Errorf("Frist %v statt %v", next, due)
			}
			first := attempts
			*now = due.Add(-time.Nanosecond)
			if !c.Once(t.Context()).Equal(due) || attempts != first || hits.Load() > 1 {
				t.Fatal("Abruf vor Frist")
			}
			*now = due
			if !c.Once(t.Context()).After(due) || attempts != 2*first {
				t.Fatal("Frist verpasst")
			}
			if tc.name != "Erfolg" && tc.name != "Datum" && strings.Count(logs.String(), "storage_transport_failed") != 1 {
				t.Fatalf("Dauerausfall: %s", logs.String())
			}
		})
	}
}
