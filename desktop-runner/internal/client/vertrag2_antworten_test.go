package client

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Decoder-Goldens Server-Vertrag 2 (JanuaPort/januaport#1735, Läuferteil): Kern-Goldens für Config, Heartbeat, Claim und Start
// eines Server-Geräts. Der Läufer im Server-Modus liest sie strikt über seinen echten API-Weg. Herkunft und Grenzen:
// contract/golden-v2/antworten/README.md.
const antwortenV2Dir = "../../contract/golden-v2/antworten"

func antwortV2(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(antwortenV2Dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func serverAntwortAPI(t *testing.T, route, name string) *API {
	t.Helper()
	body := antwortV2(t, name)
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/device/v1/"+route {
			t.Errorf("unerwarteter Pfad %s", r.URL.Path)
			w.WriteHeader(500)
			return
		}
		w.Write(body)
	})
	if err := a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestVertrag2AntwortenStrikt(t *testing.T) {
	ctx := context.Background()
	for _, datei := range []string{"server2_config_ohne_optin.json", "server2_config_fremde_optin.json"} {
		c, err := serverAntwortAPI(t, "config", datei).Config(ctx)
		if err != nil || c.Contract != 2 || c.Device.Kind != "server" || c.Folgelauf || c.Sofortstart != "" {
			t.Fatalf("%s abgelehnt oder falsch gelesen: %v %+v", datei, err, c)
		}
	}
	for _, datei := range []string{"server2_heartbeat_ohne_optin.json", "server2_heartbeat_fremde_optin.json"} {
		if _, err := serverAntwortAPI(t, "heartbeat", datei).Heartbeat(ctx, Heartbeat{Contract: 2}); err != nil {
			t.Fatal(datei, err)
		}
	}
	for _, datei := range []string{"server2_claim_ohne_optin.json", "server2_claim_fremde_optin.json"} {
		j, err := serverAntwortAPI(t, "jobs/claim", datei).Claim(ctx)
		if err != nil || j == nil || j.Pin != "demo" {
			t.Fatalf("%s abgelehnt oder falsch gelesen: %v %+v", datei, err, j)
		}
	}
	job := "6f1c2d3e-4b5a-4c6d-8e7f-0a1b2c3d4e5f"
	for _, datei := range []string{"server2_start_ohne_optin.json", "server2_start_fremde_optin.json"} {
		if _, err := serverAntwortAPI(t, "jobs/"+job+"/start", datei).Start(ctx, Result{JobID: job}); err != nil {
			t.Fatal(datei, err)
		}
	}
}

// Desktop-Opt-in-Header ändern die Antwort an ein Server-Gerät nicht; jede Datei ist durch SHA256SUMS festgehalten.
func TestVertrag2AntwortenUnveraendertUndOhneDesktopFelder(t *testing.T) {
	for _, paar := range [][2]string{
		{"server2_config_ohne_optin.json", "server2_config_fremde_optin.json"},
		{"server2_heartbeat_ohne_optin.json", "server2_heartbeat_fremde_optin.json"},
		{"server2_claim_ohne_optin.json", "server2_claim_fremde_optin.json"},
		{"server2_start_ohne_optin.json", "server2_start_fremde_optin.json"},
	} {
		if string(antwortV2(t, paar[0])) != string(antwortV2(t, paar[1])) {
			t.Fatal("Desktop-Header ändert Server-Antwort:", paar[1])
		}
	}
	if s := string(antwortV2(t, "server2_config_ohne_optin.json")); strings.Contains(s, `"folgelauf"`) || strings.Contains(s, `"sofortstart"`) {
		t.Fatal("Desktop-Feld in Server-Config")
	}
	sums := strings.Split(strings.TrimSpace(string(antwortV2(t, "SHA256SUMS"))), "\n")
	dateien, _ := filepath.Glob(filepath.Join(antwortenV2Dir, "*.json"))
	if len(dateien) != len(sums) {
		t.Fatalf("SHA256SUMS deckt %d, %d Dateien", len(sums), len(dateien))
	}
	for _, line := range sums {
		f := strings.Fields(line)
		if len(f) != 2 || sum(antwortV2(t, f[1])) != f[0] {
			t.Fatal("Kernantwort geändert:", line)
		}
	}
}
