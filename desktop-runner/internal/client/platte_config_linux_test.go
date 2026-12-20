package client

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const platteAlt = `{"contract":7,"ready":true,"runner_version":"7","manifest_seq":42,"local_limits":{"cpu_millis":1000,"memory_bytes":268435456,"wall_s":300,"platte_bytes":67108864,"output_bytes":1048576},"container_runtime":"rootless"}`

type platteAnfrage struct {
	header []string
	body   string
}

func platteAPI(t *testing.T, vertrag int, antworten ...string) (*API, <-chan platteAnfrage) {
	t.Helper()
	anfragen := make(chan platteAnfrage, 12)
	config := make(chan string, len(antworten))
	for _, feld := range antworten {
		config <- feld
	}
	close(config)
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Values("X-Jnpt-Desktop-Platte")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/device/v1/config":
			art := "server"
			want := []string{"1"}
			if vertrag == 5 {
				art = "dedicated"
				want = nil
			}
			if !slices.Equal(h, want) {
				t.Errorf("Config-Header %q, erwartet %q", h, want)
			}
			if _, err := fmt.Fprintf(w, `{"contract":%d,"device":{"id":"abc","name":"Server","kind":"%s"},"expected_account":"test","start_policy":{"mode":"always","idle_minutes":0},"heartbeat_s":60,"poll_hold_s":25%s}`, vertrag, art, <-config); err != nil {
				t.Error(err)
			}
		case "POST /api/device/v1/heartbeat":
			b, err := io.ReadAll(r.Body)
			if err != nil || len(b) > 1024 {
				t.Errorf("Körper %d Byte: %v", len(b), err)
			}
			anfragen <- platteAnfrage{h, string(b)}
			if _, err := fmt.Fprint(w, `{"cancel":[],"manifest_seq_current":42}`); err != nil {
				t.Error(err)
			}
		default:
			t.Error(r.URL.Path)
		}
	})
	if vertrag != 5 {
		if err := a.Server("rootless"); err != nil {
			t.Fatal(err)
		}
		a.contract = vertrag
	}
	return a, anfragen
}

func pruefePlatte(t *testing.T, a *API, anfragen <-chan platteAnfrage, version, want string, opt bool) {
	t.Helper()
	if _, err := a.Heartbeat(t.Context(), Heartbeat{a.Contract(), true, version, 42}); err != nil {
		t.Fatal(err)
	}
	got := <-anfragen
	var header []string
	if opt {
		header = []string{"1"}
	}
	if !slices.Equal(got.header, header) || got.body != want {
		t.Fatalf("Header %q, Körper %s, erwartet %q %s", got.header, got.body, header, want)
	}
}

func TestPlatteOhneOptIn(t *testing.T) {
	a, ch := platteAPI(t, 7, "", `,"plattenstand":false`)
	for i := range 3 {
		if i > 0 {
			if _, err := a.Config(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		pruefePlatte(t, a, ch, "7", platteAlt, false)
	}
}

func TestPlatteWindows(t *testing.T) {
	a, ch := platteAPI(t, 5, "", `,"plattenstand":true`, `,"plattenstand":false`)
	if _, err := a.Config(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := a.Config(t.Context()); err == nil {
			t.Fatal("Windows akzeptiert Plattenstand")
		}
	}
	pruefePlatte(t, a, ch, "7", `{"contract":5,"ready":true,"runner_version":"7","manifest_seq":42}`, false)
}

func TestPlatteZuGross(t *testing.T) {
	a, ch := platteAPI(t, 7)
	if _, err := a.Heartbeat(t.Context(), Heartbeat{7, true, strings.Repeat("x", 1025), 42}); err != ErrProtocol || len(ch) != 0 {
		t.Fatal("Übergröße gesendet", err)
	}
}
