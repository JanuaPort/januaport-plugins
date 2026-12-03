package client

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// JanuaPort/januaport#1649 A4 (SEC-Planreview): Das App-Manifest trägt das Feld folgelauf, eine Liste von Pins als
// Teilmenge von skripte, analog zu tasten. Der Läufer liest es aus der jnpt.app.json des geprüften Pakets, parst es
// streng und legt es versiegelt im verschlüsselten Zustand ab. Fehlt das Feld, ist kein Pin erlaubt (deny by default).

func manifestFolgelauf(skripte, folgelauf string) string {
	m := `{"name":"demo","fenster":"pc","modus":"b","teams":[],"werkzeuge":[]`
	if skripte != "" {
		m += `,"skripte":` + skripte
	}
	if folgelauf != "" {
		m += `,"folgelauf":` + folgelauf
	}
	return m + `}`
}

func TestParseFolgelaufPinsStreng(t *testing.T) {
	many := func(n int) (string, string) {
		var s, f []string
		for i := 0; i < n; i++ {
			s = append(s, fmt.Sprintf("%q", fmt.Sprintf("pin%d", i)))
			f = append(f, fmt.Sprintf("%q", fmt.Sprintf("pin%d", i)))
		}
		return "[" + strings.Join(s, ",") + "]", "[" + strings.Join(f, ",") + "]"
	}
	s32, f32 := many(32)
	s33, f33 := many(33)
	tests := []struct {
		name     string
		manifest string
		want     []string
		bad      bool
	}{
		{name: "Feld fehlt", manifest: manifestFolgelauf(`["a"]`, "")},
		{name: "Feld und skripte fehlen", manifest: manifestFolgelauf("", "")},
		{name: "leere Liste", manifest: manifestFolgelauf(`["a"]`, `[]`)},
		{name: "null", manifest: manifestFolgelauf(`["a"]`, `null`)},
		{name: "ein Pin", manifest: manifestFolgelauf(`["a","b"]`, `["a"]`), want: []string{"a"}},
		{name: "alle Pins", manifest: manifestFolgelauf(`["a","b"]`, `["a","b"]`), want: []string{"a", "b"}},
		{name: "Reihenfolge anders als skripte", manifest: manifestFolgelauf(`["a","b"]`, `["b","a"]`), want: []string{"b", "a"}},
		{name: "Pin mit Punkt, Strich, Unterstrich", manifest: manifestFolgelauf(`["a-b.c_9"]`, `["a-b.c_9"]`), want: []string{"a-b.c_9"}},
		{name: "32 Pins", manifest: manifestFolgelauf(s32, f32), want: strings.Split(strings.Trim(strings.ReplaceAll(f32, `"`, ""), "[]"), ",")},
		{name: "33 Pins", bad: true, manifest: manifestFolgelauf(s33, f33)},
		{name: "Pin nicht in skripte", bad: true, manifest: manifestFolgelauf(`["a"]`, `["b"]`)},
		{name: "ein Pin in skripte, einer nicht", bad: true, manifest: manifestFolgelauf(`["a"]`, `["a","b"]`)},
		{name: "skripte fehlt, folgelauf nicht leer", bad: true, manifest: manifestFolgelauf("", `["a"]`)},
		{name: "skripte leer, folgelauf nicht leer", bad: true, manifest: manifestFolgelauf(`[]`, `["a"]`)},
		{name: "Doppel", bad: true, manifest: manifestFolgelauf(`["a"]`, `["a","a"]`)},
		{name: "Pin außerhalb des Musters (Slash)", bad: true, manifest: manifestFolgelauf(`["a/b"]`, `["a/b"]`)},
		{name: "Pin leer", bad: true, manifest: manifestFolgelauf(`[""]`, `[""]`)},
		{name: "Pin Punkt Punkt", bad: true, manifest: manifestFolgelauf(`[".."]`, `[".."]`)},
		{name: "Pin mit Leerzeichen", bad: true, manifest: manifestFolgelauf(`["a b"]`, `["a b"]`)},
		{name: "Pin zu lang", bad: true, manifest: manifestFolgelauf(`["`+strings.Repeat("a", 129)+`"]`, `["`+strings.Repeat("a", 129)+`"]`)},
		{name: "Zahl statt Pin", bad: true, manifest: manifestFolgelauf(`["a"]`, `[1]`)},
		{name: "null als Pin", bad: true, manifest: manifestFolgelauf(`["a"]`, `[null]`)},
		{name: "Objekt als Pin", bad: true, manifest: manifestFolgelauf(`["a"]`, `[{"pin":"a"}]`)},
		{name: "kein Array", bad: true, manifest: manifestFolgelauf(`["a"]`, `"a"`)},
		{name: "Objekt statt Array", bad: true, manifest: manifestFolgelauf(`["a"]`, `{"a":true}`)},
		{name: "wahr statt Array", bad: true, manifest: manifestFolgelauf(`["a"]`, `true`)},
		{name: "doppeltes Feld folgelauf", bad: true, manifest: `{"skripte":["a"],"folgelauf":[],"folgelauf":["a"]}`},
		{name: "skripte kein Array", bad: true, manifest: `{"skripte":"a","folgelauf":["a"]}`},
		{name: "Manifest kein Objekt", bad: true, manifest: `[]`},
		{name: "Manifest kein JSON", bad: true, manifest: `{"folgelauf":`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFolgelaufPins([]byte(tt.manifest))
			if tt.bad {
				if err == nil || len(got) != 0 {
					t.Fatalf("ungültig akzeptiert: %v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Fatalf("%v, erwartet %v", got, tt.want)
			}
		})
	}
}

// Das Feld liegt im Siegel, nicht im Ordner der WebView.
func TestFolgelaufPinsVersiegeltUndNichtImWebViewOrdner(t *testing.T) {
	store, st, app, r := prepared(t, appWithManifest([]byte(manifestFolgelauf(`["demo","b"]`, `["demo"]`))))
	got := store.FolgelaufPins(app)
	if len(got) != 1 || got[0] != "demo" {
		t.Fatalf("Pins: %v", got)
	}
	dir, err := store.Open(app)
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), "folgelauf") {
			t.Errorf("Feld folgelauf in %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(st.Root, sealName(app))); err != nil {
		t.Fatalf("Siegel fehlt: %v", err)
	}
	// Das Bedienfeld braucht die Pins nicht und liest sie nie: Der Reader bietet sie nicht an, die Hotkeys bleiben leer.
	if h := r.Hotkeys(app); len(h) != 0 {
		t.Fatalf("Kürzel: %v", h)
	}
}

// Ein ungültiges Feld sperrt nur die Freigabe, nie die App; ein altes Siegel ohne Feld gibt keinen Pin frei.
func TestFolgelaufPinsUngueltigesFeldSperrtNurDieFreigabe(t *testing.T) {
	for name, manifest := range map[string]string{
		"Feld fehlt":      manifestFolgelauf(`["demo"]`, ""),
		"Pin unbekannt":   manifestFolgelauf(`["demo"]`, `["fremd"]`),
		"kein Array":      manifestFolgelauf(`["demo"]`, `"demo"`),
		"doppelt":         `{"skripte":["demo"],"folgelauf":[],"folgelauf":["demo"]}`,
		"Manifest leer":   `{}`,
		"Manifest kaputt": `{"folgelauf":`,
	} {
		t.Run(name, func(t *testing.T) {
			store, _, app, _ := prepared(t, appWithManifest([]byte(manifest)))
			if got := store.FolgelaufPins(app); len(got) != 0 {
				t.Fatalf("Pins trotz ungültigem Feld: %v", got)
			}
			if _, err := store.Open(app); err != nil {
				t.Fatalf("die App ist nicht mehr offen: %v", err)
			}
		})
	}
}

// Die Pins gibt es nur bei gültigem Siegel: Verändertes Paket, fehlendes Siegel oder fremder Commit ergeben keine.
func TestFolgelaufPinsNurBeiGueltigemSiegel(t *testing.T) {
	store, st, app, _ := prepared(t, appWithManifest([]byte(manifestFolgelauf(`["demo"]`, `["demo"]`))))
	if got := store.FolgelaufPins(app); len(got) != 1 {
		t.Fatalf("Gegenprobe: %v", got)
	}
	other := app
	other.Commit = strings.Repeat("f", 64)
	if got := store.FolgelaufPins(other); len(got) != 0 {
		t.Fatalf("fremder Commit: %v", got)
	}
	if got := store.FolgelaufPins(App{Name: "../x", Commit: app.Commit, Path: "apps/../x"}); len(got) != 0 {
		t.Fatalf("ungültiger Eintrag: %v", got)
	}
	dir, _ := store.Open(app)
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("evil()"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := store.FolgelaufPins(app); len(got) != 0 {
		t.Fatalf("verändertes Paket: %v", got)
	}
	if err := os.Remove(filepath.Join(st.Root, sealName(app))); err != nil {
		t.Fatal(err)
	}
	if got := store.FolgelaufPins(app); len(got) != 0 {
		t.Fatalf("Siegel fehlt: %v", got)
	}
}
