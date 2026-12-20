package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

const vertragAbgelehnt = `{"error":{"class":"contract","message":"Fassung unbekannt"}}`

// #2066 M1 X2: Auch der zweite Versuch wird abgewiesen. Damit prüfen wir
// sowohl den Ausgangsvertrag als auch die Obergrenze für Wiederholungen.
func TestStromRueckfallNurVonSieben(t *testing.T) {
	for _, route := range []string{"pair", "heartbeat"} {
		for _, tc := range []struct {
			version, danach int
			want            []string
		}{
			{5, 5, []string{"5"}},
			{6, 6, []string{"6"}},
			{7, 6, []string{"7", "6"}},
		} {
			t.Run(fmt.Sprintf("%s/%d", route, tc.version), func(t *testing.T) {
				var headers []string
				a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/api/device/v1/"+route {
						t.Error(r.URL.Path)
					}
					headers = append(headers, r.Header.Get("X-Jnpt-Desktop-Contract"))
					if len(headers) > len(tc.want) {
						// Auch bei entfernter Sperre die rekursive Pair-Wiederholung beenden.
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, vertragAbgelehnt)
				})
				if tc.version != 5 {
					if err := a.Server("rootless"); err != nil {
						t.Fatal(err)
					}
					a.contract = tc.version
				}
				var err error
				if route == "pair" {
					_, err = a.Pair(t.Context(), "aaaaaaaaaaaaaaaa.ABCD-EFGH-JKMN", "test")
				} else {
					_, err = a.Heartbeat(t.Context(), Heartbeat{Contract: tc.version})
				}
				if !slices.Equal(headers, tc.want) || a.Contract() != tc.danach {
					t.Fatalf("Vertragsfolge %v statt %v, API-Vertrag %d", headers, tc.want, a.Contract())
				}
				var he *HTTPError
				if !errors.As(err, &he) || he.Status != 400 || he.Class != "contract" {
					t.Fatalf("Vertragsabweisung fehlt: %v", err)
				}
			})
		}
	}
}

// synctest steuert die echte Minuten-Uhr von Engine.Run. Nur den Netzweg
// ersetzen, damit kein Socket den Fortschritt der virtuellen Uhr blockiert.
type taktTransport struct{ headers []string }

func (p *taktTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_ = r.Body.Close()
	}
	w := httptest.NewRecorder()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/api/device/v1/heartbeat":
		p.headers = append(p.headers, r.Header.Get("X-Jnpt-Desktop-Contract"))
		if len(p.headers) == 1 {
			_, _ = io.WriteString(w, `{"cancel":[],"manifest_seq_current":0}`)
		} else {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, vertragAbgelehnt)
		}
	default:
		// Ohne Manifest gibt es keine Claims oder Jobs.
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"class":"unavailable","message":"offline"}}`)
	}
	return w.Result(), nil
}

func TestStromHeartbeatOhneNeuverhandlung(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, err := NewAPI(Trust{URL: "http://127.0.0.1"}, "jnpt_synthetic", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = a.Server("rootless"); err != nil {
			t.Fatal(err)
		}
		transport := new(taktTransport)
		a.http.Transport = transport
		state, err := OpenState(t.TempDir(), testCipher{})
		if err != nil {
			t.Fatal(err)
		}
		d, _ := fakeExecutor()
		e := Engine{State: state, Container: d, API: a, Version: "test"}
		// Zwei reguläre Takte nach der erfolgreichen Aushandlung. Auch nach
		// 400 contract muss der nächste Takt mit Vertrag 7 laufen.
		ctx, cancel := context.WithTimeout(t.Context(), 121*time.Second)
		defer cancel()
		if err = e.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		synctest.Wait()
		if !slices.Equal(transport.headers, []string{"7", "7", "7"}) || a.Contract() != 7 {
			t.Fatalf("Heartbeat-Verträge %v statt [7 7 7], API-Vertrag %d", transport.headers, a.Contract())
		}
	})
}

func TestStromBereitNurBeiGleichemVertrag(t *testing.T) {
	for _, api := range []int{6, 7} {
		for _, config := range []int{6, 7} {
			t.Run(fmt.Sprintf("API%d/Config%d", api, config), func(t *testing.T) {
				e := Engine{API: &API{contract: api}, Container: &DockerExecutor{}}
				e.bundle.Manifest.Envelope.Manifest = []byte(`{}`)
				e.bundle.Config.Contract = config
				e.bundle.Config.Device.Kind = "server"
				e.bundle.Config.StartPolicy.Mode = "always"
				if got := e.isReady(); got != (api == config) {
					t.Fatalf("API %d, Config %d: bereit=%t, erwartet %t", api, config, got, api == config)
				}
			})
		}
	}
}
