package setup

import "path/filepath"

// lauf ist der Stand eines Laufs.
type lauf struct {
	s        *Setup
	e        Eingabe
	sichtbar bool

	// Vorher: wie es vor dem ersten Eingriff war.
	autostart   AutostartStand
	eintrag     Eintrag
	hatEintrag  bool
	liefLaeufer bool
	liefPanel   bool

	runRueckfall bool
	neuGestartet bool
}

// rueckweg sammelt, was bei einem Fehler in umgekehrter Reihenfolge zurückgenommen wird.
type rueckweg []func() error

func (r *rueckweg) merke(f func() error) { *r = append(*r, f) }

func (r rueckweg) zurueck() (ganz bool) {
	ganz = true
	for i := len(r) - 1; i >= 0; i-- {
		if r[i]() != nil {
			ganz = false
		}
	}
	return ganz
}

type art int

const (
	artNeu art = iota
	artAelter
	artGleich
	artNeuer
	artUnbekannt
)

func (l *lauf) ziel() string { return l.s.Pfade.Ziel }
func (l *lauf) neu() string  { return l.s.Pfade.Ziel + endungNeu }
func (l *lauf) alt() string  { return l.s.Pfade.Ziel + endungAlt }

func (l *lauf) vorhanden() bool { return l.hatEintrag || l.autostart.Laeufer != "" }

// installierteVersion ist leer, wenn sie nicht bekannt ist.
func (l *lauf) installierteVersion() string {
	if _, ok := zahlen(l.eintrag.Version); l.hatEintrag && ok {
		return l.eintrag.Version
	}
	return ""
}

func (l *lauf) lesen() error {
	var err error
	if l.autostart, err = l.s.Autostart.Lesen(); err != nil {
		return err
	}
	if l.eintrag, l.hatEintrag, err = l.s.Eintrag.Lesen(); err != nil {
		return err
	}
	if l.autostart.Laeufer != "" {
		l.autostart.Laeufer = l.s.aufgeloest(l.autostart.Laeufer)
		exe := l.autostart.Laeufer
		l.liefLaeufer = l.s.laeuft(exe)
		l.liefPanel = l.s.laeuft(panelNeben(exe))
	}
	return nil
}

func (l *lauf) stand() art {
	if !l.vorhanden() {
		return artNeu
	}
	r, ok := vergleiche(l.installierteVersion(), l.e.Version)
	switch {
	case !ok:
		return artUnbekannt
	case r > 0:
		return artNeuer
	case r == 0:
		return artGleich
	}
	return artAelter
}

// ordnerPruefen: Jeder Pfad ist ein echter Ordner oder fehlt. Sonst wird nichts gelöscht.
func (s *Setup) ordnerPruefen(pfade ...string) bool {
	for _, p := range pfade {
		if a, err := s.Dateien.Art(p); err != nil || (a != Ordner && a != Fehlt) {
			return false
		}
	}
	return true
}

// aufsetzen räumt nach einem abgebrochenen Lauf auf: .neu ist immer ein Rest; fehlt der Programmordner, ist .alt er.
func (l *lauf) aufsetzen() error {
	if a, err := l.s.Dateien.Art(l.neu()); err != nil {
		return err
	} else if a != Fehlt {
		if err := l.s.Baum.Loeschen(l.neu()); err != nil {
			return err
		}
	}
	z, err := l.s.Dateien.Art(l.ziel())
	if err != nil {
		return err
	}
	a, err := l.s.Dateien.Art(l.alt())
	if err != nil {
		return err
	}
	if z == Fehlt && a == Ordner {
		return l.s.umbenennen(l.alt(), l.ziel())
	}
	return nil
}

func (l *lauf) installieren() Ergebnis {
	if err := l.lesen(); err != nil {
		return l.scheitern(FehlerStand)
	}
	if _, ok := zahlen(l.e.Version); !ok || !l.e.Nutzlast.vollstaendig() {
		return l.scheitern(FehlerEingabe)
	}
	if !l.s.ordnerPruefen(l.ziel(), l.neu(), l.alt()) {
		return l.scheitern(FehlerOrdner)
	}
	if l.aufsetzen() != nil {
		return l.scheitern(FehlerAufsetzen)
	}
	a := l.stand()
	if e, weiter := l.zustimmung(a); !weiter {
		return e
	}

	h, f := l.s.anhalten(l.autostart.Laeufer, &warten{d: l.s.Dialoge, dialog: dialogUpdateWartet(), still: !l.sichtbar})
	switch h {
	case abgebrochen:
		l.weiterlaufen()
		return Ergebnis{Code: CodeSkriptLaeuft}
	case gescheitert:
		return l.scheitern(f)
	}

	// Ab hier bis zum Start hält das Setup die Instanzsperre: Niemand startet mitten im Tausch.
	frei, err := l.s.Laeufer.Sperren()
	if err != nil {
		return l.scheitern(FehlerSperre)
	}
	var z rueckweg
	f = l.einsetzen(&z)
	frei()
	if f == "" {
		f = l.starten()
	}
	if f != "" {
		return l.zuruecknehmen(f, z)
	}
	l.aufraeumen()
	return l.abschluss(a)
}

// zustimmung zeigt den Dialog zum Stand; weiter ist falsch, wenn der Lauf hier endet.
func (l *lauf) zustimmung(a art) (Ergebnis, bool) {
	if a == artNeuer {
		if l.sichtbar {
			_, _ = l.s.Dialoge.Fragen(dialogNeuere(l.installierteVersion(), l.e.Version))
		}
		return Ergebnis{Code: CodeNeuereVersion}, false
	}
	if !l.sichtbar {
		return Ergebnis{}, true
	}
	r, err := l.s.Zustand.Rechner()
	persoenlich := err == nil && r == Persoenlich
	var d Dialog
	switch a {
	case artNeu:
		d = dialogNeu()
	case artGleich:
		d = dialogGleich(l.e.Version, persoenlich)
	default:
		d = dialogUpdate(l.e.Version, l.installierteVersion(), persoenlich)
	}
	antwort, err := l.s.Dialoge.Fragen(d)
	if err != nil {
		return Ergebnis{CodeZurueck, FehlerDialog}, false
	}
	return Ergebnis{Code: CodeFertig}, antwort.Knopf == 0
}

// einsetzen legt den neuen Stand: Dateien, Autostart und Startmenü, Eintrag.
func (l *lauf) einsetzen(z *rueckweg) Fehler {
	autostartZurueck, err := l.s.Autostart.Schnappschuss()
	if err != nil {
		return FehlerAutostart
	}
	eintragZurueck, err := l.s.Eintrag.Schnappschuss()
	if err != nil {
		return FehlerEintrag
	}
	if l.sichtbar {
		defer l.s.Dialoge.Fortschritt(dialogFortschritt())()
	}
	if f := l.tauschen(z); f != "" {
		return f
	}
	z.merke(autostartZurueck)
	l.runRueckfall, err = l.s.Autostart.Eintragen(filepath.Join(l.ziel(), LaeuferExe), filepath.Join(l.ziel(), BedienfeldExe))
	if err != nil || l.s.Autostart.AlteVerknuepfungEntfernen() != nil {
		return FehlerAutostart
	}
	z.merke(eintragZurueck)
	if l.s.Eintrag.Schreiben(Eintrag{Version: l.e.Version, Ordner: l.ziel(),
		Entfernen: []string{filepath.Join(l.ziel(), SetupExe), ArgumentEntfernen}}) != nil {
		return FehlerEintrag
	}
	return ""
}

// traegt: Der Ordner enthält beide Programme dieser Nutzlast und die Kopie dieses Setups.
func (l *lauf) traegt(ordner string) bool {
	if !l.s.ordnerPruefen(ordner) {
		return false
	}
	for _, d := range l.e.Nutzlast.dateien() {
		h, err := l.s.Dateien.Hash(filepath.Join(ordner, d.name))
		if err != nil || h != d.SHA256 {
			return false
		}
	}
	return true
}

// vollstaendig: Beide Programme liegen als Dateien im Ordner.
func (l *lauf) vollstaendig(ordner string) bool {
	for _, n := range []string{LaeuferExe, BedienfeldExe} {
		if a, err := l.s.Dateien.Art(filepath.Join(ordner, n)); err != nil || a != Datei {
			return false
		}
	}
	return true
}

// umbenennen wiederholt einige Sekunden: Virenscanner halten frisch geschriebene Programme kurz offen.
func (s *Setup) umbenennen(von, nach string) error {
	var err error
	s.bis(tauschFrist, func() bool {
		err = s.Dateien.Umbenennen(von, nach)
		return err == nil
	})
	return err
}

// verschieben benennt um und merkt sich den Rückweg.
func (l *lauf) verschieben(z *rueckweg, von, nach string) error {
	if err := l.s.umbenennen(von, nach); err != nil {
		return err
	}
	z.merke(func() error { return l.s.umbenennen(nach, von) })
	return nil
}

// tauschen bringt die neuen Dateien in den Programmordner; der alte bleibt bis zum Erfolg als .alt.
func (l *lauf) tauschen(z *rueckweg) Fehler {
	altArt, err := l.s.Dateien.Art(l.alt())
	if err != nil {
		return FehlerTausch
	}
	neuWeg := func() error { return l.s.Baum.Loeschen(l.neu()) }

	// Unterbrochenes Update: Der Programmordner trägt schon die neuen Dateien. .alt ist nur dann der Rückweg, wenn
	// er vollständig ist und der Eintrag noch nicht die neue Version nennt; sonst würde er zurückstufen.
	if altArt == Ordner && l.traegt(l.ziel()) {
		if r, ok := vergleiche(l.installierteVersion(), l.e.Version); l.vollstaendig(l.alt()) && !(ok && r == 0) {
			z.merke(neuWeg)
			z.merke(func() error { return l.s.umbenennen(l.alt(), l.ziel()) })
			z.merke(func() error { return l.s.umbenennen(l.ziel(), l.neu()) })
		}
		return ""
	}

	z.merke(neuWeg)
	if l.s.Dateien.OrdnerAnlegen(l.neu()) != nil {
		return FehlerSchreiben
	}
	for _, d := range l.e.Nutzlast.dateien() {
		if l.s.Dateien.Schreiben(filepath.Join(l.neu(), d.name), d.Inhalt) != nil {
			return FehlerSchreiben
		}
	}
	for _, d := range l.e.Nutzlast.dateien() {
		if h, err := l.s.Dateien.Hash(filepath.Join(l.neu(), d.name)); err != nil || h != d.SHA256 {
			return FehlerPruefsumme
		}
	}
	// Noch einmal: Während des Wartens kann sich der Ordner geändert haben.
	if !l.s.ordnerPruefen(l.ziel(), l.alt()) {
		return FehlerOrdner
	}
	zielArt, err := l.s.Dateien.Art(l.ziel())
	if err != nil {
		return FehlerTausch
	}
	if zielArt == Ordner {
		// Ein .alt ist hier ein Rest und fällt erst jetzt, nach Zustimmung und Beenden.
		if altArt != Fehlt && l.s.Baum.Loeschen(l.alt()) != nil {
			return FehlerTausch
		}
		if l.verschieben(z, l.ziel(), l.alt()) != nil {
			return FehlerTausch
		}
	}
	if l.verschieben(z, l.neu(), l.ziel()) != nil {
		return FehlerTausch
	}
	return ""
}

func (s *Setup) startVon(exe string, ueberAufgabe bool, argumente ...string) Start {
	return Start{Exe: exe, Argumente: argumente, Ordner: s.Arbeitsordner, UeberAufgabe: ueberAufgabe}
}

// starten: zuerst der Läufer über seine Aufgabe, dann das Bedienfeld, ohne „zeigen“.
func (l *lauf) starten() Fehler {
	exe := filepath.Join(l.ziel(), LaeuferExe)
	l.neuGestartet = true
	if l.s.Laeufer.Starten(l.s.startVon(exe, !l.runRueckfall, argumentRun)) != nil {
		return FehlerStart
	}
	if !l.s.bis(startFrist, func() bool { return l.s.laeuft(exe) }) {
		return FehlerStart
	}
	if l.s.Laeufer.Starten(l.s.startVon(filepath.Join(l.ziel(), BedienfeldExe), false)) != nil {
		return FehlerStart
	}
	return ""
}

// neuBeenden beendet vor dem Rückweg, was schon aus dem neuen Ordner läuft. Ein Skript wird dabei nie abgebrochen.
func (l *lauf) neuBeenden() bool {
	exe := filepath.Join(l.ziel(), LaeuferExe)
	skript := false
	// Ein eben gestarteter Läufer hört vielleicht noch nicht: wieder bitten, bis er weg ist.
	weg := l.s.bis(endeFrist, func() bool {
		befund, _ := l.s.Laeufer.Beenden()
		skript = befund.SkriptLaeuft
		return skript || l.s.weg(exe)
	})
	if !weg || skript {
		return false
	}
	// Bleibt es offen, scheitert das Umbenennen und der Rückweg meldet sich als unvollständig.
	_ = l.s.Laeufer.BedienfeldBeenden(filepath.Join(l.ziel(), BedienfeldExe))
	return true
}

// zuruecknehmen geht in derselben Reihenfolge zurück wie hin: beenden, sperren, Dateien, freigeben, starten.
func (l *lauf) zuruecknehmen(f Fehler, z rueckweg) Ergebnis {
	if l.neuGestartet && !l.neuBeenden() {
		// Der neue Stand bleibt stehen.
		d := l.s.dialogNichtGanz(filepath.Join(l.ziel(), LaeuferExe), f)
		if !l.vorhanden() {
			d = dialogFehlerNeu(string(f))
		}
		l.melden(d)
		return Ergebnis{CodeSteht, f}
	}
	// Ohne Sperre wird trotzdem zurückgenommen: Umbenennen scheitert von selbst, solange etwas aus dem Ordner läuft.
	frei, err := l.s.Laeufer.Sperren()
	ganz := z.zurueck()
	if err == nil {
		frei()
	}
	return l.ende(f, ganz)
}

// scheitern: Fehler, bevor etwas am Stand geändert wurde.
func (l *lauf) scheitern(f Fehler) Ergebnis { return l.ende(f, true) }

// weiterlaufen startet wieder, was vorher lief, und meldet, ob der alte Läufer läuft.
func (l *lauf) weiterlaufen() bool {
	exe := l.autostart.Laeufer
	if l.liefLaeufer && l.s.weg(exe) {
		// Ob der Start wirkt, zeigt die Prüfung danach.
		_ = l.s.Laeufer.Starten(l.s.startVon(exe, l.autostart.UeberAufgabe, argumentRun))
	}
	laeuft := l.liefLaeufer && l.s.bis(startFrist, func() bool { return l.s.laeuft(exe) })
	if l.liefPanel && l.s.weg(panelNeben(exe)) {
		_ = l.s.Laeufer.Starten(l.s.startVon(panelNeben(exe), false))
	}
	return laeuft
}

func (l *lauf) melden(d Dialog) {
	if l.sichtbar {
		// Eine Meldung, die nicht erscheint, ändert am Ergebnis nichts.
		_, _ = l.s.Dialoge.Fragen(d)
	}
}

// dialogNichtGanz: Nicht alles ist zurück. Dass JanuaPort läuft, steht nur da, wenn es belegt ist.
func (s *Setup) dialogNichtGanz(exe string, f Fehler) Dialog {
	if s.laeuft(exe) {
		return dialogFehlerOffen(string(f))
	}
	return dialogFehlerUnklar(string(f))
}

func (l *lauf) ende(f Fehler, ganz bool) Ergebnis {
	laeuft := l.weiterlaufen()
	code := CodeZurueck
	if !ganz || l.liefLaeufer && !laeuft {
		code = CodeSteht
	}
	switch {
	case !l.vorhanden():
		l.melden(dialogFehlerNeu(string(f)))
	case laeuft && ganz:
		l.melden(dialogFehlerLaeuft(l.installierteVersion(), string(f)))
	case l.s.weg(l.autostart.Laeufer):
		l.melden(dialogFehlerSteht(string(f)))
	default:
		l.melden(l.s.dialogNichtGanz(l.autostart.Laeufer, f))
	}
	return Ergebnis{code, f}
}

// aufraeumen nach dem Erfolg. Was liegen bleibt, ändert am Erfolg nichts; .alt räumt der nächste Lauf.
func (l *lauf) aufraeumen() {
	if a, err := l.s.Dateien.Art(l.alt()); err == nil && a == Ordner {
		_ = l.s.Baum.Loeschen(l.alt())
	}
	exe := l.autostart.Laeufer
	if exe == "" {
		return
	}
	ordner := filepath.Dir(exe)
	for _, unser := range []string{l.ziel(), l.neu(), l.alt()} {
		if gleicherPfad(ordner, unser) {
			return
		}
	}
	// Erst das Laufwerk, dann die Signatur: Ein Netzpfad wird gar nicht erst gelesen.
	if lokal, err := l.s.Herkunft.LokalesLaufwerk(ordner); err != nil || !lokal {
		return
	}
	for _, n := range []string{LaeuferExe, BedienfeldExe} {
		p := filepath.Join(ordner, n)
		if a, err := l.s.Dateien.Art(p); err != nil || a != Datei {
			continue
		}
		if unsere, err := l.s.Herkunft.UnsereSignatur(p); err == nil && unsere {
			_ = l.s.Dateien.Loeschen(p)
		}
	}
}

// abschluss zeigt das Ende. „zeigen“ gibt es nur nach der ersten Installation und nur auf Knopfdruck.
func (l *lauf) abschluss(a art) Ergebnis {
	ok := Ergebnis{Code: CodeFertig}
	if !l.sichtbar {
		return ok
	}
	switch {
	case !l.e.WebView2:
		wort := "installiert"
		if a == artAelter || a == artUnbekannt {
			wort = "aktualisiert"
		}
		l.melden(dialogOhneFenster(wort))
	case a == artNeu:
		antwort, err := l.s.Dialoge.Fragen(dialogNeuFertig())
		if err == nil && antwort.Knopf == 0 {
			// Die Installation steht; öffnet das Fenster nicht, bleibt das Symbol im Infobereich.
			_ = l.s.Laeufer.Starten(l.s.startVon(filepath.Join(l.ziel(), BedienfeldExe), false, argumentZeigen))
		}
	default:
		l.melden(dialogUpdateFertig(l.e.Version))
	}
	return ok
}
