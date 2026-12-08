package client

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Decoder-Goldens Vertrag 5 (JanuaPort/januaport#1735, Läuferteil): echte Kernantworten (cmd/jnpt, Kern main cd9101a8a)
// für die festen Läufer-Anfragen, mit und ohne Opt-in-Header. Der Läufer nimmt jede über seinen echten API-Weg an,
// strikt (DisallowUnknownFields, Pflichtfelder). Normalisiert sind nur Gerätekennung, Auftragskennung, Zeitpunkte,
// Lauf-Token und Signatur; Feldnamen, Feldmenge und Reihenfolge sind die des Kerns. Herkunft: antworten/README.md.
const antwortenDir = "../../contract/golden-v5/antworten"

func antwort(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(antwortenDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// antwortAPI liefert auf dem Pfad route die Datei mit Status; jeder andere Pfad ist ein Testfehler.
func antwortAPI(t *testing.T, route string, status int, name string) *API {
	t.Helper()
	body := []byte(nil)
	if name != "" {
		body = antwort(t, name)
	}
	return l1API(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/device/v1/"+route {
			t.Errorf("unerwarteter Pfad %s", r.URL.Path)
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(status)
		w.Write(body)
	})
}

func TestVertrag5ConfigAntwortenStrikt(t *testing.T) {
	tests := []struct {
		datei       string
		folgelauf   bool
		sofortstart string
	}{
		{"config_ohne_optin.json", false, ""},
		{"config_app_bilder.json", false, ""},
		{"config_folgelauf.json", true, ""},
		{"config_sofortstart.json", false, "fern"},
		{"config_alle_optin.json", true, "fern"},
	}
	for _, tt := range tests {
		t.Run(tt.datei, func(t *testing.T) {
			c, err := antwortAPI(t, "config", 200, tt.datei).Config(context.Background())
			if err != nil {
				t.Fatal("Kernantwort abgelehnt:", err)
			}
			if c.Contract != 5 || c.Folgelauf != tt.folgelauf || c.Sofortstart != tt.sofortstart {
				t.Fatalf("falsch gelesen: %+v", c)
			}
		})
	}
}

// Additiv-Regel von der Läuferseite: Ohne Opt-in ist die Config byte-gleich, und App-Bilder ändern sie nicht.
func TestVertrag5ConfigOhneOptInByteGleich(t *testing.T) {
	ohne := antwort(t, "config_ohne_optin.json")
	if string(antwort(t, "config_app_bilder.json")) != string(ohne) {
		t.Fatal("App-Bilder-Header ändert die Config")
	}
	for _, feld := range []string{`"folgelauf"`, `"sofortstart"`} {
		if strings.Contains(string(ohne), feld) {
			t.Fatal("Opt-in-Feld ohne Header:", feld)
		}
	}
}

func TestVertrag5ManifestHeartbeatStartStrikt(t *testing.T) {
	ctx := context.Background()
	for _, datei := range []string{"manifest_ohne_optin.json", "manifest_alle_optin.json",
		"manifest_bild_app_ohne_optin.json", "manifest_bild_app_app_bilder.json",
		"manifest_pc_app_ohne_optin.json", "manifest_pc_app_app_bilder.json"} {
		if _, err := antwortAPI(t, "manifest", 200, datei).Manifest(ctx); err != nil {
			t.Fatal(datei, err)
		}
	}
	for _, datei := range []string{"heartbeat_ohne_optin.json", "heartbeat_alle_optin.json"} {
		if _, err := antwortAPI(t, "heartbeat", 200, datei).Heartbeat(ctx, Heartbeat{Contract: 5}); err != nil {
			t.Fatal(datei, err)
		}
	}
	job := "6f1c2d3e-4b5a-4c6d-8e7f-0a1b2c3d4e5f"
	for _, datei := range []string{"start_ohne_optin.json", "start_alle_optin.json"} {
		if _, err := antwortAPI(t, "jobs/"+job+"/start", 200, datei).Start(ctx, Result{JobID: job}); err != nil {
			t.Fatal(datei, err)
		}
	}
}

func TestVertrag5ClaimAntwortenStrikt(t *testing.T) {
	ctx := context.Background()
	claims := map[string]func(*API) (*Job, error){
		"claim_ohne_optin.json":  func(a *API) (*Job, error) { return a.Claim(ctx) },
		"claim_alle_optin.json":  func(a *API) (*Job, error) { return a.Claim(ctx) },
		"claim_sofort_fern.json": func(a *API) (*Job, error) { return a.ClaimSofort(ctx, sofortFern) },
		"claim_folgelauf.json": func(a *API) (*Job, error) {
			return a.ClaimFolgelauf(ctx, ClaimFolgelauf{App: "vertragsfreigabe", Pin: "demo", Seit: "2026-12-08T18:00:00Z"})
		},
	}
	for datei, claim := range claims {
		t.Run(datei, func(t *testing.T) {
			j, err := claim(antwortAPI(t, "jobs/claim", 200, datei))
			if err != nil || j == nil || j.Pin != "demo" {
				t.Fatalf("Kernauftrag abgelehnt: %v %+v", err, j)
			}
		})
	}
	t.Run("204 ohne Auftrag", func(t *testing.T) {
		j, err := antwortAPI(t, "jobs/claim", 204, "").ClaimSofort(ctx, sofortBestaetigen)
		if err != nil || j != nil {
			t.Fatal(err, j)
		}
	})
	t.Run("400 sofort_ungueltig", func(t *testing.T) {
		_, err := antwortAPI(t, "jobs/claim", 400, "claim_sofort_ungueltig.json").ClaimSofort(ctx, sofortFern)
		var he *HTTPError
		if !errors.As(err, &he) || he.Status != 400 || he.Class != "sofort_ungueltig" {
			t.Fatalf("Ablehnung nicht als sofort_ungueltig erkannt: %v", err)
		}
	})
}

// Bild-App ohne App-Bilder-Header: Der Kern lässt die App weg, statt sie einem Läufer ohne Bildannahme zu geben
// (#1726). Mit Header erscheint sie. Die PC-App ändert sich durch den Header nicht.
func TestVertrag5BildAppNurMitOptIn(t *testing.T) {
	ctx := context.Background()
	apps := func(datei string) int {
		signed, err := antwortAPI(t, "manifest", 200, datei).Manifest(ctx)
		if err != nil {
			t.Fatal(datei, err)
		}
		m, err := ParseManifest(signed.Manifest)
		if err != nil || m.Apps == nil {
			t.Fatal(datei, "Manifest nicht strikt lesbar:", err)
		}
		return len(*m.Apps)
	}
	if apps("manifest_bild_app_ohne_optin.json") != 0 || apps("manifest_bild_app_app_bilder.json") != 1 {
		t.Fatal("Bild-App ohne Opt-in ausgeliefert oder mit Opt-in fehlend")
	}
	if string(antwort(t, "manifest_pc_app_ohne_optin.json")) != string(antwort(t, "manifest_pc_app_app_bilder.json")) {
		t.Fatal("App-Bilder-Header ändert das Manifest einer PC-App ohne Bilder")
	}
	if string(antwort(t, "start_ohne_optin.json")) != string(antwort(t, "start_alle_optin.json")) {
		t.Fatal("Opt-in-Header ändert die Start-Antwort")
	}
}

// Die Kernantworten ändern sich nur bewusst: SHA256SUMS deckt jede Datei genau einmal.
func TestVertrag5AntwortenUnveraendert(t *testing.T) {
	sums := strings.Split(strings.TrimSpace(string(antwort(t, "SHA256SUMS"))), "\n")
	dateien, err := filepath.Glob(filepath.Join(antwortenDir, "*.json"))
	if err != nil || len(dateien) != len(sums) {
		t.Fatalf("SHA256SUMS deckt %d Zeilen, %d Dateien", len(sums), len(dateien))
	}
	for _, line := range sums {
		f := strings.Fields(line)
		if len(f) != 2 || sum(antwort(t, f[1])) != f[0] {
			t.Fatal("Kernantwort geändert:", line)
		}
	}
}
