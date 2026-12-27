package hauptfenster

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
)

// SEC-Auflagen zu JanuaPort/januaport#2202: Was die Person sieht, ist, was gesendet wird.

func mitAuswahl(werte ...string) Skript {
	sk := preisliste()
	sk.Felder = []Feld{{Name: "gruppe", Titel: "Artikelgruppe", Art: "auswahl", Pflicht: true}}
	for _, w := range werte {
		sk.Felder[0].Werte = append(sk.Felder[0].Werte, alsJSON(w))
	}
	return sk
}

// U1: Ändern sich die Felder unter der offenen Ansicht, gilt ein Klick, der noch der alten Anzeige galt, nicht für die
// neuen Werte. Nach der Sperre gilt „Starten“ wieder.
func TestSECEingabeNachWechselGesperrt(t *testing.T) {
	var vor atomicDauer
	w := bereit(t, mitSkript(mitAuswahl("Nur Entwurf", "Alles überschreiben")), func(c *Config) {
		c.Jetzt = func() time.Time { return time.Now().Add(vor.lies()) }
		c.KlickSperre = fenster.OeffnenWartezeit
	})
	w.oeffneEingabe("preisliste")
	w.c.Ausgang()
	vor.setze(5 * time.Second)
	w.mu.Lock()
	w.liste = mitSkript(mitAuswahl("Alles überschreiben", "Nur Entwurf"))
	w.mu.Unlock()
	w.c.tu(func() []func() { sitz := w.c.sitz; return []func(){func() { go w.c.lade(sitz) }} })
	w.warte("neue Auswahl", func() bool {
		f := w.c.Ansicht().Felder
		return len(f) == 1 && len(f[0].Optionen) == 3 && f[0].Optionen[1].Text == "Alles überschreiben"
	})
	w.c.Ausgang() // die Seite bekommt die neue Auswahl
	w.sende(map[string]string{"gruppe": "0"})
	time.Sleep(50 * time.Millisecond)
	if got := w.gesendeteEingaben(); len(got) != 0 {
		t.Fatalf("Der Klick galt „Nur Entwurf“, gesendet wurde %v", got)
	}
	vor.setze(5*time.Second + 2*fenster.OeffnenWartezeit)
	w.sende(map[string]string{"gruppe": "1"})
	w.warte("Start", func() bool { return len(w.gesendeteEingaben()) == 1 })
	if got := w.gesendeteEingaben()[0]; !strings.Contains(got, "Nur Entwurf") {
		t.Fatal(got)
	}
}

// U2: Der Kern lässt Auswahlwerte bis 200 Zeichen zu. Zwei verschiedene Werte sehen in der Auswahl nie gleich aus.
func TestSECAuswahlwerteUnterscheidbar(t *testing.T) {
	lang := strings.Repeat("a", 190)
	f := feldAnsicht(Feld{Name: "x", Art: "auswahl", Werte: []json.RawMessage{alsJSON(lang + " behalten"), alsJSON(lang + " löschen")}})
	if len(f.Optionen) != 3 || f.Optionen[1].Text == f.Optionen[2].Text {
		t.Fatalf("nicht zu unterscheiden: %+v", f.Optionen)
	}
}

// U3: Auch die Beschreibung an der Zeile ist fremder Text: ohne Richtungszeichen und gekürzt.
func TestSECBeschreibungAnDerZeile(t *testing.T) {
	sk := Skript{Name: "preisliste", Beschreibung: "Gut\u202egnusöl\n" + strings.Repeat("x", 400), Hoechstdauer: time.Minute}
	w := bereit(t, mitSkript(sk))
	z := w.c.Ansicht().Skripte[0]
	if z.Beschreibung == "" || strings.ContainsAny(z.Beschreibung, "\u202e\n") || len([]rune(z.Beschreibung)) > maxBeschreibung+len([]rune("… (gekürzt)")) {
		t.Fatalf("%q", z.Beschreibung)
	}
}
