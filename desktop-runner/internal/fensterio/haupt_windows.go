//go:build windows

package fensterio

import (
	"path/filepath"
	"sync"

	"github.com/wailsapp/go-webview2/webviewloader"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/hauptfenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
)

// Das Hauptfenster (#2136) verbindet die Steuerung (internal/hauptfenster) mit Windows. Die Steuerung lebt so lange
// wie das Bedienfeld, das Fenster nur, solange es offen ist. Alle Methoden von Haupt laufen auf dem UI-Thread; was die
// Steuerung aus ihren Goroutinen an Fenster gibt, wartet in einer Schlange auf das nächste Pumpen.

const (
	hauptTitel    = "JanuaPort"
	textOhneKraft = "JanuaPort kann das Fenster nicht anzeigen. Bitte wenden Sie sich an Ihre IT."
	textLaufzeit  = "JanuaPort kann das Fenster nicht anzeigen. Auf diesem Rechner fehlt die Microsoft-Komponente WebView2. Bitte wenden Sie sich an Ihre IT."
)

// HauptConfig sind die Nähte zum Bedienfeld.
type HauptConfig struct {
	Runtime *Runtime
	// Senden stellt eine Nachricht in die Pipe-Verbindung des Bedienfelds und blockiert nie.
	Senden func(pipe.Message) bool
	// Wake weckt den UI-Thread aus jeder Goroutine.
	Wake func()
	// Die folgenden Rückrufe laufen auf dem UI-Thread. oeffne blockiert und gehört in eine Goroutine.
	AppOeffnen     func(name string, oeffne func() (*Opened, error))
	AppsSchliessen func()
	// Dialog zeigt einen nativen Dialog mit „Erneut versuchen“ und „Schließen“.
	Dialog func(titel, text string, erneut func())
	// Rueckfrage zeigt das native Fenster zu einem Angebot aus Fernstart oder Zeitplan; nil schließt es.
	Rueckfrage func(*Rueckfrage)
}

// Haupt ist das Hauptfenster samt seiner Steuerung.
type Haupt struct {
	cfg         HauptConfig
	steuerung   *hauptfenster.Steuerung
	datenordner string
	flaeche     *Surface
	startet     bool

	mu        sync.Mutex
	auftraege []func()
}

// NewHaupt baut die Steuerung; ein Fenster entsteht erst mit Zeigen.
func NewHaupt(cfg HauptConfig) (*Haupt, error) {
	root, err := platform.Root()
	if err != nil || cfg.Senden == nil || cfg.Wake == nil {
		return nil, ErrOpen
	}
	// Das Profil liegt neben der Zustandswurzel: Das Löschen der Personendaten lässt es stehen, es speichert nichts.
	h := &Haupt{cfg: cfg, datenordner: filepath.Join(filepath.Dir(root), "fenster")}
	h.steuerung = hauptfenster.Neu(hauptfenster.Config{
		Anlage:      func(adresse string) (hauptfenster.Anlage, error) { return NewAnlage(client.Trust{URL: adresse}) },
		Ruecksprung: ruecksprung,
		Browser:     OpenInBrowser,
		Laeufer:     cfg.Senden,
		Apps:        hauptApps{h},
		Wake:        cfg.Wake,
		Schliessen:  func() { h.spaeter(h.zumachen) },
		Rueckfrage:  h.rueckfrage,
	})
	return h, nil
}

type hauptApps struct{ h *Haupt }

func (a hauptApps) Oeffnen(name string, s hauptfenster.Sitzung) {
	api, ok := SitzungsAPI(s)
	rt := a.h.cfg.Runtime
	if !ok || rt == nil {
		return
	}
	a.h.spaeter(func() {
		a.h.cfg.AppOeffnen(name, func() (*Opened, error) { return rt.OpenMit(name, api) })
	})
}

func (a hauptApps) Schliessen(fertig func()) {
	a.h.spaeter(func() {
		a.h.cfg.AppsSchliessen()
		fertig()
	})
}

func (h *Haupt) spaeter(f func()) {
	h.mu.Lock()
	h.auftraege = append(h.auftraege, f)
	h.mu.Unlock()
	h.cfg.Wake()
}

// Pumpen führt die wartenden Aufträge aus und gibt die neue Ansicht an die Seite.
func (h *Haupt) Pumpen() {
	h.mu.Lock()
	auftraege := h.auftraege
	h.auftraege = nil
	h.mu.Unlock()
	for _, f := range auftraege {
		f()
	}
	if h.flaeche != nil {
		h.flaeche.Pump()
	}
}

// Nachricht gibt einen Rahmen der Pipe an die Steuerung; Unbrauchbares wird verworfen.
func (h *Haupt) Nachricht(roh []byte) {
	if m, err := pipe.DecodeServer(roh); err == nil {
		h.steuerung.Nachricht(m)
	}
}

// Bereit sagt, ob der Läufer schon seinen Zustand genannt hat.
func (h *Haupt) Bereit() bool { return h.steuerung.Bereit() }

// Persoenlich sagt, ob dieser Rechner ohne Kopplung läuft.
func (h *Haupt) Persoenlich() bool { return h.steuerung.Persoenlich() }

// ZeitplanPruefen: Ein eingeschalteter Zeitplan hat sich geändert.
func (h *Haupt) ZeitplanPruefen() bool { return h.steuerung.ZeitplanPruefen() }

func (h *Haupt) rueckfrage(r *Rueckfrage) {
	if h.cfg.Rueckfrage != nil {
		h.spaeter(func() { h.cfg.Rueckfrage(r) })
	}
}

// Antwort gibt die Antwort des Menschen auf die gezeigte Rückfrage an die Steuerung.
func (h *Haupt) Antwort(id string, starten bool) { h.steuerung.Antwort(id, starten) }

// Zeigen öffnet das Fenster oder holt es nach vorn. nachVorn gilt nur, wenn ein Mensch es eben verlangt hat (F1);
// vorher verliert jeder Knopf den Fokus (F3).
func (h *Haupt) Zeigen(nachVorn bool) {
	if h.startet {
		return
	}
	if h.flaeche != nil {
		if nachVorn {
			h.steuerung.Vorn()
			h.flaeche.Pump()
			h.flaeche.Focus()
		}
		return
	}
	if v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil || v == "" {
		h.fehlt(textLaufzeit, nachVorn)
		return
	}
	h.startet = true
	f, err := NewSpeicherSurface(Speicherfenster{
		Titel: hauptTitel, Datenordner: h.datenordner, Dateien: hauptfenster.Seite(),
		Empfang: h.steuerung.Befehl, Ausgang: h.steuerung.Ausgang, Nachvorn: nachVorn, Breite: hauptfenster.Breite, Hoehe: hauptfenster.Hoehe,
	}, SurfaceConfig{OnClosed: func() { h.flaeche = nil }})
	h.startet = false
	if err != nil {
		h.fehlt(textOhneKraft, nachVorn)
		return
	}
	if !f.closed { // während des Starts wieder geschlossen
		h.flaeche = f
		f.Pump()
	}
}

func (h *Haupt) fehlt(text string, nachVorn bool) {
	if h.cfg.Dialog != nil {
		h.cfg.Dialog(hauptTitel, text, func() { h.Zeigen(nachVorn) })
	}
}

func (h *Haupt) zumachen() {
	if h.flaeche != nil {
		h.flaeche.Close()
	}
}

// Ende schließt das Fenster beim Beenden des Bedienfelds. Die Sitzung des Läufers und ein laufendes Skript bleiben.
func (h *Haupt) Ende() {
	h.zumachen()
	h.steuerung.Close()
}
