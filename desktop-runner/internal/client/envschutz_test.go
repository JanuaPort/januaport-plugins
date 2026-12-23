package client

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// JanuaPort/januaport#1780: Der fertige Ordner envs/<key> bekommt Leserechte (Setzen), und jeder Weg, der ihn löscht,
// hebt sie vorher auf (Aufheben). Die Rechte selbst setzt die Plattform (Windows-Tests in internal/platform); hier
// geht es um Zeitpunkt und Reihenfolge, deshalb ein protokollierender Ersatz.

var errSchutz = errors.New("env_schutz_probe")

type probeSchutz struct {
	b            *syncBed
	aufrufe      []string // "setzen <name>" / "aufheben <name>"
	setzenFehler error
}

func (p *probeSchutz) Setzen(dir string) error {
	p.b.t.Helper()
	p.aufrufe = append(p.aufrufe, "setzen "+filepath.Base(dir))
	if _, err := os.Stat(filepath.Join(dir, "pin", "main.py")); err != nil && p.b.pruefeFertig {
		p.b.t.Error("Rechte vor dem fertigen Ordner gesetzt:", err)
	}
	if filepath.Dir(dir) != filepath.Join(p.b.st.Root, "envs") {
		p.b.t.Error("Rechte am falschen Ordner:", dir)
	}
	if p.b.pruefeFertig && p.b.exists("env-"+filepath.Base(dir)) {
		p.b.t.Error("Siegel vor den Rechten gespeichert")
	}
	return p.setzenFehler
}

func (p *probeSchutz) Aufheben(dir string) error {
	p.aufrufe = append(p.aufrufe, "aufheben "+filepath.Base(dir))
	if _, err := os.Stat(dir); err != nil {
		p.b.t.Error("Rechte erst nach dem Löschen aufgehoben:", err)
	}
	return nil
}

func (p *probeSchutz) zaehle(was string, pin Pin) int {
	n := 0
	for _, a := range p.aufrufe {
		if a == was+" "+envKey(pin) {
			n++
		}
	}
	return n
}

func schutzBed(t *testing.T) (*syncBed, *probeSchutz) {
	t.Helper()
	b := newSyncBed(t)
	g := &probeSchutz{b: b}
	b.st.Envs = g
	return b, g
}

// Die Rechte kommen am endgültigen Ort, nach dem Umbenennen und vor dem Siegel: Bricht der Läufer dazwischen ab,
// ist der Stand unfertig und wird neu gebaut.
func TestEnvSchutzNachDemVerschiebenVorDemSiegel(t *testing.T) {
	b, g := schutzBed(t)
	p := b.echterPin("echt")
	b.pruefeFertig = true
	b.serve(b.manifest(1, nil, b.gut, p))
	if err := b.sync(); err != nil {
		t.Fatal("Sync:", err)
	}
	if g.zaehle("setzen", p) != 1 || !b.hatUmgebung(p) {
		t.Fatalf("Aufrufe %v, Umgebung %v, runner.log %q", g.aufrufe, b.hatUmgebung(p), b.log())
	}
}

// Ohne Rechte keine Umgebung (fail-closed): kein Siegel, der Pin ist nicht bereit. Der nächste Abgleich baut neu und
// hebt am liegengebliebenen Ordner vorher die Rechte auf.
func TestEnvSchutzFehlerHinterlaesstKeinSiegel(t *testing.T) {
	b, g := schutzBed(t)
	p := b.echterPin("echt")
	g.setzenFehler = errSchutz
	b.serve(b.manifest(1, nil, b.gut, p))
	if err := b.sync(); err != nil {
		t.Fatal("Sync:", err)
	}
	if b.hatUmgebung(p) || b.exists("env-"+envKey(p)) {
		t.Fatal("Umgebung ohne Rechte freigegeben")
	}
	if !b.hatUmgebung(b.gut) {
		t.Fatal("fremder Pin mitgerissen")
	}
	g.setzenFehler, g.aufrufe = nil, nil
	b.serve(b.manifest(2, nil, b.gut, p))
	if err := b.sync(); err != nil {
		t.Fatal("Sync:", err)
	}
	if !b.hatUmgebung(p) || !slices.Equal(g.aufrufe, []string{"aufheben " + envKey(p), "setzen " + envKey(p)}) {
		t.Fatalf("Aufrufe %v, Umgebung %v", g.aufrufe, b.hatUmgebung(p))
	}
}

// Abbruch zwischen Umbenennen und Rechten (oder ein Bestand der alten Fassung): Der nächste Start holt die Rechte
// nach, und zwar nur an gültigen Schlüsseln und echten Ordnern.
func TestEnvSchutzBeimStartNachgeholt(t *testing.T) {
	b, g := schutzBed(t)
	alt := b.vorrat("bbb")[0]
	fremd := filepath.Join(b.st.Root, "envs", ".prepare-123")
	if err := os.MkdirAll(fremd, 0o700); err != nil {
		t.Fatal(err)
	}
	verweis := b.pin("verweis", "cccccccccccccccccccccccccccccccccccccccc")
	linkDir(t, b.envDir(verweis), t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = b.e.Run(ctx)
	if g.zaehle("setzen", alt) != 1 || g.zaehle("setzen", b.gut) != 1 || len(g.aufrufe) != 2 {
		t.Fatalf("Aufrufe: %v", g.aufrufe)
	}
}

// Das Abräumen entzogener Umgebungen hebt die Rechte vorher auf, an behaltenen nicht.
func TestEnvSchutzVorDemAbraeumenAufgehoben(t *testing.T) {
	b, g := schutzBed(t)
	weg := b.vorrat("bbb")[0]
	b.serve(b.manifest(1, nil, b.gut))
	if err := b.sync(); err != nil {
		t.Fatal("Sync:", err)
	}
	if g.zaehle("aufheben", weg) != 1 || g.zaehle("aufheben", b.gut) != 0 || !b.hatNichts(weg) {
		t.Fatalf("Aufrufe %v, weg übrig %v", g.aufrufe, !b.hatNichts(weg))
	}
}

// Widerruf und Neukopplung löschen den ganzen Zustandsordner; vorher werden alle Umgebungen aufgehoben, auch eine
// unter fremdem Namen. Ein Verweis bleibt unangetastet.
func TestEnvSchutzVorDemWiderrufAufgehoben(t *testing.T) {
	b, g := schutzBed(t)
	alt := b.vorrat("bbb")[0]
	fremd := filepath.Join(b.st.Root, "envs", "umbenannt")
	if err := os.MkdirAll(fremd, 0o700); err != nil {
		t.Fatal(err)
	}
	linkDir(t, filepath.Join(b.st.Root, "envs", "verweis"), t.TempDir())
	if err := b.st.Revoke(); err != nil {
		t.Fatal(err)
	}
	want := []string{"aufheben " + envKey(alt), "aufheben " + envKey(b.gut), "aufheben umbenannt"}
	slices.Sort(want)
	got := slices.Clone(g.aufrufe)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("Aufrufe %v, erwartet %v", got, want)
	}
	if _, err := os.Stat(b.st.Root); !os.IsNotExist(err) {
		t.Fatal("Zustand übrig", err)
	}
}

// uninstall hebt die Rechte auf, lässt den Ordner aber liegen. Ohne Schutz (Linux, Tests) ist es ein Leerlauf.
func TestEnvSchutzAufhebenOhneLoeschen(t *testing.T) {
	b, g := schutzBed(t)
	if err := SchutzAufheben(b.st.Root, g); err != nil {
		t.Fatal(err)
	}
	if g.zaehle("aufheben", b.gut) != 1 || !b.exists("envs", envKey(b.gut)) {
		t.Fatalf("Aufrufe %v", g.aufrufe)
	}
	if err := SchutzAufheben(b.st.Root, nil); err != nil {
		t.Fatal(err)
	}
	if err := SchutzAufheben(filepath.Join(t.TempDir(), "fehlt"), g); err != nil {
		t.Fatal(err)
	}
}
