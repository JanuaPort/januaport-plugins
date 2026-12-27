package setup

import (
	"path/filepath"
	"strings"
	"time"
)

const (
	takt        = time.Second            // Abstand zwischen zwei „beenden“, solange ein Skript läuft
	blick       = 500 * time.Millisecond // Abstand der Blicke auf einen Prozess
	ruhezeit    = 10 * time.Second       // so lange am Stück ohne Kindprozess, bevor ein alter Läufer beendet wird
	endeFrist   = 5 * time.Second        // Nachlauf eines Läufers, der „beenden“ bestätigt hat
	tauschFrist = 10 * time.Second       // so lange wird ein Umbenennen wiederholt
	startFrist  = 10 * time.Second       // so lange darf ein Start dauern
	standFrist  = 3 * time.Second        // so lange am Stück muss ein gestarteter Läufer laufen
)

type halt int

const (
	angehalten halt = iota
	abgebrochen
	gescheitert
)

// warten ist der Dialog „wartet“; im stillen Lauf erscheint er nie.
type warten struct {
	d       Dialoge
	dialog  Dialog
	still   bool
	anzeige Warteanzeige
}

func (w *warten) zeigen() {
	if !w.still && w.anzeige == nil {
		w.anzeige = w.d.Warten(w.dialog)
	}
}

func (w *warten) abgebrochen() bool { return w.anzeige != nil && w.anzeige.Abgebrochen() }

func (w *warten) schliessen() {
	if w.anzeige != nil {
		w.anzeige.Schliessen()
	}
}

// gleicherPfad vergleicht wie Windows ohne Groß- und Kleinschreibung.
func gleicherPfad(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

// aufgeloest liefert den Namen, unter dem Windows einen Prozess von dort meldet. Denselben Ordner gibt es sonst unter
// mehreren Namen (Kurzname, Verweis darüber). Was fehlt oder im Netz liegt, bleibt, wie es ist.
func (s *Setup) aufgeloest(pfad string) string {
	if lokal, err := s.Herkunft.LokalesLaufwerk(pfad); err != nil || !lokal {
		return pfad
	}
	if p, err := s.Dateien.Aufloesen(pfad); err == nil {
		return p
	}
	return pfad
}

// mitAufgeloestemZiel löst auf, was über dem Programmordner liegt, auch wenn der Ordner noch fehlt. Er selbst bleibt
// unaufgelöst: Ist er ein Verweis, bricht der Lauf ab.
func (s *Setup) mitAufgeloestemZiel() *Setup {
	k := *s
	rest := filepath.Base(k.Pfade.Ziel)
	for d := filepath.Dir(k.Pfade.Ziel); ; d = filepath.Dir(d) {
		if a, err := s.Dateien.Art(d); (err == nil && a != Fehlt) || d == filepath.Dir(d) {
			k.Pfade.Ziel = filepath.Join(s.aufgeloest(d), rest)
			return &k
		}
		rest = filepath.Join(filepath.Base(d), rest)
	}
}

func panelNeben(laeufer string) string { return filepath.Join(filepath.Dir(laeufer), BedienfeldExe) }

// offen öffnet die laufenden Prozesse aus genau diesem Pfad; der Aufrufer schließt sie.
func (s *Setup) offen(exe string) ([]Prozess, error) {
	alle, err := s.Prozesse.Offen(filepath.Base(exe))
	if err != nil {
		return nil, err
	}
	var out []Prozess
	for _, p := range alle {
		b, e := p.Pruefen()
		switch {
		case e != nil:
			err = e
		case !b.Beendet && gleicherPfad(b.Pfad, exe):
			out = append(out, p)
			continue
		}
		p.Schliessen()
	}
	if err != nil {
		schliessen(out)
		return nil, err
	}
	return out, nil
}

func schliessen(p []Prozess) {
	for _, x := range p {
		x.Schliessen()
	}
}

// weg: Nachweislich läuft kein Prozess aus diesem Pfad. Was sich nicht prüfen lässt, gilt nicht als beendet.
func (s *Setup) weg(exe string) bool {
	if exe == "" {
		return true
	}
	p, err := s.offen(exe)
	schliessen(p)
	return err == nil && len(p) == 0
}

// laeuft: Nachweislich läuft mindestens ein Prozess aus diesem Pfad.
func (s *Setup) laeuft(exe string) bool {
	if exe == "" {
		return false
	}
	p, err := s.offen(exe)
	schliessen(p)
	return err == nil && len(p) > 0
}

// bis wartet, bis fertig gilt, höchstens frist.
func (s *Setup) bis(frist time.Duration, fertig func() bool) bool {
	ende := s.Uhr.Jetzt().Add(frist)
	for !fertig() {
		if !s.Uhr.Jetzt().Before(ende) {
			return false
		}
		s.Uhr.Schlafen(blick)
	}
	return true
}

// gestartet: Der Läufer erscheint und läuft dann eine Weile am Stück. Ein einzelner Blick kann genau in die kurze
// Laufzeit eines kaputten Läufers fallen.
func (s *Setup) gestartet(exe string) bool {
	if !s.bis(startFrist, func() bool { return s.laeuft(exe) }) {
		return false
	}
	beendet := s.bis(standFrist, func() bool { return !s.laeuft(exe) })
	return !beendet
}

// anhalten beendet Läufer und Bedienfeld der vorhandenen Installation (alt ist ihr Läufer, leer ohne). Die Antwort von
// „beenden“ ist nur ein Hinweis: Ob noch ein Prozess aus dem Autostart-Pfad läuft, wird immer geprüft.
func (s *Setup) anhalten(alt string, w *warten) (halt, Fehler) {
	defer w.schliessen()
	befund, h := s.bitten(w)
	if h != angehalten {
		return h, ""
	}
	if alt != "" {
		if h, f := s.pruefenUndBeenden(alt, befund, w); h != angehalten {
			return h, f
		}
	}
	panels := []string{filepath.Join(s.Pfade.Ziel, BedienfeldExe)}
	if alt != "" && !gleicherPfad(panelNeben(alt), panels[0]) {
		panels = append(panels, panelNeben(alt))
	}
	for _, p := range panels {
		if s.Laeufer.BedienfeldBeenden(p) != nil {
			return gescheitert, FehlerBeenden
		}
	}
	return angehalten, ""
}

// bitten ruft „beenden“, solange ein Skript läuft, immer wieder.
func (s *Setup) bitten(w *warten) (BeendenBefund, halt) {
	var seit time.Time
	for {
		befund, _ := s.Laeufer.Beenden()
		if !befund.SkriptLaeuft {
			return befund, angehalten
		}
		if seit.IsZero() {
			seit = s.Uhr.Jetzt()
			w.zeigen()
		}
		if w.still && s.Uhr.Jetzt().Sub(seit) >= s.Frist {
			return befund, abgebrochen
		}
		s.Uhr.Schlafen(takt)
		if w.abgebrochen() {
			return befund, abgebrochen
		}
	}
}

func (s *Setup) pruefenUndBeenden(alt string, befund BeendenBefund, w *warten) (halt, Fehler) {
	p, err := s.offen(alt)
	if err != nil {
		return gescheitert, FehlerBeenden
	}
	defer schliessen(p)
	switch {
	case len(p) == 0:
		return angehalten, ""
	case !befund.EreignisFehlt:
		// Ein Läufer, der auf „beenden“ hört, wird nie hart beendet.
		if !s.bis(endeFrist, func() bool { return s.weg(alt) }) {
			return gescheitert, FehlerBeenden
		}
		return angehalten, ""
	}
	if h, f := s.altweg(p, alt, w); h != angehalten {
		return h, f
	}
	if !s.weg(alt) {
		return gescheitert, FehlerBeenden
	}
	return angehalten, ""
}

// altweg beendet Läufer ohne „beenden“-Ereignis: nur eigene (Konto, Sitzung, Pfad) und erst nach ruhezeit ohne
// Kindprozess. Zwischen der letzten Prüfung und dem Beenden bleibt eine kurze Lücke.
func (s *Setup) altweg(p []Prozess, alt string, w *warten) (halt, Fehler) {
	beginn := s.Uhr.Jetzt()
	ruhe := beginn
	pruefen := func() (kinder, eigene bool) {
		for _, x := range p {
			b, err := x.Pruefen()
			switch {
			case err != nil:
				return false, false
			case b.Beendet:
				continue
			case !b.SelbesKonto || !b.SelbeSitzung || !gleicherPfad(b.Pfad, alt):
				return false, false
			}
			kinder = kinder || b.Kinder
		}
		return kinder, true
	}
	for {
		kinder, eigene := pruefen()
		if eigene && !kinder && s.Uhr.Jetzt().Sub(ruhe) >= ruhezeit {
			// Letzte Prüfung direkt vor dem Beenden.
			if kinder, eigene = pruefen(); eigene && !kinder {
				break
			}
		}
		if !eigene {
			return gescheitert, FehlerFremd
		}
		if kinder {
			ruhe = s.Uhr.Jetzt()
			w.zeigen()
		}
		if w.still && s.Uhr.Jetzt().Sub(beginn) >= s.Frist+ruhezeit {
			return abgebrochen, ""
		}
		s.Uhr.Schlafen(blick)
		if w.abgebrochen() {
			return abgebrochen, ""
		}
	}
	// Unmittelbar nach der letzten Prüfung, ohne weiteren Zwischenschritt.
	for _, x := range p {
		if x.Beenden() != nil {
			return gescheitert, FehlerBeenden
		}
	}
	return angehalten, ""
}
