//go:build windows

package main

import (
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/dpi"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fensterio"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/panelio"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// K6b-2: Anbindung der App-Fenster. Dieser Thread ruft nie Gateway, Brücke, Zugangsdaten-Lesen oder das
// Pipe-Gespräch auf (TestBedienfeldUIThreadOhneNetzUndBruecke): Er startet fensterio-Goroutinen und holt
// deren Ergebnisse über Kanäle ab, geweckt per PostMessage.

// appSurface ist, was der UI-Thread vom App-Fenster braucht; fensterio.Surface erfüllt es, Tests setzen ein Double ein.
type appSurface interface {
	Focus()
	Pump()
	Close()
	UpdateApps(fensterio.AppList)
}

type openResult struct {
	name string
	o    *fensterio.Opened
	err  error
	// mit: mit der Sitzung aus der Anmeldung geöffnet; sitzung nennt welche (#2136).
	mit     bool
	sitzung uint64
}

// wake weckt den UI-Thread aus jeder Goroutine und blockiert nie.
func (a *application) wake() { postMessage.Call(a.window, wmEvents, 0, 0) }

// sendCommand stellt einen Befehl in die Anfragen der bestehenden Pipe-Verbindung (keine zweite Verbindung).
func (a *application) sendCommand(m pipe.Message) bool {
	select {
	case a.requests <- panelio.Request{Generation: a.gen.Load(), Commands: []pipe.Message{m}}:
		return true
	default:
		return false
	}
}

// startHaupt verdrahtet das Hauptfenster mit dieser Verbindung und diesen App-Fenstern. Ohne Zustandsordner bleibt
// es weg; das Menü arbeitet wie bisher.
func (a *application) startHaupt(rt *fensterio.Runtime) {
	h, err := fensterio.NewHaupt(fensterio.HauptConfig{
		Runtime: rt, Senden: a.sendCommand, Wake: a.wake,
		AppOeffnen: a.openMit, AppsSchliessen: a.appsSchliessen, Dialog: a.hauptDialog, Rueckfrage: a.frageZeigen,
	})
	if err == nil {
		a.haupt = h
	}
}

func (a *application) endeHaupt() {
	if a.haupt != nil {
		a.haupt.Ende()
		a.haupt = nil
	}
}

// drainApps nimmt Ergebnisse der Hintergrundarbeit ab: App-Liste, geöffnete Apps, Antworten an die Seiten.
func (a *application) drainApps() {
	// NewSurface pumpt beim Start der WebView Nachrichten; währenddessen nichts Neues anfangen.
	if a.embedding {
		return
	}
	for {
		select {
		case l := <-a.appLists:
			a.apps = l
			// Verschwindet eine App (Widerruf), schließt ihr Fenster; offene Fenster sperren die Dateien der WebView.
			fensterio.CloseMissing(a.surfaces, l.Names)
			for _, s := range a.surfaces {
				s.UpdateApps(l)
			}
			a.menueApps()
		case r := <-a.opened:
			a.handleOpened(r)
		default:
			for _, s := range a.surfaces {
				s.Pump()
			}
			if a.haupt != nil {
				a.haupt.Pumpen()
			}
			return
		}
	}
}

func (a *application) openApp(name string) {
	if a.openAsync == nil {
		return
	}
	if s := a.surfaces[name]; s != nil {
		s.Focus()
		return
	}
	if a.opening[name] {
		return
	}
	a.opening[name] = true
	a.openAsync(name, func(o *fensterio.Opened, err error) {
		select {
		case a.opened <- openResult{name: name, o: o, err: err}:
			a.wake()
		case <-a.ctx.Done():
			if o != nil {
				o.Close()
			}
		}
	})
}

func (a *application) handleOpened(r openResult) {
	// Ein Ergebnis aus einer beendeten Sitzung bekommt nichts mehr, auch keinen Hinweis; opening gehört schon der neuen.
	if r.mit && r.sitzung != a.sitzungNr {
		if r.o != nil {
			r.o.Close()
		}
		return
	}
	// Erst nach dem Start freigeben: ein zweiter Klick während NewSurface öffnet kein zweites Fenster auf demselben Profil.
	defer delete(a.opening, r.name)
	if r.err != nil || r.o == nil {
		a.notice("JanuaPort – App", appNichtVerfuegbar(r.name))
		return
	}
	name := r.name
	// Die Liste ohne diese App kann eingetroffen sein, während sie noch öffnete: CloseMissing fand dann kein Fenster,
	// und die Liste meldet nur Änderungen (#1342). Ohne diese Prüfung bliebe das Fenster samt gesperrtem Profil offen.
	// Mit der Sitzung kann die Liste des Läufers noch älter sein als die geöffnete App; dann gilt die App.
	aelter := r.mit && a.apps.ManifestSeq < r.o.ManifestSeq
	if !aelter && !fensterio.StillAssigned(a.apps.Names, name) {
		r.o.Close()
		return
	}
	a.embedding = true
	s, err := a.newSurface(r.o, fensterio.SurfaceConfig{OnLink: a.askLink, OnClosed: func() { delete(a.surfaces, name) }})
	a.embedding = false
	if err != nil {
		r.o.Close()
		a.notice("JanuaPort – App", "Die App „"+r.name+"“ kann nicht angezeigt werden (WebView2).")
		return
	}
	a.surfaces[name] = s
	s.UpdateApps(a.apps)
}

func appNichtVerfuegbar(name string) string {
	return "Die App „" + name + "“ ist nicht verfügbar. Bitte versuchen Sie es später noch einmal."
}

func (a *application) closeSurfaces() {
	for _, s := range a.surfaces {
		s.Close()
	}
}

// askLink fragt nativ, ob ein externer https-Link im Browser öffnen soll. Höchstens ein Dialog zugleich, und kurz
// nach dem letzten keine neue Frage (fenster.Linkschutz).
func (a *application) askLink(l fensterio.Link) {
	if a.aux != 0 || !a.linkschutz.DarfFragen(time.Now()) {
		return
	}
	a.auxLink = &l
	a.openAux("JanuaPort – Link", fenster.LinkPromptText(l.Host, l.URL), []string{"Öffnen", "Abbrechen"})
}

func (a *application) notice(title, text string) {
	if a.aux != 0 {
		return
	}
	a.auxLink = nil
	a.openAux(title, text, []string{"OK"})
}

// openAux zeigt einen kleinen nativen Dialog nach denselben Regeln wie die Rückfrage: nie aktivierend,
// gewöhnliche Knöpfe, kein Standardknopf, kein Anfangsfokus.
func (a *application) openAux(title, text string, options []string) {
	sw, _, _ := getSystemMetrics.Call(0)
	sh, _, _ := getSystemMetrics.Call(1)
	a.auxGeo.start(a.window)
	win := dpi.Box{W: 640, H: 300}.Scaled(a.auxGeo.dpi)
	x, y := max(0, (int(sw)-win.W)/2), max(0, (int(sh)-win.H)/2)
	h := createWindow(dialogExStyle, "JanuaPortBedienfeld", title, 0x80000000|0x00c00000|0x00080000, x, y, win.W, win.H, a.window, 0)
	if h == 0 {
		a.auxLink = nil
		return
	}
	a.aux = h
	a.auxGeo.create("STATIC", text, 0x40000000|0x10000000|0x80, dpi.Box{X: 20, Y: 20, W: 590, H: 120}, h, 0)
	for i, option := range options {
		b := a.auxGeo.create("BUTTON", option, buttonStyle, dpi.Box{X: 20 + i*300, Y: 170, W: 285, H: 40}, h, uintptr(200+i))
		if b == 0 {
			a.closeAux()
			return
		}
	}
	showWindow.Call(h, showNoActivate)
	if a.auxLink != nil {
		a.linkschutz.Gezeigt(time.Now())
	}
}

func (a *application) closeAux() {
	if a.auxLink != nil {
		a.linkschutz.Geschlossen(time.Now())
	}
	h := a.aux
	a.aux = 0
	a.auxLink = nil
	a.auxErneut = nil
	if h != 0 {
		destroyWindow.Call(h)
	}
}

// auxCommand: Knopf 0 ist bei der Linkfrage „Öffnen“; ein zu früher Klick darauf wird verworfen und der Dialog
// bleibt offen. Alles andere schließt nur, sofort.
func (a *application) auxCommand(button int) {
	if erneut := a.auxErneut; erneut != nil {
		a.closeAux()
		if button == 0 {
			a.embedding = true
			erneut()
			a.embedding = false
			a.wake()
		}
		return
	}
	link := a.auxLink
	if link != nil && button == 0 && !a.linkschutz.DarfOeffnen(time.Now()) {
		return
	}
	a.closeAux()
	if link != nil && button == 0 {
		_ = fensterio.OpenInBrowser(link.URL)
	}
}

// newWindowSurface ist die echte WebView; ein Fehler liefert nie einen Nicht-nil-Wert in der Schnittstelle.
func newWindowSurface(o *fensterio.Opened, cfg fensterio.SurfaceConfig) (appSurface, error) {
	s, err := fensterio.NewSurface(o, cfg)
	if err != nil {
		return nil, err
	}
	return s, nil
}
