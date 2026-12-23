package oberflaeche

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Baukasten für synthetische Lesungen. Index 0 ist immer das Fenster.
type bau struct{ l Lesung }

func neuBau(titel string) *bau {
	return &bau{Lesung{Knoten: []Knoten{{Eltern: -1, Typ: TypFenster, Name: titel, Klasse: "TestKlasse", Framework: "Win32", Handle: 1000}},
		BaumVollstaendig: true, VergleichVollstaendig: true}}
}

func (b *bau) k(k Knoten) int {
	b.l.Knoten = append(b.l.Knoten, k)
	return len(b.l.Knoten) - 1
}

// knopf ist ein Win32-Knopf mit eigener Beschriftung.
func (b *bau) knopf(name, kennung string) int {
	h := uint64(2000 + len(b.l.Knoten))
	return b.k(Knoten{Eltern: 0, Typ: TypKnopf, Name: name, Kennung: kennung, Klasse: "Button", Framework: "Win32", Handle: h, Fenstertext: name, HatFenstertext: true,
		Rechteck: Rechteck{1, 2, 3, 4}})
}

func (b *bau) text(name string) int {
	return b.k(Knoten{Eltern: 0, Typ: TypText, Name: name, Klasse: "Static", Framework: "Win32", Handle: uint64(3000 + len(b.l.Knoten))})
}

type ausgabe struct {
	Version        int    `json:"version"`
	Eintrag        string `json:"eintrag"`
	Fenster        string `json:"fenster"`
	Hinweisfenster bool   `json:"hinweisfenster"`
	Elemente       []struct {
		Nummer       int     `json:"nummer"`
		Art          Art     `json:"art"`
		Kennung      string  `json:"kennung"`
		Klasse       string  `json:"klasse"`
		Beschriftung *string `json:"beschriftung"`
	} `json:"elemente"`
}

func tabelle(t testing.TB) *Tabelle {
	t.Helper()
	tab, err := Lesen([]byte(`{"version":1,"elemente":{
	 "buchen":{"fenster":"hauptfenster","art":"knopf","kennung":"110","beschriftung":"Buchen"},
	 "nummer":{"fenster":"hauptfenster","art":"eingabefeld","beschriftung":"Rechnungsnummer"},
	 "muster":{"fenster":"hauptfenster","art":"knopf","beschriftung":"Muster anlegen"},
	 "jahr":{"fenster":"hauptfenster","art":"knopf","beschriftung":"Abschluss 2026"},
	 "formular":{"fenster":"hauptfenster","art":"knopf","beschriftung":"Formular 100"},
	 "seite":{"fenster":"hauptfenster","art":"menuepunkt","beschriftung":"www.intern"},
	 "konto":{"fenster":"hauptfenster","art":"eingabefeld","beschriftung":"Konto 4400"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return tab
}

func baue(t testing.TB, l *Lesung, extra ...string) (ausgabe, []byte) {
	t.Helper()
	return baueFuer(t, l, "buchen", extra...)
}

func baueFuer(t testing.TB, l *Lesung, eintrag string, extra ...string) (ausgabe, []byte) {
	t.Helper()
	raw := Aufbau(tabelle(t), l, Ziel{Eintrag: eintrag, Fenster: "hauptfenster", Vergleich: extra})
	if !pruefeAufbau(raw) {
		t.Fatal("Form verletzt", string(raw))
	}
	var a ausgabe
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err, string(raw))
	}
	return a, raw
}

// label liefert die Beschriftung des Elements mit der Kennung; "-" heißt: Feld fehlt.
func label(t *testing.T, a ausgabe, kennung string) string {
	t.Helper()
	for _, e := range a.Elemente {
		if e.Kennung == kennung {
			if e.Beschriftung == nil {
				return "-"
			}
			return *e.Beschriftung
		}
	}
	t.Fatal("Element fehlt", kennung, a.Elemente)
	return ""
}

func TestAufbauVertragsform(t *testing.T) {
	b := neuBau("Buchungserfassung (Demo)")
	b.knopf("Übernehmen", "btnBuchen")
	_, raw := baue(t, &b.l)
	want := `{"version":1,"eintrag":"buchen","fenster":"hauptfenster","hinweisfenster":false,"elemente":[{"nummer":1,"art":"knopf","kennung":"btnBuchen","klasse":"Button","beschriftung":"Übernehmen"}]}`
	if string(raw) != want {
		t.Fatal(string(raw))
	}
	for name, got := range map[string][]byte{
		"ohne_lesung": Aufbau(tabelle(t), nil, Ziel{Eintrag: "buchen", Fenster: "hauptfenster"}),
		"unbekannt":   Aufbau(nil, nil, Ziel{}),
		"halb":        Aufbau(tabelle(t), nil, Ziel{Eintrag: "buchen"}),
	} {
		if !pruefeAufbau(got) {
			t.Fatal(name, "Form verletzt", string(got))
		}
		var a map[string]any
		if json.Unmarshal(got, &a) != nil || a["version"] != float64(1) || len(a) != 5 {
			t.Fatal(name, string(got))
		}
		if e, ok := a["elemente"].([]any); !ok || len(e) != 0 {
			t.Fatal(name, "elemente muss leere Liste sein", string(got))
		}
		if name != "ohne_lesung" && (a["eintrag"] != "" || a["fenster"] != "") {
			t.Fatal(string(got))
		}
	}
}

// SEC L2: Knopfbeschriftungen mit Kundenbezug.
func TestAufbauBeschriftungen(t *testing.T) {
	for _, tc := range []struct {
		name, knopf, want string
		vergleich         []string // aus dem Fenster
		extra             []string // Laufeingabe, Kontoname
	}{
		{name: "Akte Müller öffnen", knopf: "Akte Müller öffnen", vergleich: []string{"Müller, Hans | 12"}, want: Entfernt},
		{name: "Abmelden (MMuster)", knopf: "Abmelden (MMuster)", extra: []string{`DOMAENE\mmuster`}, want: Entfernt},
		{name: "Kundennummer im Knopf", knopf: "Kunde 10023 öffnen", want: Entfernt},
		{name: "zwei Ziffern bleiben", knopf: "Ebene 12", want: "Ebene 12"},
		{name: "drei Ziffern", knopf: "Raum 123", want: Entfernt},
		{name: "E-Mail", knopf: "an hans@example", want: Entfernt},
		{name: "Web-Adresse", knopf: "http://intern", want: Entfernt},
		{name: "www", knopf: "www.intern öffnen", want: Entfernt},
		{name: "Domäne", knopf: "kunde-muster.de öffnen", want: Entfernt},
		{name: "Pfad", knopf: `\\server\Müller`, want: Entfernt},
		{name: "Laufwerk", knopf: `C:\Akten`, want: Entfernt},
		{name: "61 Zeichen", knopf: strings.Repeat("a", 61), want: Entfernt},
		{name: "60 Zeichen", knopf: strings.Repeat("a", 60), want: strings.Repeat("a", 60)},
		{name: "zweizeilig", knopf: "eins\nzwei", want: Entfernt},
		{name: "bidi", knopf: "Ok \u202egnirts", want: Entfernt},
		{name: "Zeilentrenner", knopf: "a\u2029b", want: Entfernt},
		{name: "Laufeingabe", knopf: "Vorgang Zeppelin", extra: []string{"ZEPPELIN GmbH"}, want: Entfernt},
		{name: "Fenstertitel", knopf: "Stammdaten Zeppelin", vergleich: []string{"Zeppelin - Stammdaten"}, want: Entfernt},
		{name: "zwei Zeichen zählen nicht", knopf: "Ab zu", vergleich: []string{"ab zu"}, want: "Ab zu"},
		{name: "Teilwort zählt nicht", knopf: "Buchhaltung", vergleich: []string{"Buch"}, want: "Buchhaltung"},
		{name: "Umlaut zählt zum Wort", knopf: "Büro", vergleich: []string{"ro"}, want: "Büro"},
		{name: "Tabelle schlägt Abgleich", knopf: "Muster anlegen", vergleich: []string{"Muster"}, want: "Muster anlegen"},
		{name: "Tabelle schlägt Form", knopf: "Abschluss 2026", want: "Abschluss 2026"},
		{name: "Tabelle schlägt Ziffern", knopf: "Formular 100", want: "Formular 100"},
		{name: "Tabelle schlägt Adresse", knopf: "www.intern", want: "www.intern"},
		{name: "Ziffern fast wie Tabelle", knopf: "Formular 101", want: Entfernt},
		{name: "IP-Adresse", knopf: "an 10.0.0.1", want: Entfernt},
		{name: "mailto", knopf: "mailto:hans", want: Entfernt},
		{name: "Punkt in voller Breite", knopf: "kunde\uff0ede", want: Entfernt},
		{name: "getarnter Punkt", knopf: "kunde[.]de", want: Entfernt},
		{name: "nur Leerraum", knopf: " \u00a0 ", want: Entfernt},
		{name: "Ersatzzeichen", knopf: "a\ufffdb", want: Entfernt},
		{name: "fast wie Tabelle", knopf: "Muster anlegen!", vergleich: []string{"Muster"}, want: Entfernt},
		{name: "harmlos", knopf: "Speichern", vergleich: []string{"Müller"}, want: "Speichern"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := neuBau("Fenster")
			b.knopf(tc.knopf, "k")
			b.l.Vergleich = tc.vergleich
			a, _ := baue(t, &b.l, tc.extra...)
			if got := label(t, a, "k"); got != tc.want {
				t.Fatalf("%q, erwartet %q", got, tc.want)
			}
		})
	}
}

func TestAufbauAbgleichQuellenImBaum(t *testing.T) {
	// Fenstertitel der Wurzel und eines Kindfensters, Zeilen unter Datenbehältern.
	b := neuBau("Akte Alpha")
	kind := b.k(Knoten{Eltern: 0, Typ: TypFenster, Name: "Beta Stamm"})
	b.k(Knoten{Eltern: 0, Typ: TypTitelleiste, Name: "Gamma"})
	liste := b.k(Knoten{Eltern: kind, Typ: TypListe, Name: "Kunden"})
	b.k(Knoten{Eltern: liste, Typ: TypEintrag, Name: "Delta"})
	tab := b.k(Knoten{Eltern: 0, Typ: TypTabelle})
	zeile := b.k(Knoten{Eltern: tab, Typ: TypSonstiges})
	b.k(Knoten{Eltern: zeile, Typ: TypText, Name: "Epsilon"})
	namen := []string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon"}
	for i, n := range namen {
		b.knopf(n+" öffnen", fmt.Sprintf("k%d", i))
	}
	a, _ := baue(t, &b.l)
	for i, n := range namen {
		if got := label(t, a, fmt.Sprintf("k%d", i)); got != Entfernt {
			t.Error(n, got)
		}
	}
}

// SEC P1: Der Titel des gelesenen Fensters zählt bei jedem Typ der Wurzel zum Abgleich.
func TestAufbauTitelBeiJedemWurzeltyp(t *testing.T) {
	for _, typ := range []Typ{TypFenster, TypSonstiges, TypDokument, TypKnopf} {
		b := neuBau("Kunde Muster")
		b.l.Knoten[0].Typ = typ
		b.knopf("Muster öffnen", "m")
		b.knopf("Speichern", "s")
		if typ == TypDokument {
			// Unter einem Dokument entsteht kein Element; der Text darf erst recht nicht hinaus.
			if _, raw := baueFuer(t, &b.l, "nummer"); strings.Contains(string(raw), "Muster") {
				t.Error(typ, string(raw))
			}
			continue
		}
		a, _ := baue(t, &b.l)
		if label(t, a, "m") != Entfernt || label(t, a, "s") != "Speichern" {
			t.Error(typ, a.Elemente)
		}
	}
}

// SEC P2: Liegt ein Element der gesuchten Art in einem Dokument- oder Webbereich, sähe der Kern sonst ein
// scheinbar vollständiges Fenster ohne das gesuchte Element.
func TestAufbauGesuchteArtImDokument(t *testing.T) {
	web := Knoten{Eltern: 0, Typ: TypDokument, Kennung: "web"}
	ie := Knoten{Eltern: 0, Typ: TypSonstiges, Klasse: "Internet Explorer_Server", Kennung: "ie"}
	knopf := func(name string) Knoten { return Knoten{Typ: TypKnopf, Name: name, Kennung: "110"} }
	for name, tc := range map[string]struct {
		bereich Knoten
		inhalt  []Knoten
		eintrag string
		leer    bool
	}{
		"umbenannt":           {web, []Knoten{knopf("Sichern")}, "buchen", true},
		"umbenannt, IE":       {ie, []Knoten{knopf("Sichern")}, "buchen", true},
		"doppelt":             {web, []Knoten{knopf("Buchen"), knopf("Buchen")}, "buchen", true},
		"andere Art":          {web, []Knoten{{Typ: TypKontrollkaestchen, Name: "Merken"}, {Typ: TypText, Name: "Text"}}, "buchen", false},
		"leer":                {web, nil, "buchen", false},
		"Feld gesucht":        {web, []Knoten{knopf("Sichern")}, "nummer", false},
		"nur Bildlaufleiste":  {web, []Knoten{{Typ: TypBildlaufleiste}}, "buchen", false},
		"unbekannter Eintrag": {web, []Knoten{knopf("Sichern")}, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			b := neuBau("Fenster")
			b.knopf("Verwerfen", "v")
			bereich := b.k(tc.bereich)
			for _, k := range tc.inhalt {
				k.Eltern = bereich
				i := b.k(k)
				if k.Typ == TypBildlaufleiste {
					b.k(Knoten{Eltern: i, Typ: TypKnopf, Name: "Zeile hoch"})
				}
			}
			a, raw := baueFuer(t, &b.l, tc.eintrag)
			if tc.leer != (len(a.Elemente) == 0) {
				t.Fatal(string(raw))
			}
			if tc.eintrag != "" && (a.Eintrag != tc.eintrag || a.Fenster != "hauptfenster") {
				t.Fatal("Eintrag oder Fenster fehlt", string(raw))
			}
		})
	}
}

func TestAufbauAbgleichUnvollstaendig(t *testing.T) {
	for name, fall := range map[string]func(*Lesung, *Ziel){
		"fenster": func(l *Lesung, _ *Ziel) { l.VergleichVollstaendig = false },
		"aussen":  func(_ *Lesung, z *Ziel) { z.Unvollstaendig = true },
	} {
		t.Run(name, func(t *testing.T) {
			b := neuBau("Fenster")
			b.knopf("Speichern", "s")
			b.knopf("Buchen", "110")
			b.k(Knoten{Eltern: 0, Typ: TypEingabefeld, Name: "Rechnungsnummer", Kennung: "f"})
			z := Ziel{Eintrag: "buchen", Fenster: "hauptfenster"}
			fall(&b.l, &z)
			var a ausgabe
			raw := Aufbau(tabelle(t), &b.l, z)
			if json.Unmarshal(raw, &a) != nil || !pruefeAufbau(raw) {
				t.Fatal(string(raw))
			}
			// Nur die Kennung aus der Tabelle bleibt, die übrigen sind unvollständig verglichen (#2163).
			var got []string
			for _, e := range a.Elemente {
				got = append(got, e.Kennung+":"+*e.Beschriftung)
			}
			if !slices.Equal(got, []string{Variabel + ":" + Entfernt, "110:Buchen", Variabel + ":Rechnungsnummer"}) {
				t.Fatal(got)
			}
		})
	}
}

// SEC L2 neu: Windows leiht Namen vom Text davor.
func TestAufbauGelieheneNamen(t *testing.T) {
	const geheim = "GEHEIM-Kunde Muster"
	// want "-": Beschriftung gilt als nicht vorhanden; Feld, Auswahlfeld und Liste tragen die Marke wie beim Kern.
	faelle := []struct {
		name string
		bau  func(b *bau)
		want string
	}{
		{"Eingabefeld", func(b *bau) {
			b.text(geheim)
			b.k(Knoten{Eltern: 0, Typ: TypEingabefeld, Name: geheim, Kennung: "x", Klasse: "Edit", Handle: 5})
		}, Entfernt},
		{"Auswahlfeld", func(b *bau) {
			b.text(geheim)
			b.k(Knoten{Eltern: 0, Typ: TypAuswahlfeld, Name: geheim, Kennung: "x", Klasse: "ComboBox", Handle: 5})
		}, Entfernt},
		{"Liste", func(b *bau) {
			b.text(geheim)
			b.k(Knoten{Eltern: 0, Typ: TypListe, Name: geheim, Kennung: "x", Klasse: "ListBox", Handle: 5})
		}, Entfernt},
		{"Knopf ohne eigene Beschriftung", func(b *bau) {
			b.text(geheim)
			b.k(Knoten{Eltern: 0, Typ: TypKnopf, Name: geheim, Kennung: "x", Handle: 5, Fenstertext: "", HatFenstertext: true})
		}, "-"},
		{"Kontrollkästchen ohne eigene Beschriftung", func(b *bau) {
			b.text(geheim)
			b.k(Knoten{Eltern: 0, Typ: TypKontrollkaestchen, Name: geheim, Kennung: "x", Handle: 5, HatFenstertext: true})
		}, "-"},
		{"Optionsfeld ohne eigene Beschriftung", func(b *bau) {
			b.text(geheim)
			b.k(Knoten{Eltern: 0, Typ: TypOptionsfeld, Name: geheim, Kennung: "x", Handle: 5, HatFenstertext: true})
		}, "-"},
		{"ohne Handle nur Vorgänger", func(b *bau) {
			b.text(geheim)
			b.k(Knoten{Eltern: 0, Typ: TypKontrollkaestchen, Name: geheim, Kennung: "x"})
		}, "-"},
		{"Text nicht direkt davor", func(b *bau) {
			b.text(geheim)
			b.k(Knoten{Eltern: 0, Typ: TypEingabefeld, Kennung: "e"})
			b.k(Knoten{Eltern: 0, Typ: TypRegisterkarte, Name: geheim, Kennung: "x"})
		}, "-"},
		{"Name weicht vom Fenstertext ab", func(b *bau) {
			b.k(Knoten{Eltern: 0, Typ: TypKnopf, Name: geheim, Kennung: "x", Handle: 5, Fenstertext: "&Ok", HatFenstertext: true})
		}, "-"},
		{"Fenstertext nicht lesbar", func(b *bau) {
			b.k(Knoten{Eltern: 0, Typ: TypKnopf, Name: geheim, Kennung: "x", Handle: 5})
		}, "-"},
	}
	for _, tc := range faelle {
		t.Run(tc.name, func(t *testing.T) {
			b := neuBau("Fenster")
			tc.bau(b)
			a, raw := baue(t, &b.l)
			if got := label(t, a, "x"); got != tc.want {
				t.Fatal("Name übernommen", got)
			}
			if strings.Contains(string(raw), "GEHEIM") {
				t.Fatal(string(raw))
			}
		})
	}
	// Gegenprobe: eigene Beschriftung mit Kaufmanns-Und bleibt.
	b := neuBau("Fenster")
	b.text("Vorher")
	b.k(Knoten{Eltern: 0, Typ: TypKnopf, Name: "Drucken & Ablegen", Kennung: "x", Handle: 5, Fenstertext: "&Drucken && Ablegen", HatFenstertext: true})
	a, _ := baue(t, &b.l)
	if got := label(t, a, "x"); got != "Drucken & Ablegen" {
		t.Fatal(got)
	}
}

func TestAufbauEingabefeldName(t *testing.T) {
	for _, tc := range []struct{ name, feld, want string }{
		{"exakt", "Rechnungsnummer", "Rechnungsnummer"},
		{"Ziffern aus der Tabelle", "Konto 4400", "Konto 4400"},
		{"Doppelpunkt", "Rechnungsnummer:", Entfernt},
		{"klein", "rechnungsnummer", Entfernt},
		{"Leerzeichen", "Rechnungsnummer ", Entfernt},
		{"nur bei Knopf hinterlegt", "Buchen", Entfernt},
		{"Kundenname", "Müller", Entfernt},
		{"ohne Namen", "", "-"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := neuBau("Fenster")
			b.text(tc.feld) // Der Name eines Feldes stammt immer vom Text davor.
			b.k(Knoten{Eltern: 0, Typ: TypEingabefeld, Name: tc.feld, Kennung: "f", Handle: 5})
			a, _ := baue(t, &b.l)
			if got := label(t, a, "f"); got != tc.want {
				t.Fatal(got)
			}
		})
	}
}

func TestAufbauWasFehlt(t *testing.T) {
	b := neuBau("Fenster GEHEIM-TITEL")
	b.text("GEHEIM-TEXT")
	leiste := b.k(Knoten{Eltern: 0, Typ: TypTitelleiste, Kennung: "tb"})
	b.k(Knoten{Eltern: leiste, Typ: TypKnopf, Name: "Schließen", Kennung: "close"})
	sys := b.k(Knoten{Eltern: 0, Typ: TypMenueleiste, Kennung: "SystemMenuBar"})
	b.k(Knoten{Eltern: sys, Typ: TypMenuepunkt, Name: "System", Kennung: "sys1"})
	bild := b.k(Knoten{Eltern: 0, Typ: TypBildlaufleiste, Kennung: "sb"})
	b.k(Knoten{Eltern: bild, Typ: TypKnopf, Name: "Zeile hoch", Kennung: "up"})
	b.k(Knoten{Eltern: bild, Typ: TypGreifer, Kennung: "thumb"})
	tab := b.k(Knoten{Eltern: 0, Typ: TypTabelle, Name: "Kunden", Kennung: "grid"})
	zeile := b.k(Knoten{Eltern: tab, Typ: TypSonstiges, Kennung: "row"})
	b.k(Knoten{Eltern: zeile, Typ: TypKnopf, Name: "GEHEIM-ZEILE", Kennung: "rowbtn"})
	liste := b.k(Knoten{Eltern: 0, Typ: TypListe, Kennung: "list"})
	b.k(Knoten{Eltern: liste, Typ: TypEintrag, Name: "GEHEIM-EINTRAG", Kennung: "item"})
	b.k(Knoten{Eltern: 0, Typ: TypEintrag, Name: "GEHEIM-LOSE", Kennung: "lose"})
	baum := b.k(Knoten{Eltern: 0, Typ: TypBaum, Kennung: "tree"})
	b.k(Knoten{Eltern: baum, Typ: TypKontrollkaestchen, Name: "GEHEIM-BAUM", Kennung: "tc"})
	combo := b.k(Knoten{Eltern: 0, Typ: TypAuswahlfeld, Kennung: "combo"})
	b.k(Knoten{Eltern: combo, Typ: TypKnopf, Name: "Öffnen", Kennung: "cb"})
	web := b.k(Knoten{Eltern: 0, Typ: TypDokument, Name: "GEHEIM-SEITE", Kennung: "web"})
	b.k(Knoten{Eltern: web, Typ: TypKnopf, Name: "GEHEIM-WEBKNOPF", Kennung: "wb"})
	ie := b.k(Knoten{Eltern: 0, Typ: TypSonstiges, Klasse: "Internet Explorer_Server", Kennung: "ie"})
	b.k(Knoten{Eltern: ie, Typ: TypKnopf, Name: "GEHEIM-IE", Kennung: "iek"})
	menue := b.k(Knoten{Eltern: 0, Typ: TypMenueleiste, Kennung: "MenuBar"})
	b.k(Knoten{Eltern: menue, Typ: TypMenuepunkt, Name: "Datei", Kennung: "datei"})
	a, raw := baueFuer(t, &b.l, "nummer") // gesucht ist ein Feld, im Webbereich liegt keins (SEC P2)
	var got []string
	for i, e := range a.Elemente {
		got = append(got, e.Kennung+":"+string(e.Art))
		if e.Nummer != i+1 {
			t.Error("Nummerierung", e.Nummer, i)
		}
	}
	want := []string{"grid:liste", "list:liste", "tree:liste", "combo:auswahlfeld", "web:sonstiges", "ie:sonstiges", "MenuBar:sonstiges", "datei:menuepunkt"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if strings.Contains(string(raw), "GEHEIM") {
		t.Fatal(string(raw))
	}
}

func TestAufbauKennungKlasseVariabel(t *testing.T) {
	for _, tc := range []struct {
		name, kennung, klasse string
		handle                uint64
		wantK, wantKl         string
	}{
		{"gut", "btn.Ok_1:a-b", "WindowsForms10.BUTTON.app.0.1_r8_ad1", 77, "btn.Ok_1:a-b", "WindowsForms10.BUTTON.app.0.1_r8_ad1"},
		{"Leerzeichen", "Kunde Müller", "Internet Explorer", 77, Variabel, Variabel},
		{"zu lang", strings.Repeat("a", 129), strings.Repeat("b", 129), 77, Variabel, Variabel},
		{"gleich Handle", "788954", "TButton", 788954, Variabel, "TButton"},
		{"gleich Handle mit Vorzeichen", "-2147418112", "TButton", 0xFFFFFFFF80010000, Variabel, "TButton"},
		{"gleich Handle ohne Vorzeichen", "2147549184", "TButton", 0xFFFFFFFF80010000, Variabel, "TButton"},
		{"Zahl, nicht Handle", "110", "Button", 77, "110", "Button"},
		{"leer", "", "", 77, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := neuBau("Fenster")
			b.k(Knoten{Eltern: 0, Typ: TypKnopf, Kennung: tc.kennung, Klasse: tc.klasse, Handle: tc.handle, HatFenstertext: true})
			a, _ := baue(t, &b.l)
			if len(a.Elemente) != 1 || a.Elemente[0].Kennung != tc.wantK || a.Elemente[0].Klasse != tc.wantKl {
				t.Fatal(a.Elemente)
			}
		})
	}
}

func TestAufbauGrenzen(t *testing.T) {
	for _, tc := range []struct {
		name    string
		n, lang int
		want    int
	}{{"300", 300, 1, 300}, {"301", 301, 1, 0}, {"32KiB", 250, 120, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			b := neuBau("Fenster")
			for i := 0; i < tc.n; i++ {
				b.k(Knoten{Eltern: 0, Typ: TypSonstiges, Kennung: fmt.Sprintf("%s%d", strings.Repeat("k", tc.lang), i)})
			}
			a, raw := baue(t, &b.l)
			if len(a.Elemente) != tc.want || len(raw) > MaxAufbauBytes || a.Elemente == nil {
				t.Fatal(len(a.Elemente), len(raw))
			}
		})
	}
	b := neuBau("Fenster")
	b.knopf("Ok", "ok")
	b.l.BaumVollstaendig = false
	if a, _ := baue(t, &b.l); len(a.Elemente) != 0 {
		t.Fatal("gekürzter Aufbau", a.Elemente)
	}
}

// Im Hinweisfenster behält nur ein Knopf Text und Kennung; alles andere bleibt sichtbar, ohne beides.
func TestAufbauHinweisfenster(t *testing.T) {
	b := neuBau("Hinweis")
	b.l.Hinweisfenster = true
	b.text("Datensatz Müller ist gesperrt")
	b.k(Knoten{Eltern: 0, Typ: TypEingabefeld, Kennung: "f", Name: "Rechnungsnummer"})
	b.k(Knoten{Eltern: 0, Typ: TypKontrollkaestchen, Kennung: "c", Name: "Nicht mehr"})
	b.k(Knoten{Eltern: 0, Typ: TypSonstiges, Kennung: "p"})
	b.knopf("OK", "2")
	_, raw := baue(t, &b.l)
	want := `{"version":1,"eintrag":"buchen","fenster":"hauptfenster","hinweisfenster":true,"elemente":[` +
		`{"nummer":1,"art":"eingabefeld","kennung":"","klasse":"","beschriftung":"[Beschriftung entfernt]"},` +
		`{"nummer":2,"art":"kontrollkaestchen","kennung":"","klasse":"","beschriftung":"[Beschriftung entfernt]"},` +
		`{"nummer":3,"art":"sonstiges","kennung":"","klasse":""},` +
		`{"nummer":4,"art":"knopf","kennung":"2","klasse":"Button","beschriftung":"OK"}]}`
	if string(raw) != want {
		t.Fatal(string(raw))
	}
}

func TestAufbauVergleichBleibtDrin(t *testing.T) {
	b := neuBau("GEHEIMTITEL")
	b.l.Vergleich = []string{"GEHEIMZEILE", "GEHEIMWERT"}
	b.knopf("Speichern", "s")
	_, raw := baue(t, &b.l, "GEHEIMEINGABE", "GEHEIMKONTO")
	if low := strings.ToLower(string(raw)); strings.Contains(low, "geheim") {
		t.Fatal(string(raw))
	}
}

func TestEingabeTexte(t *testing.T) {
	got, ok := EingabeTexte(json.RawMessage(`{"kunde":"Müller","n":12345,"tief":[{"x":"Zeppelin"},true,null]}`))
	slices.Sort(got)
	if !ok || !slices.Equal(got, []string{"12345", "Müller", "Zeppelin"}) {
		t.Fatal(got, ok)
	}
	if _, ok := EingabeTexte(json.RawMessage(`{kaputt`)); ok {
		t.Fatal("unlesbare Eingabe gilt als vollständig")
	}
}

func TestTypAusUIA(t *testing.T) {
	for ct, want := range map[int32]Typ{
		50000: TypKnopf, 50031: TypKnopf, 50011: TypMenuepunkt, 50002: TypKontrollkaestchen, 50013: TypOptionsfeld, 50019: TypRegisterkarte,
		50004: TypEingabefeld, 50003: TypAuswahlfeld, 50008: TypListe, 50023: TypBaum, 50028: TypTabelle, 50036: TypTabelle,
		50007: TypEintrag, 50024: TypEintrag, 50029: TypEintrag, 50035: TypEintrag, 50020: TypText, 50030: TypDokument, 50032: TypFenster,
		50037: TypTitelleiste, 50014: TypBildlaufleiste, 50010: TypMenueleiste, 50027: TypGreifer, 50033: TypSonstiges, 50025: TypSonstiges, 0: TypSonstiges,
	} {
		if got := TypAusUIA(ct); got != want {
			t.Error(ct, got, want)
		}
	}
}

// Die Regeln, nach denen der Adapter getrennt liest, sind dieselben wie in der Ausgabe.
func TestAdapterRegeln(t *testing.T) {
	for _, typ := range []Typ{TypListe, TypBaum, TypTabelle, TypAuswahlfeld, TypEintrag} {
		if !IstDatenbehaelter(Knoten{Typ: typ}) {
			t.Error("kein Datenbehälter", typ)
		}
	}
	for _, typ := range []Typ{TypSonstiges, TypFenster, TypKnopf, TypDokument, TypEingabefeld, TypMenueleiste} {
		if IstDatenbehaelter(Knoten{Typ: typ}) {
			t.Error("Datenbehälter", typ)
		}
	}
	for _, tc := range []struct {
		typ     Typ
		inDaten bool
		want    bool
	}{{TypFenster, false, true}, {TypTitelleiste, false, true}, {TypText, true, true}, {TypEintrag, true, true}, {TypText, false, false}, {TypKnopf, false, false}, {TypEingabefeld, false, false}} {
		if got := NameZaehltZumAbgleich(Knoten{Typ: tc.typ}, tc.inDaten); got != tc.want {
			t.Error(tc, got)
		}
	}
}

func TestSuche(t *testing.T) {
	voll := Eintrag{Fenster: "f", Art: ArtKnopf, Kennung: "110", Klasse: "Button", Beschriftung: "Buchen"}
	basis := func() *bau {
		b := neuBau("Fenster")
		b.knopf("Buchen", "110")
		return b
	}
	for _, tc := range []struct {
		name string
		e    Eintrag
		bau  func(b *bau)
		want int
	}{
		{name: "genau einer", e: voll, want: 1},
		{name: "nur Kennung", e: Eintrag{Art: ArtKnopf, Kennung: "110"}, want: 1},
		{name: "nur Beschriftung", e: Eintrag{Art: ArtKnopf, Beschriftung: "Buchen"}, want: 1},
		{name: "andere Art", e: Eintrag{Art: ArtMenuepunkt, Kennung: "110"}, want: 0},
		{name: "andere Kennung", e: Eintrag{Art: ArtKnopf, Kennung: "111", Beschriftung: "Buchen"}, want: 0},
		{name: "andere Klasse", e: Eintrag{Art: ArtKnopf, Kennung: "110", Klasse: "TButton"}, want: 0},
		{name: "andere Beschriftung", e: Eintrag{Art: ArtKnopf, Kennung: "110", Beschriftung: "Übernehmen"}, want: 0},
		{name: "Teil der Beschriftung", e: Eintrag{Art: ArtKnopf, Beschriftung: "Buch"}, want: 0},
		{name: "Groß und klein", e: Eintrag{Art: ArtKnopf, Beschriftung: "buchen"}, want: 0},
		{name: "zwei gleiche", e: Eintrag{Art: ArtKnopf, Beschriftung: "Buchen"}, bau: func(b *bau) { b.knopf("Buchen", "111") }, want: 2},
		{name: "Kennung ist Handle", e: Eintrag{Art: ArtKnopf, Kennung: "555"}, bau: func(b *bau) {
			b.k(Knoten{Eltern: 0, Typ: TypKnopf, Kennung: "555", Handle: 555, HatFenstertext: true})
		}, want: 0},
		{name: "Variabel-Marke trifft nie", e: Eintrag{Art: ArtKnopf, Kennung: Variabel}, bau: func(b *bau) {
			b.k(Knoten{Eltern: 0, Typ: TypKnopf, Kennung: "a b"})
		}, want: 0},
		{name: "geliehener Name", e: Eintrag{Art: ArtKontrollkaestchen, Beschriftung: "Müller"}, bau: func(b *bau) {
			b.text("Müller")
			b.k(Knoten{Eltern: 0, Typ: TypKontrollkaestchen, Name: "Müller", Handle: 9, HatFenstertext: true})
		}, want: 0},
		{name: "Eingabefeld nach Text davor", e: Eintrag{Art: ArtEingabefeld, Beschriftung: "Rechnung"}, bau: func(b *bau) {
			b.text("Rechnung")
			b.k(Knoten{Eltern: 0, Typ: TypEingabefeld, Name: "Rechnung", Kennung: "101", Handle: 9})
		}, want: 1},
		{name: "Titelleiste zählt nicht", e: Eintrag{Art: ArtKnopf, Beschriftung: "Buchen"}, bau: func(b *bau) {
			l := b.k(Knoten{Eltern: 0, Typ: TypTitelleiste})
			b.k(Knoten{Eltern: l, Typ: TypKnopf, Name: "Buchen"})
		}, want: 1},
		{name: "Tabellenzeile zählt nicht", e: Eintrag{Art: ArtKnopf, Beschriftung: "Buchen"}, bau: func(b *bau) {
			l := b.k(Knoten{Eltern: 0, Typ: TypTabelle})
			b.k(Knoten{Eltern: l, Typ: TypKnopf, Name: "Buchen"})
		}, want: 1},
		{name: "Webbereich wird durchsucht", e: Eintrag{Art: ArtKnopf, Beschriftung: "Senden"}, bau: func(b *bau) {
			l := b.k(Knoten{Eltern: 0, Typ: TypDokument})
			b.k(Knoten{Eltern: l, Typ: TypKnopf, Name: "Senden"})
		}, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := basis()
			if tc.bau != nil {
				tc.bau(b)
			}
			got := Suche(b.l, tc.e)
			if len(got) != tc.want {
				t.Fatal(got)
			}
		})
	}
	b := basis()
	got := Suche(b.l, voll)
	if len(got) != 1 || got[0].Handle != b.l.Knoten[1].Handle || got[0].Rechteck != (Rechteck{1, 2, 3, 4}) {
		t.Fatal(got)
	}
}
