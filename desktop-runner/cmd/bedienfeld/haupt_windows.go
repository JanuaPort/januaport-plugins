//go:build windows

package main

import (
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fensterio"
)

// Das Hauptfenster der Anmeldung mit dem Firmenkonto (#2136). Die Steuerung liegt in fensterio und
// internal/hauptfenster; hier stehen nur die Fenster des UI-Threads: nach vorn holen (F1), Apps der Sitzung,
// der native Dialog und das Menü am persönlichen Rechner.

// hauptFenster ist, was der UI-Thread vom Hauptfenster braucht; *fensterio.Haupt erfüllt es, Tests setzen ein Double.
type hauptFenster interface {
	Nachricht([]byte)
	Bereit() bool
	Persoenlich() bool
	Zeigen(bool)
	Antwort(id string, starten bool)
	ZeitplanPruefen() bool
	Pumpen()
	Ende()
}

func (a *application) persoenlich() bool { return a.haupt != nil && a.haupt.Persoenlich() }

// nachVorn öffnet das Hauptfenster oder holt es nach vorn. Nur nach einem Klick auf das Symbol oder die Menüzeile
// „Zeitplan prüfen …“ oder dem Start über das Startmenü (Ilka F1); der Wächter kennt genau diese Aufrufer.
func (a *application) nachVorn() {
	if a.haupt == nil || a.embedding {
		return
	}
	a.embedding = true
	a.haupt.Zeigen(true)
	a.embedding = false
	a.wake()
}

// zeigenFrist begrenzt, wie lange ein verlangtes „zeigen“ auf den Läufer wartet. Danach tippt der Mensch womöglich
// längst woanders; dann öffnet erst ein neuer Klick das Fenster (Ilka F1).
const zeigenFrist = 10 * time.Second

// zeigenNachholen erfüllt ein verlangtes „zeigen“, sobald der Läufer seinen Zustand genannt hat.
func (a *application) zeigenNachholen(jetzt time.Time) {
	if !a.zeigenOffen {
		return
	}
	if jetzt.Sub(a.zeigenSeit) >= zeigenFrist {
		a.zeigenOffen = false
		return
	}
	if a.embedding || a.haupt == nil || !a.haupt.Bereit() {
		return
	}
	a.zeigenOffen = false
	a.nachVorn()
}

// menueApps setzt die Apps im Menü und ihre Tastenkürzel. Am persönlichen Rechner öffnen Apps nur aus dem
// Hauptfenster, mit der Sitzung aus der Anmeldung.
func (a *application) menueApps() {
	l := a.apps
	if a.persoenlich() {
		l = fensterio.AppList{ManifestSeq: l.ManifestSeq}
	}
	a.model.SetApps(l.Names)
	a.applyHotkeys(l)
	a.render()
}

// moduswechsel setzt das Menü nur neu, wenn sich der Modus geändert hat: Der Läufer meldet ihn jede Sekunde, und
// jedes Neusetzen meldet alle Tastenkürzel neu an.
func (a *application) moduswechsel() {
	if p := a.persoenlich(); p != a.ohneMenue {
		a.ohneMenue = p
		a.menueApps()
	}
}

// openMit öffnet eine App mit der Sitzung aus der Anmeldung.
func (a *application) openMit(name string, oeffne func() (*fensterio.Opened, error)) {
	if s := a.surfaces[name]; s != nil {
		s.Focus()
		return
	}
	if a.opening[name] {
		return
	}
	a.opening[name] = true
	nr := a.sitzungNr
	go func() {
		o, err := oeffne()
		select {
		case a.opened <- openResult{name: name, o: o, err: err, mit: true, sitzung: nr}:
			a.wake()
		case <-a.ctx.Done():
			if o != nil {
				o.Close()
			}
		}
	}()
}

// appsSchliessen schließt nach Abmelden oder Sitzungsende alle App-Fenster samt ihren Linkfragen; was noch öffnet,
// bekommt kein Fenster mehr.
func (a *application) appsSchliessen() {
	a.sitzungNr++
	a.closeSurfaces()
	a.closeAux()
	a.opening = map[string]bool{}
}

// hauptDialog zeigt, warum das Fenster nicht erscheint. Er aktiviert nichts, wie alle Dialoge.
func (a *application) hauptDialog(titel, text string, erneut func()) {
	if a.aux != 0 {
		return
	}
	a.auxLink, a.auxErneut = nil, erneut
	a.openAux(titel, text, []string{"Erneut versuchen", "Schließen"})
}
