package setup

import (
	"os"
	"path/filepath"
	"testing"
)

// SEC-Auflage X1 zu JanuaPort/januaport#2136: Der Autostart kann den Programmordner unter einer anderen Schreibweise
// nennen (Kurzname wie BENUTZ~1, Verweis auf einen Ordner darüber). Windows meldet am Prozess den langen Namen.
func aliasWelt(t *testing.T) *welt {
	t.Helper()
	w := installierteWelt(t)
	alias := filepath.Join(w.root, "PROGRA~1")
	verweis(t, filepath.Dir(w.ziel), alias)
	exe := filepath.Join(alias, filepath.Base(w.ziel), LaeuferExe)
	if _, err := os.Stat(exe); err != nil {
		t.Fatal(err)
	}
	w.autostart.Laeufer = exe
	for _, o := range []string{w.ziel, filepath.Dir(exe)} {
		w.signiert[filepath.Join(o, LaeuferExe)] = true
		w.signiert[filepath.Join(o, BedienfeldExe)] = true
	}
	return w
}

// Das Aufräumen löscht nie die eben installierten Programme.
func TestSECAliasLoeschtNichtDenNeuenStand(t *testing.T) {
	w := aliasWelt(t)
	soll(t, w.lauf(Still), CodeFertig, "")
	w.installiert()
}

// Ein Läufer bis 0.5.6 (weder Ereignis noch Dateisperre) wird auch unter der anderen Schreibweise gefunden.
func TestSECAliasFindetAltenLaeufer(t *testing.T) {
	w := aliasWelt(t)
	p := w.altlaeufer()
	p.dateisperre = false
	soll(t, w.lauf(EntfernenStill), CodeFertig, "")
	if !p.tot {
		t.Error("entfernt gemeldet, der alte Läufer läuft weiter")
	}
}

type zugangUnklar struct{ fZustand }

func (zugangUnklar) ZugangGespeichert() (bool, error) { return false, errProbe }

// Lässt sich nach dem Widerruf nicht prüfen, ob noch ein Zugang gespeichert ist, gilt er als gespeichert.
func TestSECUnklarerZugangIstKeinErfolg(t *testing.T) {
	w := installierteWelt(t)
	w.rechner, w.still = Roboter, true
	s := w.setup()
	s.Zustand = zugangUnklar{fZustand{w}}
	soll(t, s.Run(Eingabe{Modus: EntfernenStillKopplung, Version: w.version, Nutzlast: w.nutzlast}), CodeSteht, FehlerZugang)
}
