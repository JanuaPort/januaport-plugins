package oberflaeche

import (
	"encoding/json"
	"testing"
)

// JanuaPort/januaport#2163: Kennungen werden in der Ausgabe wie Beschriftungen gefiltert.
func TestAufbauKennungGefiltert(t *testing.T) {
	tab, err := Lesen([]byte(`{"version":1,"elemente":{
	 "suche":{"fenster":"rechnung","art":"eingabefeld","kennung":"txtSucheZeppelin20261"},
	 "erfassen":{"fenster":"rechnung","art":"knopf","beschriftung":"Erfassen"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, kennung, knopf, titel string
		vergleich                   []string
		unvollstaendig              bool
		want                        string
	}{
		{name: "Personenname plus Nummer", kennung: "Kunde_Mustermann_4711123", knopf: "Mustermann 4711123", want: Variabel},
		{name: "eigener Name ohne Ausgabe", kennung: "Kunde_Mustermann", knopf: "Mustermann 4711123", want: Variabel},
		{name: "CamelCase", kennung: "btnMustermannOeffnen", vergleich: []string{"Mustermann, Max"}, want: Variabel},
		{name: "Abkürzung vor Wort", kennung: "XMLMustermann", vergleich: []string{"Mustermann"}, want: Variabel},
		{name: "Ziffer vor Wort", kennung: "row7Mustermann", vergleich: []string{"Mustermann"}, want: Variabel},
		{name: "Wort vor Ziffer", kennung: "Mustermann7", vergleich: []string{"Mustermann"}, want: Variabel},
		{name: "ungetrennter Teil", kennung: "btn_McMuster", vergleich: []string{"mcmuster"}, want: Variabel},
		{name: "Umlaut ausgeschrieben", kennung: "btnMueller", vergleich: []string{"Müller"}, want: Variabel},
		{name: "Umlaut ohne Punkte", kennung: "btn_Muller", vergleich: []string{"Müller"}, want: Variabel},
		{name: "Ö und Ü", kennung: "lblKoenigsbrueck", vergleich: []string{"Königsbrück"}, want: Variabel},
		{name: "scharfes S", kennung: "lblWeiss", vergleich: []string{"Weiß"}, want: Variabel},
		{name: "Cedille", kennung: "btnCelik", vergleich: []string{"Çelik"}, want: Variabel},
		{name: "Akzent", kennung: "btnJose", vergleich: []string{"José"}, want: Variabel},
		{name: "Hatschek", kennung: "btnNovak", vergleich: []string{"Novák"}, want: Variabel},
		{name: "durchgestrichenes L", kennung: "btnLukasz", vergleich: []string{"Łukasz"}, want: Variabel},
		{name: "S mit Cedille", kennung: "btnSahin", vergleich: []string{"Şahin"}, want: Variabel},
		{name: "durchgestrichenes O", kennung: "btnSoren", vergleich: []string{"Søren"}, want: Variabel},
		{name: "I ohne Punkt", kennung: "btnYildiz", vergleich: []string{"Yıldız"}, want: Variabel},
		{name: "I mit Punkt", kennung: "btnIpek", vergleich: []string{"İpek"}, want: Variabel},
		{name: "Akzent als eigenes Zeichen", kennung: "btnJose", vergleich: []string{"Jose\u0301"}, want: Variabel},
		{name: "Umlaut als eigenes Zeichen", kennung: "btnMueller", vergleich: []string{"Mu\u0308ller"}, want: Variabel},
		{name: "kurzes Wort, CamelCase", kennung: "btnOttoOeffnen", vergleich: []string{"Otto"}, want: Variabel},
		{name: "kurzes Wort nach Abkürzung", kennung: "XMLOtto", vergleich: []string{"Otto"}, want: Variabel},
		{name: "kurzes Wort neben Ziffer", kennung: "otto7", vergleich: []string{"Otto"}, want: Variabel},
		{name: "kurzes Wort ungetrennt", kennung: "btn_McOt", vergleich: []string{"mcot"}, want: Variabel},
		{name: "Umlaut und Akzent", kennung: "btnMuellerova", vergleich: []string{"Müllerová"}, want: Variabel},
		{name: "Name mit innerem Großbuchstaben", kennung: "btnMcDonald", vergleich: []string{"McDonald"}, want: Variabel},
		{name: "Kennung anders getrennt", kennung: "btnMusterMann", vergleich: []string{"Mustermann"}, want: Variabel},
		{name: "Kennung mit Trennzeichen im Namen", kennung: "btnMuster_Mann", vergleich: []string{"Mustermann"}, want: Variabel},
		{name: "ohne Groß-/Klein-Grenze", kennung: "btnmustermann", vergleich: []string{"Mustermann"}, want: Variabel},
		{name: "fünf Zeichen im Wort", kennung: "btnbauer", vergleich: []string{"Bauer"}, want: Variabel},
		{name: "vier Zeichen im Wort zählen nicht", kennung: "btnablage", vergleich: []string{"Blag"}, want: "btnablage"},
		{name: "Tabellenwort im Wort", kennung: "btnrechnungneu", titel: "Rechnung erfassen", want: "btnrechnungneu"},
		{name: "Fenstertitel", kennung: "btnNordwind", titel: "Nordwind - Stammdaten", want: Variabel},
		{name: "vier Ziffern", kennung: "row_2024", want: Variabel},
		{name: "Zahl über 16 Bit", kennung: "65536", want: Variabel},
		{name: "drei Ziffern bleiben", kennung: "btn123", want: "btn123"},
		{name: "Win32-Nummer bleibt", kennung: "1003", want: "1003"},
		{name: "größte Win32-Nummer bleibt", kennung: "65535", want: "65535"},
		{name: "Win32-Nummer als Wert im Fenster", kennung: "1003", vergleich: []string{"1003"}, want: Variabel},
		{name: "harmlos bleibt", kennung: "btnSpeichern", knopf: "Speichern", vergleich: []string{"Müller"}, want: "btnSpeichern"},
		{name: "zwei Zeichen zählen nicht", kennung: "btnAb", vergleich: []string{"Ab"}, want: "btnAb"},
		{name: "Tabellenkennung trotz Treffer", kennung: "txtSucheZeppelin20261", vergleich: []string{"Zeppelin"}, want: "txtSucheZeppelin20261"},
		{name: "Tabellenwort im Titel", kennung: "btnRechnungLoeschen", titel: "Rechnung erfassen", want: "btnRechnungLoeschen"},
		{name: "Tabellenwort deckt den Namen nicht", kennung: "btnRechnungMustermann", titel: "Rechnung Mustermann", want: Variabel},
		{name: "unvollständig", kennung: "btnSpeichern", unvollstaendig: true, want: Variabel},
		{name: "unvollständig, Tabellenkennung", kennung: "txtSucheZeppelin20261", unvollstaendig: true, want: "txtSucheZeppelin20261"},
		{name: "unvollständig, leer", kennung: "", unvollstaendig: true, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			titel := tc.titel
			if titel == "" {
				titel = "Fenster"
			}
			b := neuBau(titel)
			b.knopf(tc.knopf, tc.kennung)
			b.l.Vergleich = tc.vergleich
			b.l.VergleichVollstaendig = !tc.unvollstaendig
			if got := einzigeKennung(t, tab, &b.l); got != tc.want {
				t.Fatalf("%q, erwartet %q", got, tc.want)
			}
		})
	}
}

// Ein geliehener oder abweichender Name eines Knopfs wird nicht ausgegeben, zählt aber zum Abgleich seiner Kennung.
// Bei Feldern ist der Text davor freier Text (testdata/filter) und zählt nicht.
func TestAufbauKennungUndEigenerName(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		k    Knoten
		want string
	}{
		{"geliehener Name am Knopf", "Mustermann", Knoten{Typ: TypKontrollkaestchen, Name: "Mustermann", Kennung: "chkMustermann"}, Variabel},
		{"kurzer eigener Name", "", Knoten{Typ: TypSonstiges, Name: "Otto", Kennung: "pnlOtto"}, Variabel},
		{"eigener Name ohne Wortgrenze", "", Knoten{Typ: TypSonstiges, Name: "Mustermann", Kennung: "pnlmustermann"}, Variabel},
		{"abweichender Fenstertext", "", Knoten{Typ: TypKnopf, Name: "Mustermann", Kennung: "btnMustermann", Handle: 5, Fenstertext: "Ok", HatFenstertext: true}, Variabel},
		{"Feld mit Text davor", "Kunde Muster", Knoten{Typ: TypEingabefeld, Name: "Kunde Muster", Kennung: "txtKunde"}, "txtKunde"},
		{"Feld mit eigenem Namen", "Suche", Knoten{Typ: TypEingabefeld, Name: "Kunde Muster", Kennung: "txtKunde"}, Variabel},
		{"sonstiges mit eigenem Namen", "", Knoten{Typ: TypSonstiges, Name: "Mustermann", Kennung: "pnlMustermann"}, Variabel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := neuBau("Fenster")
			if tc.text != "" {
				b.text(tc.text)
			}
			b.k(tc.k)
			if got := einzigeKennung(t, tabelle(t), &b.l); got != tc.want {
				t.Fatalf("%q, erwartet %q", got, tc.want)
			}
		})
	}
}

func TestAufbauKennungImHinweisfenster(t *testing.T) {
	b := neuBau("Hinweis Mustermann")
	b.l.Hinweisfenster = true
	b.knopf("OK", "btnMustermann")
	if got := einzigeKennung(t, tabelle(t), &b.l); got != Variabel {
		t.Fatal(got)
	}
}

func einzigeKennung(t *testing.T, tab *Tabelle, l *Lesung) string {
	t.Helper()
	raw := Aufbau(tab, l, Ziel{Eintrag: "erfassen", Fenster: "rechnung"})
	a := struct{ Elemente []struct{ Kennung string } }{}
	if !pruefeAufbau(raw) || json.Unmarshal(raw, &a) != nil || len(a.Elemente) != 1 {
		t.Fatal("Form verletzt", string(raw))
	}
	return a.Elemente[0].Kennung
}

// Bedingung aus JanuaPort/januaport#2163: Eine Kennung, die wörtlich in der Tabelle steht, wird nie ersetzt, sonst
// erkennt der Kern das belegte Ziel nicht.
func TestAufbauTabellenkennungNieVariabel(t *testing.T) {
	const kennung = "txtZeppelin_20261"
	tab, err := Lesen([]byte(`{"version":1,"elemente":{
	 "suche":{"fenster":"rechnung","art":"eingabefeld","kennung":"` + kennung + `"},
	 "buchen":{"fenster":"rechnung","art":"knopf","kennung":"110"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		bau  func(b *bau)
		want string
	}{
		{"unvollständig", func(b *bau) { b.knopf("", kennung); b.l.VergleichVollstaendig = false }, kennung},
		{"Ziffernfolge", func(b *bau) { b.knopf("", kennung) }, kennung},
		{"Treffer im Abgleich", func(b *bau) { b.knopf("", kennung); b.l.Vergleich = []string{"Zeppelin", "20261"} }, kennung},
		{"Treffer im eigenen Namen", func(b *bau) { b.knopf("Zeppelin 20261", kennung) }, kennung},
		{"gleich dem Fensterhandle", func(b *bau) {
			b.k(Knoten{Eltern: 0, Typ: TypKnopf, Kennung: "110", Handle: 110, HatFenstertext: true})
		}, "110"},
		{"Knopf im Hinweisfenster", func(b *bau) { b.l.Hinweisfenster = true; b.knopf("Zeppelin", kennung) }, kennung},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := neuBau("Fenster")
			tc.bau(b)
			if got := einzigeKennung(t, tab, &b.l); got != tc.want {
				t.Fatalf("%q, erwartet %q", got, tc.want)
			}
		})
	}
}
