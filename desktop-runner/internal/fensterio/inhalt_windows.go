//go:build windows

package fensterio

import (
	"path/filepath"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/edge"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
)

// inhalt ist, was ein Fenster zeigt und wer mit ihm sprechen darf. Fenster, Sperren und Browserstart sind für alle
// Inhalte dieselben (webview_windows.go); hier steht nur, worin sich eine App und das Hauptfenster unterscheiden.
type inhalt interface {
	fensterTitel() string
	groesse() (breite, hoehe int)
	datenordner() string
	startURL() string
	navigation(uri string) NavVerdict
	neuesFenster(uri string) NavVerdict
	// anfrage ist Schicht 1 je Anfrage des Browsers.
	anfrage(uri string, dokument bool) anfrageUrteil
	// verbinden richtet ein, was der Inhalt vor der ersten Navigation braucht.
	verbinden(*edge.Chromium) error
	// empfangen nimmt eine Seitennachricht an oder verwirft sie (false) nach ihrer Quelle.
	empfangen(source, msg string) bool
	antworten() [][]byte
	absturz()
	beendet()
}

// anfrageUrteil: durchlassen, aus dem Speicher beantworten (body) oder, als Nullwert, sperren.
type anfrageUrteil struct {
	durch bool
	body  []byte
	kopf  string
}

// appInhalt ist eine geöffnete App: geprüfter Ordner als virtueller Host, Brücke und Gateway.
type appInhalt struct{ o *Opened }

func (a appInhalt) fensterTitel() string               { return fenster.WindowTitle(a.o.Name) }
func (a appInhalt) groesse() (int, int)                { return 1000, 700 }
func (a appInhalt) datenordner() string                { return a.o.UserDataDir }
func (a appInhalt) startURL() string                   { return fenster.StartURL(a.o.Name) }
func (a appInhalt) navigation(uri string) NavVerdict   { return NavigationVerdict(a.o.Name, uri) }
func (a appInhalt) neuesFenster(uri string) NavVerdict { return NewWindowVerdict(a.o.Name, uri) }

func (a appInhalt) verbinden(c *edge.Chromium) error {
	host, ok := fenster.AppHost(a.o.Name)
	v3 := c.GetICoreWebView2_3()
	if !ok || v3 == nil || !filepath.IsAbs(a.o.Dir) {
		return ErrWebView
	}
	return v3.SetVirtualHostNameToFolderMapping(host, a.o.Dir, edge.COREWEBVIEW2_HOST_RESOURCE_ACCESS_KIND(edge.COREWEBVIEW2_HOST_RESOURCE_ACCESS_KIND_DENY))
}

// empfangen reicht jede Nachricht an den Host; der prüft Quelle und Befehl (fenster.MessageAllowed).
func (a appInhalt) empfangen(source, msg string) bool {
	a.o.Host.Receive(MessageSource(source), msg)
	return true
}

func (a appInhalt) antworten() [][]byte { return a.o.Host.Drain() }
func (a appInhalt) absturz()            { a.o.Host.Fail() }
func (a appInhalt) beendet()            { a.o.Close() }

// Speicherfenster ist das Hauptfenster (#2136): Die Seite kommt nur aus dem Arbeitsspeicher, es gibt keinen Ordner
// und keine Brücke der Apps. Empfang und Ausgang laufen auf dem UI-Thread und dürfen nicht blockieren.
type Speicherfenster struct {
	Titel       string
	Datenordner string
	Dateien     fenster.Speicher
	Empfang     func(nachricht string)
	Ausgang     func() [][]byte
	// Nachvorn holt das neue Fenster nach vorn und gibt ihm den Fokus: nur, wenn ein Mensch es eben geöffnet hat.
	Nachvorn      bool
	Breite, Hoehe int
}

type speicherInhalt struct {
	f   Speicherfenster
	cfg *SurfaceConfig
}

func (s speicherInhalt) fensterTitel() string { return s.f.Titel }
func (s speicherInhalt) groesse() (int, int) {
	if s.f.Breite > 0 && s.f.Hoehe > 0 {
		return s.f.Breite, s.f.Hoehe
	}
	return 560, 760
}
func (s speicherInhalt) datenordner() string { return s.f.Datenordner }
func (s speicherInhalt) startURL() string    { return fenster.SpeicherStartURL() }

func (s speicherInhalt) navigation(uri string) NavVerdict {
	return NavVerdict{Cancel: !fenster.SpeicherSeite(uri) && !s.cfg.ohneNavigationssperre}
}

// Die Oberfläche hat keine Links nach außen; ein neues Fenster entsteht nie.
func (s speicherInhalt) neuesFenster(string) NavVerdict { return NavVerdict{Cancel: true} }

func (s speicherInhalt) anfrage(uri string, _ bool) anfrageUrteil {
	body, typ, ok := s.f.Dateien.Antwort(uri)
	if !ok {
		return anfrageUrteil{durch: s.cfg.filterDurchlaessig}
	}
	kopf := fenster.SpeicherKopfzeilen(typ)
	if s.cfg.ohneKopfCSP {
		kopf = "Content-Type: " + typ
	}
	return anfrageUrteil{body: body, kopf: kopf}
}

func (speicherInhalt) verbinden(*edge.Chromium) error { return nil }

func (s speicherInhalt) empfangen(source, msg string) bool {
	if !fenster.SpeicherSeite(source) {
		return false
	}
	if s.f.Empfang != nil {
		s.f.Empfang(msg)
	}
	return true
}

func (s speicherInhalt) antworten() [][]byte {
	if s.f.Ausgang == nil {
		return nil
	}
	return s.f.Ausgang()
}
func (speicherInhalt) absturz() {}
func (speicherInhalt) beendet() {}

// NewSpeicherSurface öffnet das Hauptfenster mit denselben Sperren wie eine App.
func NewSpeicherSurface(f Speicherfenster, cfg SurfaceConfig) (*Surface, error) {
	s := &Surface{cfg: cfg, chromium: edge.NewChromium(), nachvorn: f.Nachvorn}
	s.in = speicherInhalt{f: f, cfg: &s.cfg}
	return s.starten()
}
