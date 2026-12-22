package oberflaeche

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// Die Beispiele unter testdata sind der bytegleiche Spiegel der Kern-Goldens (testdata/README.md).

func golden(t testing.TB, pfad string) []byte {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS("testdata"), pfad)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func goldens(t *testing.T, ordner string) []string {
	t.Helper()
	namen, err := fs.Glob(os.DirFS("testdata"), ordner+"/*.json")
	if err != nil || len(namen) == 0 {
		t.Fatal("keine Goldens", ordner, err)
	}
	return namen
}

func TestGoldenSummen(t *testing.T) {
	summen := map[string]string{}
	for _, zeile := range strings.Split(strings.TrimSpace(string(golden(t, "SHA256SUMS"))), "\n") {
		summe, name, ok := strings.Cut(zeile, "  ")
		if !ok {
			t.Fatal(zeile)
		}
		summen[name] = summe
	}
	var namen []string
	fs.WalkDir(os.DirFS("testdata"), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".json") {
			namen = append(namen, p)
		}
		return err
	})
	if len(namen) != len(summen) {
		t.Fatal(len(namen), len(summen))
	}
	for _, name := range namen {
		summe := sha256.Sum256(golden(t, name))
		if hex.EncodeToString(summe[:]) != summen[name] {
			t.Error("Summe", name)
		}
	}
}

func TestGoldenTabelle(t *testing.T) {
	for _, name := range goldens(t, "tabelle/gueltig") {
		if _, err := Lesen(golden(t, name)); err != nil {
			t.Error("abgewiesen", name, err)
		}
	}
	for _, name := range goldens(t, "tabelle/ungueltig") {
		if tab, err := Lesen(golden(t, name)); err != ErrTabelle || tab != nil {
			t.Error("angenommen", name, err)
		}
	}
	tab, err := Lesen(golden(t, "tabelle/gueltig/nur_kennung.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := Eintrag{Fenster: "hauptfenster", Art: ArtKontrollkaestchen, Kennung: "1003"}
	if e, ok := tab.Eintrag("drucken"); !ok || e != want {
		t.Fatal(e, ok)
	}
}

// pruefeAufbau bildet die Regeln des Kerns für das Signal nach (doc/oberflaeche.md): alle fünf Felder, keine
// weiteren, nummer und art je Element, eintrag und fenster nur zusammen leer, elemente immer eine Liste.
func pruefeAufbau(raw []byte) bool {
	name := regexp.MustCompile(`^([a-z][a-z0-9_]{0,47})?$`)
	arten := []string{"knopf", "menuepunkt", "kontrollkaestchen", "optionsfeld", "registerkarte", "eingabefeld", "auswahlfeld", "liste", "sonstiges"}
	var oben map[string]json.RawMessage
	if len(raw) > MaxAufbauBytes || !utf8.Valid(raw) || !json.Valid(raw) || doppelt(raw) || json.Unmarshal(raw, &oben) != nil || len(oben) != 5 {
		return false
	}
	text := func(w json.RawMessage) (string, bool) {
		var s string
		return s, len(w) > 0 && w[0] == '"' && json.Unmarshal(w, &s) == nil
	}
	eintrag, ok1 := text(oben["eintrag"])
	fenster, ok2 := text(oben["fenster"])
	hinweis := string(oben["hinweisfenster"])
	var liste []json.RawMessage
	elemente := oben["elemente"]
	if string(oben["version"]) != "1" || !ok1 || !ok2 || !name.MatchString(eintrag) || !name.MatchString(fenster) || (eintrag == "") != (fenster == "") ||
		(hinweis != "true" && hinweis != "false") || len(elemente) == 0 || elemente[0] != '[' || json.Unmarshal(elemente, &liste) != nil || len(liste) > MaxElemente {
		return false
	}
	nummern := map[int]bool{}
	for _, roh := range liste {
		var el map[string]json.RawMessage
		if doppelt(roh) || json.Unmarshal(roh, &el) != nil || el == nil {
			return false
		}
		n, err := strconv.Atoi(string(el["nummer"]))
		art, ok := text(el["art"])
		if err != nil || n <= 0 || nummern[n] || !ok || !slices.Contains(arten, art) {
			return false
		}
		nummern[n] = true
		for schluessel, wert := range el {
			if schluessel == "nummer" {
				continue
			}
			if _, ok := text(wert); !ok || !slices.Contains([]string{"art", "kennung", "klasse", "beschriftung"}, schluessel) {
				return false
			}
		}
	}
	return true
}

// doppelt sagt, ob raw einen Schlüssel eines Objekts zweimal trägt (nur die oberste Ebene).
func doppelt(raw []byte) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return true
	}
	gesehen := map[any]bool{}
	for d.More() {
		k, err := d.Token()
		var wert json.RawMessage
		if err != nil || gesehen[k] || d.Decode(&wert) != nil {
			return true
		}
		gesehen[k] = true
	}
	if _, err := d.Token(); err != nil {
		return true
	}
	_, err := d.Token()
	return err != io.EOF
}

// Die Prüfung der Tests stimmt mit den Beispielen des Kerns überein.
func TestGoldenAufbauRegeln(t *testing.T) {
	for _, name := range goldens(t, "aufbau/gueltig") {
		if !pruefeAufbau(golden(t, name)) {
			t.Error("abgewiesen", name)
		}
	}
	for _, name := range goldens(t, "aufbau/ungueltig") {
		if pruefeAufbau(golden(t, name)) {
			t.Error("angenommen", name)
		}
	}
}

func TestGoldenAufbauAusgabe(t *testing.T) {
	beispiel := neuBau("Fenster")
	beispiel.knopf("Übernehmen", "btnBuchen")
	hinweis := neuBau("Hinweis")
	hinweis.l.Hinweisfenster = true
	hinweis.knopf("OK", "2")
	abgeschnitten := neuBau("Fenster")
	abgeschnitten.l.BaumVollstaendig = false
	ziel := Ziel{Eintrag: "buchen", Fenster: "hauptfenster"}
	for name, got := range map[string][]byte{
		"nachtrag_beispiel": Aufbau(tabelle(t), &beispiel.l, ziel),
		"hinweisfenster":    Aufbau(tabelle(t), &hinweis.l, ziel),
		"leere_elemente":    Aufbau(tabelle(t), &abgeschnitten.l, ziel),
		"ohne_eintrag":      Aufbau(tabelle(t), nil, Ziel{}),
	} {
		if want := bytes.TrimSpace(golden(t, "aufbau/gueltig/"+name+".json")); !bytes.Equal(got, want) {
			t.Error(name, string(got))
		}
	}
}

// Der Gerätefilter liefert zum Beispiel des Kerns dasselbe wie der Kernfilter.
func TestGoldenFilter(t *testing.T) {
	tab, err := Lesen(golden(t, "filter/tabelle.json"))
	if err != nil {
		t.Fatal(err)
	}
	var roh struct {
		Elemente []struct {
			Art                           Art
			Kennung, Klasse, Beschriftung string
		}
	}
	if err := json.Unmarshal(golden(t, "filter/geheim.json"), &roh); err != nil {
		t.Fatal(err)
	}
	typen := map[Art]Typ{ArtKnopf: TypKnopf, ArtEingabefeld: TypEingabefeld, ArtListe: TypListe, ArtAuswahlfeld: TypAuswahlfeld, ArtSonstiges: TypSonstiges}
	b := neuBau("Fenster")
	for i, e := range roh.Elemente {
		if e.Art == ArtEingabefeld {
			b.text(e.Beschriftung) // Windows bildet den Feldnamen aus dem Text davor.
		}
		h := uint64(5000 + i)
		b.k(Knoten{Eltern: 0, Typ: typen[e.Art], Name: e.Beschriftung, Kennung: e.Kennung, Klasse: e.Klasse, Handle: h, Fenstertext: e.Beschriftung, HatFenstertext: e.Art == ArtKnopf})
	}
	got := Aufbau(tab, &b.l, Ziel{Eintrag: "buchen", Fenster: "hauptfenster"})
	var g, w any
	if json.Unmarshal(got, &g) != nil || json.Unmarshal(golden(t, "filter/geheim.gefiltert.json"), &w) != nil {
		t.Fatal(string(got))
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatal(string(got))
	}
	if strings.Contains(string(got), "GEHEIM") || strings.Contains(string(got), "Muster") {
		t.Fatal(string(got))
	}
}
