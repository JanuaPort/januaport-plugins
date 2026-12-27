//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fensterio"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/panel"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/panelio"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

type fakeHaupt struct {
	persoenlich, bereit, pruefen bool
	gezeigt                      []bool
	antworten                    []string
}

func (f *fakeHaupt) Nachricht([]byte)      {}
func (f *fakeHaupt) Persoenlich() bool     { return f.persoenlich }
func (f *fakeHaupt) Bereit() bool          { return f.bereit }
func (f *fakeHaupt) Zeigen(v bool)         { f.gezeigt = append(f.gezeigt, v) }
func (f *fakeHaupt) Pumpen()               {}
func (f *fakeHaupt) Ende()                 {}
func (f *fakeHaupt) ZeitplanPruefen() bool { return f.pruefen }
func (f *fakeHaupt) Antwort(id string, starten bool) {
	f.antworten = append(f.antworten, fmt.Sprintf("%s %t", id, starten))
}

func mitHaupt(t *testing.T, a *application, h *fakeHaupt) {
	t.Helper()
	a.haupt = h
	alt := app
	app = a
	t.Cleanup(func() { app = alt })
}

// F1/F2: „zeigen“ wartet auf den ersten Zustand; ein Signal mit Daten wird verworfen.
func TestZeigenWartetAufDenZustandUndVerwirftDaten(t *testing.T) {
	a := newOpening(t).a
	h := &fakeHaupt{}
	mitHaupt(t, a, h)
	windowProc(0, wmZeigen, 1, 0)
	windowProc(0, wmZeigen, 0, 1)
	h.bereit = true
	a.zeigenNachholen(time.Now())
	if len(h.gezeigt) != 0 {
		t.Fatal("Signal mit Daten zeigt", h.gezeigt)
	}
	h.bereit = false
	windowProc(0, wmZeigen, 0, 0)
	if len(h.gezeigt) != 0 {
		t.Fatal("vor dem ersten Zustand gezeigt")
	}
	h.bereit = true
	a.zeigenNachholen(time.Now())
	a.zeigenNachholen(time.Now())
	if !slices.Equal(h.gezeigt, []bool{true}) {
		t.Fatal(h.gezeigt)
	}
	windowProc(0, wmZeigen, 0, 0)
	if len(h.gezeigt) != 2 {
		t.Fatal("zweites Signal zeigt nicht", h.gezeigt)
	}
}

// F1 (SEC-R4 P2): Ein verlangtes „zeigen“ verfällt nach 10 Sekunden. Sonst spränge das Fenster nach vorn, wenn der
// Läufer erst Minuten später hochkommt und der Mensch längst woanders tippt.
func TestZeigenVerfaelltNachZehnSekunden(t *testing.T) {
	for _, c := range []struct {
		nach    time.Duration
		gezeigt int
	}{{9 * time.Second, 1}, {11 * time.Second, 0}} {
		a := newOpening(t).a
		h := &fakeHaupt{}
		mitHaupt(t, a, h)
		windowProc(0, wmZeigen, 0, 0)
		h.bereit = true
		a.zeigenNachholen(time.Now().Add(c.nach))
		a.zeigenNachholen(time.Now())
		if len(h.gezeigt) != c.gezeigt {
			t.Errorf("nach %v: %v", c.nach, h.gezeigt)
		}
		// Ein neuer Klick öffnet das Fenster wieder.
		windowProc(0, wmZeigen, 0, 0)
		if len(h.gezeigt) != c.gezeigt+1 {
			t.Errorf("nach %v: neuer Klick ohne Wirkung: %v", c.nach, h.gezeigt)
		}
	}
}

func TestSymbolklickAmPersoenlichenRechnerOeffnetDasFenster(t *testing.T) {
	a := newOpening(t).a
	h := &fakeHaupt{persoenlich: true, bereit: true}
	mitHaupt(t, a, h)
	windowProc(0, wmTray, 0, 0x202)
	if !slices.Equal(h.gezeigt, []bool{true}) {
		t.Fatal(h.gezeigt)
	}
}

// Ein geänderter Zeitplan erreicht Tooltip und Menü beim nächsten Zeichnen, ohne das Fenster zu öffnen
// (JanuaPort/januaport#2202).
func TestZeitplanPruefenImInfobereich(t *testing.T) {
	a := newOpening(t).a
	a.model.Connection(panel.Connected)
	zustand, err := json.Marshal(pipe.Message{Type: "zustand", Zustand: "arbeitet", Netz: true})
	if err != nil {
		t.Fatal(err)
	}
	a.model.Receive(zustand, time.Now())
	h := &fakeHaupt{persoenlich: true, bereit: true, pruefen: true}
	mitHaupt(t, a, h)
	zeile := func() bool {
		return slices.ContainsFunc(a.model.View().Menu, func(i panel.Item) bool { return i.ID == "zeitplan_pruefen" })
	}
	a.render()
	if !zeile() || len(h.gezeigt) != 0 {
		t.Fatal(a.model.View().Menu, h.gezeigt)
	}
	h.pruefen = false
	a.render()
	if zeile() {
		t.Fatal("bleibt stehen")
	}
}

// Der Klick auf die Zeile zeigt nur das Fenster: Er schickt dem Läufer nichts, und keine andere Zeile öffnet es.
func TestZeitplanPruefenZeigtNurDasFenster(t *testing.T) {
	a := newOpening(t).a
	h := &fakeHaupt{persoenlich: true, bereit: true, pruefen: true}
	mitHaupt(t, a, h)
	a.requests = make(chan panelio.Request, 4)
	for _, id := range []string{"status", "pause15", "weiter", "anhalten", "fortsetzen", "gibt_es_nicht"} {
		a.gewaehlt(id)
	}
	if len(h.gezeigt) != 0 {
		t.Fatal("andere Zeile öffnet das Fenster", h.gezeigt)
	}
	for len(a.requests) > 0 {
		<-a.requests
	}
	a.gewaehlt("zeitplan_pruefen")
	if !slices.Equal(h.gezeigt, []bool{true}) || len(a.requests) != 0 || len(h.antworten) != 0 {
		t.Fatal(h.gezeigt, len(a.requests), h.antworten)
	}
}

func TestKeineAppsImMenueAmPersoenlichenRechner(t *testing.T) {
	a := newOpening(t).a
	h := &fakeHaupt{}
	mitHaupt(t, a, h)
	enthaelt := func() bool {
		return slices.ContainsFunc(a.model.View().Menu, func(i panel.Item) bool { return strings.Contains(i.ID, "kasse") })
	}
	a.appLists <- fensterio.AppList{Names: []string{"kasse"}, ManifestSeq: 1}
	a.drainApps()
	if !enthaelt() {
		t.Fatal("gekoppelter Rechner ohne App im Menü")
	}
	h.persoenlich = true
	a.menueApps()
	if enthaelt() {
		t.Fatal("am persönlichen Rechner öffnen Apps nur aus dem Fenster")
	}
}

// Die App öffnet mit der Sitzung; nach dem Abmelden bekommt ein spätes Ergebnis kein Fenster und keinen Hinweis.
func TestOeffnenMitSitzungNachAbmeldenVerworfen(t *testing.T) {
	rig := newOpening(t)
	a := rig.a
	o := newOpened(t, "kasse")
	los := make(chan struct{})
	a.openMit("kasse", func() (*fensterio.Opened, error) { <-los; return o, nil })
	a.appsSchliessen()
	close(los)
	ergebnis := warteErgebnis(t, a)
	a.opened <- ergebnis
	a.drainApps()
	if len(a.surfaces) != 0 || !o.Host.Closed() || a.aux != 0 {
		t.Fatal("Fenster nach dem Abmelden")
	}
}

// Der Läufer hat die Liste der Apps nach der Anmeldung eventuell noch nicht: Ist sie älter als die geöffnete App,
// bleibt das Fenster.
func TestOeffnenMitSitzungBeiAlterListe(t *testing.T) {
	rig := newOpening(t)
	a := rig.a
	o := newOpened(t, "kasse")
	o.ManifestSeq = 5
	a.apps = fensterio.AppList{ManifestSeq: 3}
	a.openMit("kasse", func() (*fensterio.Opened, error) { return o, nil })
	a.opened <- warteErgebnis(t, a)
	a.drainApps()
	if len(a.surfaces) != 1 || o.Host.Closed() {
		t.Fatal("Fenster fehlt")
	}
}

func warteErgebnis(t *testing.T, a *application) openResult {
	t.Helper()
	select {
	case r := <-a.opened:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("kein Ergebnis")
		return openResult{}
	}
}

// F1: Ein zweiter Start ohne Argument (Autostart) bleibt still; nur „zeigen“ setzt das Signal.
func TestWindowsZweiterStartNurMitZeigen(t *testing.T) {
	name := panel.ZeigenName(currentSID())
	h := erzeugeEreignis(name)
	if h == 0 {
		t.Fatal("kein Ereignis")
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	warte := func() uint32 {
		r, err := syscall.WaitForSingleObject(syscall.Handle(h), 0)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	zweiterStart(false)
	if warte() != syscall.WAIT_TIMEOUT {
		t.Fatal("Autostart hat das Signal gesendet")
	}
	zweiterStart(true)
	if warte() != syscall.WAIT_OBJECT_0 {
		t.Fatal("kein Signal")
	}
}

// Der Läufer meldet seinen Zustand jede Sekunde; das Menü wird nur beim Wechsel des Modus neu gesetzt.
func TestMenueNurBeimModuswechselNeu(t *testing.T) {
	a := newOpening(t).a
	h := &fakeHaupt{persoenlich: true}
	mitHaupt(t, a, h)
	a.apps = fensterio.AppList{Names: []string{"kasse"}}
	a.model.SetApps(a.apps.Names)
	a.moduswechsel()
	if len(a.model.View().Menu) == 0 || slices.ContainsFunc(a.model.View().Menu, func(i panel.Item) bool { return strings.Contains(i.ID, "kasse") }) {
		t.Fatal(a.model.View().Menu)
	}
	a.model.SetApps(a.apps.Names)
	a.moduswechsel()
	if !slices.ContainsFunc(a.model.View().Menu, func(i panel.Item) bool { return strings.Contains(i.ID, "kasse") }) {
		t.Fatal("ohne Wechsel neu gesetzt")
	}
}

// Paket B: „beenden“ schließt das Bedienfeld auf demselben Weg wie das Menü; ein Signal mit Daten wird verworfen.
func TestBeendenSignalSchliesstDasBedienfeld(t *testing.T) {
	a := newOpening(t).a
	mitHaupt(t, a, &fakeHaupt{})
	beendet := 0
	a.cancel = func() { beendet++ }
	windowProc(0, wmBeenden, 1, 0)
	if beendet != 0 {
		t.Fatal("Signal mit Daten beendet")
	}
	windowProc(0, wmBeenden, 0, 0)
	if beendet != 1 {
		t.Fatal("nicht beendet", beendet)
	}
}
