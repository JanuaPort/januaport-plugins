package setup

// Die nachgebaute Welt: echte Ordner unter t.TempDir(), dazu Autostart, Eintrag, Zustand, Prozesse, Dialoge und Uhr
// als Attrappen. Jeder verändernde Schritt läuft durch welt.tu: Dort lässt er sich einmal scheitern, und dort lässt
// sich das Setup nach dem Schritt „beenden“ (Prozessende).

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

var errProbe = errors.New("probe")

type abbruch struct{}

type prozess struct {
	w             *welt
	exe           string
	fremdesKonto  bool
	fremdeSitzung bool
	ereignis      bool // hört auf „beenden“
	dateisperre   bool // hält instance.lock (ab 0.5.7)
	haengt        bool // endet trotz „beenden“ nicht
	kinder        func() bool
	tot           bool
	endetUm       time.Duration // endet von selbst zu diesem Zeitpunkt; 0 nie
	blindAb       int           // ab diesem Blick ist der Prozess nicht mehr prüfbar; 0 nie
	blicke        int
}

type welt struct {
	t                          *testing.T
	root, ziel, fenster, fremd string
	zustandsOrdner             string

	jetzt time.Duration

	autostart   AutostartStand
	linkNeu     string // Ziel des Startmenü-Eintrags „JanuaPort“
	linkAlt     string // Ziel des Eintrags „JanuaPort Bedienfeld“
	runRueckall bool

	eintrag *Eintrag

	rechner      Rechner
	rechnerFehl  bool
	offen        Offen
	offenSpaeter *Offen // Stand, sobald der Läufer beendet ist
	zugang       bool
	widerrufFehl bool
	widerrufen   int

	prozesse []*prozess
	gesperrt bool // das Setup hält die Instanzsperre
	zweites  bool // ein anderes Setup läuft
	belegt   bool

	signiert map[string]bool
	netz     bool

	dialoge      []Dialog
	antworten    []Antwort
	still        bool
	warteAbbruch time.Duration // Abbruch im Wartedialog ab diesem Zeitpunkt; 0 nie

	starts    []Start
	gezeigt   int
	toeten    []time.Duration // Zeitpunkte harter Beendigungen
	schritte  []string
	scheitern map[string]int
	abbruchAt int
	zaehler   int
	tot       bool

	nachSchritt     map[string]func() // läuft, nachdem der Schritt gewirkt hat
	neuerKinder     func() bool       // Kinder eines neu gestarteten Läufers
	falscheSumme    string
	version         string
	nutzlast        Nutzlast
	keinWebView     bool
	erhoeht         bool
	neuStartetNicht bool
	neuEndetNach    time.Duration // der neue Läufer startet und endet danach von selbst; 0 nie
}

func summe(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func neueNutzlast(version string) Nutzlast {
	l, b := []byte("laeufer "+version), []byte("bedienfeld "+version)
	return Nutzlast{Laeufer: Programm{l, summe(l)}, Bedienfeld: Programm{b, summe(b)}, Setup: []byte("setup " + version)}
}

// leereWelt: nichts installiert.
func leereWelt(t *testing.T) *welt {
	t.Helper()
	r, err := filepath.EvalSymlinks(t.TempDir()) // unter Windows kann TEMP ein Kurzname sein
	if err != nil {
		t.Fatal(err)
	}
	w := &welt{t: t, root: r,
		ziel:           filepath.Join(r, "Programs", "JanuaPort", "Laeufer"),
		fenster:        filepath.Join(r, "JanuaPort", "fenster"),
		fremd:          filepath.Join(r, "Downloads", "alt"),
		zustandsOrdner: filepath.Join(r, "JanuaPort", "desktop-runner"),
		signiert:       map[string]bool{}, scheitern: map[string]int{}, nachSchritt: map[string]func(){},
		version: "1.2.0", nutzlast: neueNutzlast("1.2.0"),
	}
	return w
}

func (w *welt) schreibe(pfad, inhalt string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(pfad, []byte(inhalt), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *welt) altOrdner(ordner string) {
	w.schreibe(filepath.Join(ordner, LaeuferExe), "laeufer 1.1.0")
	w.schreibe(filepath.Join(ordner, BedienfeldExe), "bedienfeld 1.1.0")
}

func (w *welt) laeufer(exe string) *prozess {
	p := &prozess{w: w, exe: exe, ereignis: true, dateisperre: true}
	w.prozesse = append(w.prozesse, p)
	return p
}

func (w *welt) bedienfeld(exe string) *prozess {
	p := &prozess{w: w, exe: exe}
	w.prozesse = append(w.prozesse, p)
	return p
}

// installiert: 1.1.0 liegt im Zielordner, wie es ein früheres Setup hinterlassen hat, und läuft.
func installierteWelt(t *testing.T) *welt {
	t.Helper()
	w := leereWelt(t)
	w.altOrdner(w.ziel)
	w.schreibe(filepath.Join(w.ziel, SetupExe), "setup 1.1.0")
	exe := filepath.Join(w.ziel, LaeuferExe)
	w.autostart = AutostartStand{Laeufer: exe, UeberAufgabe: true}
	w.linkNeu = filepath.Join(w.ziel, BedienfeldExe)
	w.eintrag = &Eintrag{Version: "1.1.0", Ordner: w.ziel, Entfernen: []string{filepath.Join(w.ziel, SetupExe), ArgumentEntfernen}}
	w.laeufer(exe)
	w.bedienfeld(filepath.Join(w.ziel, BedienfeldExe))
	return w
}

// vonHandWelt: entpackt in einen eigenen Ordner und mit `install` eingerichtet, ohne Eintrag.
func vonHandWelt(t *testing.T) *welt {
	t.Helper()
	w := leereWelt(t)
	w.altOrdner(w.fremd)
	w.schreibe(filepath.Join(w.fremd, "notiz.txt"), "eigene Datei")
	exe := filepath.Join(w.fremd, LaeuferExe)
	w.autostart = AutostartStand{Laeufer: exe, UeberAufgabe: true}
	w.linkAlt = filepath.Join(w.fremd, BedienfeldExe)
	w.signiert[exe] = true
	w.signiert[filepath.Join(w.fremd, BedienfeldExe)] = true
	w.laeufer(exe)
	w.bedienfeld(filepath.Join(w.fremd, BedienfeldExe))
	return w
}

// altlaeufer macht aus dem laufenden Läufer einen ohne Beenden-Ereignis.
func (w *welt) altlaeufer() *prozess {
	for _, p := range w.prozesse {
		if filepath.Base(p.exe) == LaeuferExe {
			p.ereignis = false
			return p
		}
	}
	w.t.Fatal("kein Läufer")
	return nil
}

func (w *welt) lebend(exe string) int {
	n := 0
	for _, p := range w.prozesse {
		if !p.tot && p.exe == exe {
			n++
		}
	}
	return n
}

func (w *welt) sperreBelegt() bool {
	for _, p := range w.prozesse {
		if !p.tot && p.dateisperre {
			return true
		}
	}
	return w.gesperrt
}

func (w *welt) tu(name string, f func() error) error {
	if w.tot {
		return errProbe
	}
	w.schritte = append(w.schritte, name)
	if w.scheitern[name] > 0 {
		w.scheitern[name]--
		return errProbe
	}
	err := f()
	if h := w.nachSchritt[name]; h != nil {
		h()
	}
	w.zaehler++
	if w.zaehler == w.abbruchAt {
		w.tot = true
		panic(abbruch{})
	}
	return err
}

// unterSperre: Tausch, Autostart, Eintrag und Löschen geschehen nur, während das Setup die Sperre hält (W4).
func (w *welt) unterSperre(name string) {
	if !w.gesperrt {
		w.t.Errorf("%s ohne Instanzsperre", name)
	}
}

type fDateien struct {
	OSDateien
	w *welt
}

func (f fDateien) OrdnerAnlegen(p string) error {
	return f.w.tu("anlegen:"+filepath.Base(p), func() error { return f.OSDateien.OrdnerAnlegen(p) })
}
func (f fDateien) Schreiben(p string, b []byte) error {
	return f.w.tu("schreiben:"+filepath.Base(p), func() error { return f.OSDateien.Schreiben(p, b) })
}
func (f fDateien) Hash(p string) (string, error) {
	h, err := f.OSDateien.Hash(p)
	if f.w.falscheSumme == filepath.Base(p) && filepath.Base(filepath.Dir(p)) == "Laeufer.neu" {
		f.w.falscheSumme = ""
		return "0", nil
	}
	return h, err
}
func (f fDateien) Umbenennen(von, nach string) error {
	name := "umbenennen:" + filepath.Base(von) + ">" + filepath.Base(nach)
	return f.w.tu(name, func() error {
		if von == f.w.ziel || nach == f.w.ziel && filepath.Base(von) == "Laeufer.neu" {
			if len(f.w.toeten) > 0 || f.w.zaehlerSperren() {
				f.w.unterSperre(name)
			}
		}
		// Windows benennt keinen Ordner um, aus dem ein Programm läuft.
		for _, p := range f.w.prozesse {
			if !p.tot && filepath.Dir(p.exe) == von {
				return errProbe
			}
		}
		return f.OSDateien.Umbenennen(von, nach)
	})
}
func (f fDateien) Loeschen(p string) error {
	return f.w.tu("loeschen:"+filepath.Base(p), func() error { return f.OSDateien.Loeschen(p) })
}

func (w *welt) zaehlerSperren() bool { return slices.Contains(w.schritte, "sperren") }

// loescheOhneVerweise steht für removeTree des Läufers: Verweise werden entfernt, nie betreten.
func loescheOhneVerweise(p string) error {
	info, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode().Type() == fs.ModeDir {
		entries, err := os.ReadDir(p)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := loescheOhneVerweise(filepath.Join(p, e.Name())); err != nil {
				return err
			}
		}
	}
	return os.Remove(p)
}

type fBaum struct{ w *welt }

func (f fBaum) Loeschen(p string) error {
	return f.w.tu("baum:"+filepath.Base(p), func() error { return loescheOhneVerweise(p) })
}

type fProzesse struct{ w *welt }

func (f fProzesse) Offen(name string) ([]Prozess, error) {
	var out []Prozess
	for _, p := range f.w.prozesse {
		if p.endetUm > 0 && f.w.jetzt >= p.endetUm {
			p.tot = true
		}
		if !p.tot && filepath.Base(p.exe) == name {
			out = append(out, p)
		}
	}
	return out, nil
}

func (p *prozess) Pruefen() (Befund, error) {
	if p.blicke++; p.blindAb > 0 && p.blicke >= p.blindAb {
		return Befund{}, errProbe
	}
	k := false
	if p.kinder != nil && !p.tot {
		k = p.kinder()
	}
	return Befund{Beendet: p.tot, SelbesKonto: !p.fremdesKonto, SelbeSitzung: !p.fremdeSitzung, Pfad: p.exe, Kinder: k}, nil
}
func (p *prozess) Beenden() error {
	return p.w.tu("hart:"+filepath.Base(p.exe), func() error {
		p.w.toeten = append(p.w.toeten, p.w.jetzt)
		p.tot = true
		return nil
	})
}
func (p *prozess) Schliessen() {}

type fLaeufer struct{ w *welt }

func (f fLaeufer) Beenden() (BeendenBefund, error) {
	var b BeendenBefund
	err := f.w.tu("beenden", func() error {
		for _, p := range f.w.prozesse {
			if p.tot || !p.ereignis || p.fremdesKonto || p.fremdeSitzung || filepath.Base(p.exe) != LaeuferExe {
				continue
			}
			if p.kinder != nil && p.kinder() {
				b.SkriptLaeuft = true
				return nil
			}
			if p.haengt {
				return errProbe
			}
			p.tot = true
			return nil
		}
		b.EreignisFehlt = true
		for _, p := range f.w.prozesse {
			if !p.tot && p.dateisperre {
				return errProbe // „ein Läufer ohne das Signal hält die Sperre“
			}
		}
		return nil
	})
	return b, err
}
func (f fLaeufer) BedienfeldBeenden(exe string) error {
	return f.w.tu("bedienfeld-beenden", func() error {
		for _, p := range f.w.prozesse {
			if p.exe == exe && !p.fremdesKonto {
				p.tot = true
			}
		}
		return nil
	})
}
func (f fLaeufer) Sperren() (func(), error) {
	err := f.w.tu("sperren", func() error {
		if f.w.sperreBelegt() {
			return errProbe
		}
		f.w.gesperrt = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return func() { f.w.gesperrt = false }, nil
}
func (f fLaeufer) Starten(s Start) error {
	name := "start:" + filepath.Base(s.Exe)
	return f.w.tu(name, func() error {
		f.w.starts = append(f.w.starts, s)
		if slices.Contains(s.Argumente, "zeigen") {
			f.w.gezeigt++
			return nil
		}
		if f.w.gesperrt {
			f.w.t.Errorf("Start von %s, während das Setup die Sperre hält", filepath.Base(s.Exe))
			return errProbe
		}
		if _, err := os.Stat(s.Exe); err != nil {
			return err
		}
		if filepath.Base(s.Exe) != LaeuferExe {
			f.w.bedienfeld(s.Exe)
			return nil
		}
		neu := strings.Contains(string(must(os.ReadFile(s.Exe))), f.w.version)
		if neu && f.w.neuStartetNicht {
			return nil
		}
		p := f.w.laeufer(s.Exe)
		if neu {
			p.kinder = f.w.neuerKinder
			if f.w.neuEndetNach > 0 {
				p.endetUm = f.w.jetzt + f.w.neuEndetNach
			}
		}
		return nil
	})
}

func must(b []byte, err error) []byte {
	if err != nil {
		return nil
	}
	return b
}

type fAutostart struct{ w *welt }

func (f fAutostart) Lesen() (AutostartStand, error) { return f.w.autostart, nil }
func (f fAutostart) Schnappschuss() (func() error, error) {
	var stand AutostartStand
	var neu, alt string
	err := f.w.tu("schnappschuss-autostart", func() error {
		stand, neu, alt = f.w.autostart, f.w.linkNeu, f.w.linkAlt
		return nil
	})
	return func() error {
		return f.w.tu("zurueck-autostart", func() error {
			f.w.autostart, f.w.linkNeu, f.w.linkAlt = stand, neu, alt
			return nil
		})
	}, err
}
func (f fAutostart) Eintragen(laeufer, bedienfeld string) (bool, error) {
	err := f.w.tu("autostart", func() error {
		f.w.unterSperre("autostart")
		f.w.autostart = AutostartStand{Laeufer: laeufer, UeberAufgabe: !f.w.runRueckall}
		f.w.linkNeu = bedienfeld
		return nil
	})
	return f.w.runRueckall, err
}
func (f fAutostart) AlteVerknuepfungEntfernen() error {
	return f.w.tu("alte-verknuepfung", func() error { f.w.linkAlt = ""; return nil })
}
func (f fAutostart) Entfernen() error {
	return f.w.tu("autostart-weg", func() error {
		f.w.unterSperre("autostart-weg")
		f.w.autostart, f.w.linkNeu = AutostartStand{}, ""
		return nil
	})
}

type fEintrag struct{ w *welt }

func (f fEintrag) Lesen() (Eintrag, bool, error) {
	if f.w.eintrag == nil {
		return Eintrag{}, false, nil
	}
	return *f.w.eintrag, true, nil
}
func (f fEintrag) Schnappschuss() (func() error, error) {
	var alt *Eintrag
	err := f.w.tu("schnappschuss-eintrag", func() error { alt = f.w.eintrag; return nil })
	return func() error {
		return f.w.tu("zurueck-eintrag", func() error { f.w.eintrag = alt; return nil })
	}, err
}
func (f fEintrag) Schreiben(e Eintrag) error {
	return f.w.tu("eintrag", func() error {
		f.w.unterSperre("eintrag")
		f.w.eintrag = &e
		return nil
	})
}
func (f fEintrag) Entfernen() error {
	return f.w.tu("eintrag-weg", func() error { f.w.eintrag = nil; return nil })
}

type fZustand struct{ w *welt }

func (f fZustand) Rechner() (Rechner, error) {
	if f.w.rechnerFehl {
		return 0, errProbe
	}
	return f.w.rechner, nil
}
func (f fZustand) Offen() Offen {
	for _, p := range f.w.prozesse {
		if !p.tot && filepath.Base(p.exe) == LaeuferExe {
			return f.w.offen
		}
	}
	if f.w.offenSpaeter != nil {
		return *f.w.offenSpaeter
	}
	return f.w.offen
}
func (f fZustand) Widerrufen() error {
	return f.w.tu("widerrufen", func() error {
		f.w.unterSperre("widerrufen")
		for _, p := range f.w.prozesse {
			if !p.tot && filepath.Base(p.exe) == LaeuferExe {
				f.w.t.Error("Widerruf bei laufendem Läufer (W5)")
			}
		}
		f.w.widerrufen++
		if f.w.widerrufFehl {
			return errProbe
		}
		f.w.zugang = false
		return loescheOhneVerweise(f.w.zustandsOrdner)
	})
}
func (f fZustand) ZugangGespeichert() (bool, error) { return f.w.zugang, nil }

type fHerkunft struct{ w *welt }

func (f fHerkunft) UnsereSignatur(p string) (bool, error) {
	if f.w.netz {
		f.w.t.Error("Signatur auf einem Netzpfad geprüft")
	}
	return f.w.signiert[p], nil
}
func (f fHerkunft) LokalesLaufwerk(string) (bool, error) { return !f.w.netz, nil }

type fDialoge struct{ w *welt }

func (f fDialoge) zeigen(d Dialog) {
	if f.w.still {
		f.w.t.Errorf("Dialog im stillen Modus: %s", d.Kopf)
	}
	f.w.dialoge = append(f.w.dialoge, d)
}
func (f fDialoge) Fragen(d Dialog) (Antwort, error) {
	f.zeigen(d)
	if len(f.w.antworten) == 0 {
		return Antwort{Knopf: -1}, nil
	}
	a := f.w.antworten[0]
	f.w.antworten = f.w.antworten[1:]
	return a, nil
}

type anzeige struct{ w *welt }

func (a anzeige) Abgebrochen() bool {
	return a.w.warteAbbruch > 0 && a.w.jetzt >= a.w.warteAbbruch
}
func (a anzeige) Schliessen() {}
func (f fDialoge) Warten(d Dialog) Warteanzeige {
	f.zeigen(d)
	return anzeige{f.w}
}
func (f fDialoge) Fortschritt(d Dialog) func() {
	if f.w.still {
		f.w.t.Errorf("Fortschritt im stillen Modus: %s", d.Kopf)
	}
	return func() {}
}

type fEinzeln struct{ w *welt }

func (f fEinzeln) Belegen() (func(), bool) {
	if f.w.zweites {
		return nil, false
	}
	f.w.belegt = true
	return func() { f.w.belegt = false }, true
}

type fUhr struct{ w *welt }

var epoche = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

func (f fUhr) Jetzt() time.Time { return epoche.Add(f.w.jetzt) }
func (f fUhr) Schlafen(d time.Duration) {
	f.w.jetzt += d
	if f.w.jetzt > 2*time.Hour {
		f.w.t.Fatal("Schleife ohne Ende")
	}
}

// system ist der Arbeitsordner jedes Starts (unter Windows %SystemRoot%\System32), nie der Programmordner.
func (w *welt) system() string { return filepath.Join(w.root, "Windows", "System32") }

func (w *welt) setup() *Setup {
	return &Setup{
		Pfade:         Pfade{Ziel: w.ziel, Fenster: w.fenster},
		Arbeitsordner: w.system(),
		Frist:         time.Minute,

		Dateien: fDateien{w: w}, Baum: fBaum{w}, Prozesse: fProzesse{w}, Laeufer: fLaeufer{w},
		Autostart: fAutostart{w}, Eintrag: fEintrag{w}, Zustand: fZustand{w}, Herkunft: fHerkunft{w},
		Dialoge: fDialoge{w}, Uhr: fUhr{w}, Einzeln: fEinzeln{w},
	}
}

func (w *welt) lauf(m Modus, antworten ...int) Ergebnis {
	w.still = m == Still || m == EntfernenStill || m == EntfernenStillKopplung
	for _, a := range antworten {
		w.antworten = append(w.antworten, Antwort{Knopf: a, Haekchen: true})
	}
	return w.setup().Run(Eingabe{Modus: m, Version: w.version, Nutzlast: w.nutzlast, Erhoeht: w.erhoeht, WebView2: !w.keinWebView})
}

// stand ist alles, was „wie vorher“ bedeutet.
type stand struct {
	Ziel, Fremd map[string]string
	Autostart   AutostartStand
	LinkNeu     string
	LinkAlt     string
	Eintrag     *Eintrag
	Laufend     []string
	Neu, Alt    bool
}

func inhalt(t *testing.T, ordner string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(ordner, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(ordner, p)
		m[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func gibtEs(p string) bool { _, err := os.Lstat(p); return err == nil }

func (w *welt) stand() stand {
	var l []string
	for _, p := range w.prozesse {
		if !p.tot {
			l = append(l, p.exe)
		}
	}
	sort.Strings(l)
	return stand{Ziel: inhalt(w.t, w.ziel), Fremd: inhalt(w.t, w.fremd), Autostart: w.autostart, LinkNeu: w.linkNeu, LinkAlt: w.linkAlt,
		Eintrag: w.eintrag, Laufend: l, Neu: gibtEs(w.ziel + ".neu"), Alt: gibtEs(w.ziel + ".alt")}
}

func (w *welt) unveraendert(vorher stand) {
	w.t.Helper()
	if ist := w.stand(); !reflect.DeepEqual(ist, vorher) {
		w.t.Errorf("Stand verändert:\n ist  %+v %+v\n soll %+v %+v\n Schritte %v", ist, ist.Eintrag, vorher, vorher.Eintrag, w.schritte)
	}
	if w.gesperrt {
		w.t.Error("Sperre nicht frei")
	}
}

// installiert belegt genau eine vollständige Installation der neuen Version.
func (w *welt) installiert() {
	w.t.Helper()
	exe, panel := filepath.Join(w.ziel, LaeuferExe), filepath.Join(w.ziel, BedienfeldExe)
	soll := map[string]string{LaeuferExe: "laeufer 1.2.0", BedienfeldExe: "bedienfeld 1.2.0", SetupExe: "setup 1.2.0"}
	if ist := inhalt(w.t, w.ziel); !reflect.DeepEqual(ist, soll) {
		w.t.Errorf("Ordnerinhalt %v", ist)
	}
	if gibtEs(w.ziel+".neu") || gibtEs(w.ziel+".alt") {
		w.t.Error(".neu oder .alt liegen geblieben", w.schritte)
	}
	if w.autostart.Laeufer != exe || w.linkNeu != panel || w.linkAlt != "" {
		w.t.Errorf("Autostart/Startmenü %+v %q %q", w.autostart, w.linkNeu, w.linkAlt)
	}
	want := Eintrag{Version: "1.2.0", Ordner: w.ziel, Entfernen: []string{filepath.Join(w.ziel, SetupExe), ArgumentEntfernen}}
	if w.eintrag == nil || !reflect.DeepEqual(*w.eintrag, want) {
		w.t.Errorf("Eintrag %+v", w.eintrag)
	}
	n := 0
	for _, p := range w.prozesse {
		if !p.tot && filepath.Base(p.exe) == LaeuferExe {
			n++
			if p.exe != exe {
				w.t.Error("Läufer aus falschem Ordner", p.exe)
			}
		}
	}
	if n != 1 {
		w.t.Errorf("%d Läufer laufen, Schritte %v", n, w.schritte)
	}
	if w.gesperrt {
		w.t.Error("Sperre nicht frei")
	}
}

func (w *welt) koepfe() []string {
	var k []string
	for _, d := range w.dialoge {
		k = append(k, d.Kopf)
	}
	return k
}

func (w *welt) sollKoepfe(k ...string) {
	w.t.Helper()
	if !slices.Equal(w.koepfe(), k) {
		w.t.Errorf("Dialoge %q, soll %q", w.koepfe(), k)
	}
}

func (w *welt) letzter() Dialog {
	if len(w.dialoge) == 0 {
		return Dialog{}
	}
	return w.dialoge[len(w.dialoge)-1]
}

func soll(t *testing.T, e Ergebnis, code int, f Fehler) {
	t.Helper()
	if e.Code != code || e.Fehler != f {
		t.Errorf("Ergebnis %d %q, soll %d %q", e.Code, e.Fehler, code, f)
	}
}
