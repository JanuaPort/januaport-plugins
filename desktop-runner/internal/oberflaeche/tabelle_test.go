package oberflaeche

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

const gueltig = `{"version":1,"elemente":{
 "buchen":{"fenster":"hauptfenster","art":"knopf","kennung":"110","klasse":"Button","beschriftung":"Buchen"},
 "feld_nr":{"fenster":"hauptfenster","art":"eingabefeld","beschriftung":"Rechnung"},
 "ok":{"fenster":"dialog_1","art":"knopf","kennung":"btnOk"}}}`

func TestTabelleGueltig(t *testing.T) {
	tab, err := Lesen([]byte(gueltig))
	if err != nil {
		t.Fatal(err)
	}
	want := Eintrag{Fenster: "hauptfenster", Art: ArtKnopf, Kennung: "110", Klasse: "Button", Beschriftung: "Buchen"}
	if e, ok := tab.Eintrag("buchen"); !ok || e != want {
		t.Fatal(e, ok)
	}
	if e, ok := tab.Eintrag("feld_nr"); !ok || e.Kennung != "" || e.Beschriftung != "Rechnung" {
		t.Fatal(e, ok)
	}
	if _, ok := tab.Eintrag("fehlt"); ok {
		t.Fatal("unbekannter Eintrag gefunden")
	}
	var leer *Tabelle
	if _, ok := leer.Eintrag("buchen"); ok {
		t.Fatal("leere Tabelle")
	}
	for _, art := range []string{"knopf", "menuepunkt", "kontrollkaestchen", "optionsfeld", "registerkarte", "eingabefeld"} {
		if _, err := Lesen([]byte(`{"version":1,"elemente":{"a":{"fenster":"f","art":"` + art + `","kennung":"x"}}}`)); err != nil {
			t.Fatal(art, err)
		}
	}
	if _, err := Lesen([]byte(`{"version":1,"elemente":{}}`)); err != nil {
		t.Fatal("leere Elemente", err)
	}
}

func eintrag(felder string) string {
	return `{"version":1,"elemente":{"a":{` + felder + `}}}`
}

func TestTabelleStreng(t *testing.T) {
	basis := `"fenster":"f","art":"knopf"`
	viele := make([]string, MaxEintraege+1)
	for i := range viele {
		viele[i] = fmt.Sprintf(`"e%d":{%s,"kennung":"x"}`, i, basis)
	}
	faelle := map[string]string{
		"leer":                  ``,
		"kein_json":             `x`,
		"liste":                 `[]`,
		"null":                  `null`,
		"ohne_version":          `{"elemente":{}}`,
		"version_2":             `{"version":2,"elemente":{}}`,
		"version_text":          `{"version":"1","elemente":{}}`,
		"version_bruch":         `{"version":1.0,"elemente":{}}`,
		"ohne_elemente":         `{"version":1}`,
		"elemente_null":         `{"version":1,"elemente":null}`,
		"elemente_liste":        `{"version":1,"elemente":[]}`,
		"unbekannt_oben":        `{"version":1,"elemente":{},"pfad":"x"}`,
		"gross_oben":            `{"Version":1,"elemente":{}}`,
		"doppelt_oben":          `{"version":1,"version":1,"elemente":{}}`,
		"doppelt_elemente":      `{"version":1,"elemente":{},"elemente":{}}`,
		"doppelt_name":          `{"version":1,"elemente":{"a":{` + basis + `,"kennung":"x"},"a":{` + basis + `,"kennung":"y"}}}`,
		"doppelt_feld":          eintrag(basis + `,"kennung":"x","kennung":"y"`),
		"unbekannt_feld":        eintrag(basis + `,"kennung":"x","regex":"a.*"`),
		"gross_feld":            eintrag(basis + `,"Kennung":"x"`),
		"nachlauf":              `{"version":1,"elemente":{}} {}`,
		"nachlauf_text":         `{"version":1,"elemente":{}}x`,
		"name_gross":            `{"version":1,"elemente":{"A":{` + basis + `,"kennung":"x"}}}`,
		"name_ziffer_vorn":      `{"version":1,"elemente":{"1a":{` + basis + `,"kennung":"x"}}}`,
		"name_leer":             `{"version":1,"elemente":{"":{` + basis + `,"kennung":"x"}}}`,
		"name_lang":             `{"version":1,"elemente":{"` + strings.Repeat("a", 49) + `":{` + basis + `,"kennung":"x"}}}`,
		"fenster_fehlt":         eintrag(`"art":"knopf","kennung":"x"`),
		"fenster_form":          eintrag(`"fenster":"Haupt","art":"knopf","kennung":"x"`),
		"art_fehlt":             eintrag(`"fenster":"f","kennung":"x"`),
		"art_auswahlfeld":       eintrag(`"fenster":"f","art":"auswahlfeld","kennung":"x"`),
		"art_sonstiges":         eintrag(`"fenster":"f","art":"sonstiges","kennung":"x"`),
		"ohne_merkmal":          eintrag(basis),
		"nur_klasse":            eintrag(basis + `,"klasse":"Button"`),
		"kennung_leer":          eintrag(basis + `,"kennung":"","beschriftung":"a"`),
		"klasse_leer":           eintrag(basis + `,"klasse":"","kennung":"x"`),
		"beschriftung_leer":     eintrag(basis + `,"beschriftung":"","kennung":"x"`),
		"feld_null":             eintrag(basis + `,"kennung":null,"beschriftung":"a"`),
		"feld_zahl":             eintrag(basis + `,"kennung":110`),
		"kennung_leerzeichen":   eintrag(basis + `,"kennung":"a b"`),
		"kennung_umlaut":        eintrag(basis + `,"kennung":"ä"`),
		"kennung_variabel":      eintrag(basis + `,"kennung":"[variabel]"`),
		"kennung_lang":          eintrag(basis + `,"kennung":"` + strings.Repeat("a", MaxKennung+1) + `"`),
		"klasse_form":           eintrag(basis + `,"kennung":"x","klasse":"a/b"`),
		"beschriftung_lang":     eintrag(basis + `,"beschriftung":"` + strings.Repeat("ü", MaxBeschriftung+1) + `"`),
		"beschriftung_zeile":    eintrag(basis + `,"beschriftung":"a\nb"`),
		"beschriftung_tab":      eintrag(basis + `,"beschriftung":"a\tb"`),
		"beschriftung_bidi":     eintrag(basis + `,"beschriftung":"a\u202eb"`),
		"beschriftung_format":   eintrag(basis + `,"beschriftung":"a\u200bb"`),
		"beschriftung_trenner":  eintrag(basis + `,"beschriftung":"a\u2028b"`),
		"beschriftung_leerraum": eintrag(basis + `,"beschriftung":"   "`),
		"beschriftung_nbsp":     eintrag(basis + `,"beschriftung":"\u00a0","kennung":"x"`),
		"beschriftung_ersatz":   eintrag(basis + `,"beschriftung":"a\ufffdb"`),
		"beschriftung_marke":    eintrag(basis + `,"beschriftung":"[Beschriftung entfernt]"`),
		"beschriftung_surrogat": eintrag(basis + `,"beschriftung":"a\ud800b"`),
		"kein_utf8":             eintrag(basis + `,"beschriftung":"a` + "\xff" + `"`),
		"zu_viele":              `{"version":1,"elemente":{` + strings.Join(viele, ",") + `}}`,
		"zu_gross":              `{"version":1,"elemente":{}}` + strings.Repeat(" ", MaxTabelleBytes),
	}
	for name, raw := range faelle {
		t.Run(name, func(t *testing.T) {
			if tab, err := Lesen([]byte(raw)); err != ErrTabelle || tab != nil {
				t.Fatal("angenommen", err)
			}
		})
	}
}

func TestTabelleGrenzenGeradeNoch(t *testing.T) {
	viele := make([]string, MaxEintraege)
	for i := range viele {
		viele[i] = fmt.Sprintf(`"e%d":{"fenster":"f","art":"knopf","kennung":"x"}`, i)
	}
	rand := `{"version":1,"elemente":{}}`
	for name, raw := range map[string]string{
		"eintraege":    `{"version":1,"elemente":{` + strings.Join(viele, ",") + `}}`,
		"bytes":        rand + strings.Repeat(" ", MaxTabelleBytes-len(rand)),
		"beschriftung": eintrag(`"fenster":"` + strings.Repeat("f", 48) + `","art":"knopf","beschriftung":"` + strings.Repeat("ü", MaxBeschriftung) + `"`),
		"kennung":      eintrag(`"fenster":"f","art":"knopf","kennung":"` + strings.Repeat("a", MaxKennung) + `","klasse":"Az09_.:-"`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Lesen([]byte(raw)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Eigenschaft: Was der Leser annimmt, erfüllt jede Grenze; er stürzt nie ab.
func FuzzTabelleLesen(f *testing.F) {
	f.Add([]byte(gueltig))
	f.Add([]byte(`{"version":1,"elemente":{"a":{"fenster":"f","art":"knopf","kennung":"x","beschriftung":"a\u202e"}}}`))
	f.Add([]byte(`{"version":1,"elemente":{}}{}`))
	f.Add([]byte(`{"version":1,"elemente":{"a":`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		tab, err := Lesen(raw)
		if err != nil {
			if tab != nil {
				t.Fatal("Tabelle trotz Fehler")
			}
			return
		}
		if len(raw) > MaxTabelleBytes || !utf8.Valid(raw) || !json.Valid(raw) {
			t.Fatal("Rohform angenommen")
		}
		var doc struct {
			Elemente map[string]map[string]string `json:"elemente"`
		}
		if json.Unmarshal(raw, &doc) != nil || len(doc.Elemente) > MaxEintraege {
			t.Fatal("Form angenommen")
		}
		for name := range doc.Elemente {
			e, ok := tab.Eintrag(name)
			if !ok || (e.Kennung == "" && strings.TrimSpace(e.Beschriftung) == "") || utf8.RuneCountInString(e.Beschriftung) > MaxBeschriftung || len(e.Kennung) > MaxKennung || len(e.Klasse) > MaxKennung {
				t.Fatal("Grenze verletzt", e)
			}
			for _, r := range e.Beschriftung {
				if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
					t.Fatal("Steuerzeichen angenommen")
				}
			}
		}
	})
}
