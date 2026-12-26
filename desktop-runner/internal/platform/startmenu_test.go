package platform

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #1653 Ziel 2: `install` legt für den Benutzer den Startmenü-Eintrag „JanuaPort Bedienfeld“ an, `uninstall` räumt ihn weg.
// Die Entscheidungen (Reihenfolge, Rücknahme, Aufräumen) liegen hinter einer Naht und laufen unter Linux; nur das Schreiben der
// Verknüpfung (IShellLink) ist nativ.

type fakeMenu struct {
	target                               string // Ziel des Eintrags, "" = kein Eintrag
	created, removed                     int
	failCreate, failRemove, failSnapshot bool
}

func (m *fakeMenu) Create(target string) error {
	m.created++
	if m.failCreate {
		m.target = "halb-geschrieben" // Die Verknüpfung kann vor dem Fehler schon teilweise geschrieben sein.
		return errors.New("menu_create")
	}
	m.target = target
	return nil
}
func (m *fakeMenu) Remove() error {
	m.removed++
	m.target = ""
	if m.failRemove {
		return errors.New("menu_remove")
	}
	return nil
}
func (m *fakeMenu) Snapshot() (func() error, error) {
	if m.failSnapshot {
		return nil, errors.New("menu_snapshot")
	}
	old := m.target
	return func() error { m.target = old; return nil }, nil
}

func panelFixture(t *testing.T) (exe, panel string) {
	t.Helper()
	dir := t.TempDir()
	panel = filepath.Join(dir, "jnpt-bedienfeld.exe")
	if err := os.WriteFile(panel, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "desktop-runner.exe"), panel
}

func TestInstallLegtStartmenuEintragFuerDasBedienfeldAn(t *testing.T) {
	exe, panel := panelFixture(t)
	a, b, m := &pairAutostart{}, &pairAutostart{}, &fakeMenu{}
	if _, err := installPair(a, b, m, exe); err != nil {
		t.Fatal(err)
	}
	if m.target != panel || m.created != 1 {
		t.Fatalf("Eintrag zeigt auf %q (%d-mal angelegt), erwartet %q", m.target, m.created, panel)
	}
}

// Der Startmenü-Eintrag hängt nicht am Autostartweg: Auch der Rückfall auf HKCU Run legt ihn an.
func TestInstallMitRichtlinienRueckfallLegtStartmenuEintragAn(t *testing.T) {
	exe, panel := panelFixture(t)
	a, b, m := &pairAutostart{fail: "policy"}, &pairAutostart{fail: "policy"}, &fakeMenu{}
	fallback, err := installPair(a, b, m, exe)
	if err != nil || !fallback || m.target != panel {
		t.Fatal("Eintrag fehlt beim Rückfall", fallback, err, m)
	}
}

func TestInstallFehlerStelltAutostartUndStartmenuWieder(t *testing.T) {
	for _, c := range []struct {
		name      string
		panelFail string
		menuFail  bool
		before    string // Eintrag vor dem Aufruf
	}{
		{"Aufgabe des Bedienfelds scheitert, kein Eintrag vorher", "register", false, ""},
		{"Aufgabe des Bedienfelds scheitert, alter Eintrag", "register", false, "alt.exe"},
		{"Anlegen des Eintrags scheitert, kein Eintrag vorher", "", true, ""},
		{"Anlegen des Eintrags scheitert, alter Eintrag", "", true, "alt.exe"},
		{"Aufräumen des Run-Werts scheitert, alter Eintrag", "cleanup", false, "alt.exe"},
	} {
		t.Run(c.name, func(t *testing.T) {
			exe, _ := panelFixture(t)
			a := &pairAutostart{task: "old-runner", run: "old-run"}
			b := &pairAutostart{task: "old-panel", run: "old-panel-run", fail: c.panelFail}
			m := &fakeMenu{target: c.before, failCreate: c.menuFail}
			_, err := installPair(a, b, m, exe)
			if err == nil {
				t.Fatal("Fehler verschluckt")
			}
			if m.target != c.before {
				t.Errorf("Startmenü nicht wiederhergestellt: %q, erwartet %q", m.target, c.before)
			}
			if a.task != "old-runner" || a.run != "old-run" || b.task != "old-panel" || b.run != "old-panel-run" {
				t.Errorf("Autostart nicht wiederhergestellt: %+v %+v", a, b)
			}
		})
	}
}

func TestInstallOhneBedienfeldFasstDasStartmenuNichtAn(t *testing.T) {
	dir := t.TempDir()
	m := &fakeMenu{target: "alt.exe"}
	_, err := installPair(&pairAutostart{}, &pairAutostart{}, m, filepath.Join(dir, "desktop-runner.exe"))
	if !errors.Is(err, ErrPanelMissing) {
		t.Fatal(err)
	}
	if m.created != 0 || m.removed != 0 || m.target != "alt.exe" {
		t.Fatalf("Startmenü verändert: %+v", m)
	}
}

func TestInstallStartmenuSnapshotFehlerAendertNichts(t *testing.T) {
	exe, _ := panelFixture(t)
	a, b := &pairAutostart{task: "old-runner"}, &pairAutostart{task: "old-panel"}
	m := &fakeMenu{failSnapshot: true}
	if _, err := installPair(a, b, m, exe); err == nil {
		t.Fatal("Fehler verschluckt")
	}
	if a.registered != 0 || b.registered != 0 || a.task != "old-runner" || b.task != "old-panel" {
		t.Fatal("Autostart angefasst, obwohl der Stand des Startmenüs nicht gesichert werden konnte")
	}
}

func TestUninstallRaeumtStartmenuAuchBeiAutostartFehler(t *testing.T) {
	a := &pairAutostart{task: "runner", run: "runner", fail: "cleanup"}
	b := &pairAutostart{task: "panel", run: "panel"}
	m := &fakeMenu{target: "x.exe"}
	if err := uninstallPair(a, b, m); err == nil {
		t.Fatal("Fehler verschluckt")
	}
	if m.target != "" || m.removed != 1 {
		t.Fatalf("Startmenü-Eintrag übrig: %+v", m)
	}
}

func TestUninstallRaeumtAutostartAuchBeiStartmenuFehler(t *testing.T) {
	a := &pairAutostart{task: "runner", run: "runner"}
	b := &pairAutostart{task: "panel", run: "panel"}
	m := &fakeMenu{target: "x.exe", failRemove: true}
	err := uninstallPair(a, b, m)
	if err == nil || !strings.Contains(err.Error(), "menu_remove") {
		t.Fatalf("Fehler des Startmenüs nicht gemeldet: %v", err)
	}
	if a.task != "" || a.run != "" || b.task != "" || b.run != "" {
		t.Fatal("Autostart übrig", a, b)
	}
}

// --- Dateiteil: Ordner, Name, Überschreiben, Aufräumen, Rücknahme ---

func TestStartmenuEintragHeisstJanuaPort(t *testing.T) {
	if StartMenuLinkName != "JanuaPort.lnk" || alterStartMenuLinkName != "JanuaPort Bedienfeld.lnk" {
		t.Fatalf("Namen %q %q", StartMenuLinkName, alterStartMenuLinkName)
	}
	if StartMenuFolder != "JanuaPort" {
		t.Fatalf("Ordner %q", StartMenuFolder)
	}
}

// altUndNeu legt beide Einträge an: den bis 1.1.0 und den heutigen.
func altUndNeu(t *testing.T, e startMenuEntry) (alt, neu string) {
	t.Helper()
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	alt, neu = filepath.Join(e.dir, alterStartMenuLinkName), filepath.Join(e.dir, StartMenuLinkName)
	for p, inhalt := range map[string]string{alt: "alter Eintrag", neu: "neuer Eintrag"} {
		if err := os.WriteFile(p, []byte(inhalt), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return alt, neu
}

func TestStartmenuCreateEntferntDenAltenEintrag(t *testing.T) {
	e, _, _ := newEntry(t)
	alt, neu := altUndNeu(t, e)
	if err := e.Create("x.exe"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(alt); !os.IsNotExist(err) {
		t.Error("alter Eintrag übrig", err)
	}
	if b, _ := os.ReadFile(neu); string(b) != "lnk:x.exe" {
		t.Error(string(b))
	}
}

// Scheitert das Anlegen, bleibt der alte Eintrag: Sonst stünde gar keiner mehr da.
func TestStartmenuCreateFehlerLaesstDenAltenEintrag(t *testing.T) {
	e, _, _ := newEntry(t)
	alt, _ := altUndNeu(t, e)
	e.link = func(string, string) error { return errors.New("com") }
	if e.Create("x.exe") == nil {
		t.Fatal("Fehler verschluckt")
	}
	if _, err := os.Stat(alt); err != nil {
		t.Error("alter Eintrag fehlt", err)
	}
}

func TestStartmenuRemoveEntferntBeideNamen(t *testing.T) {
	e, _, _ := newEntry(t)
	alt, neu := altUndNeu(t, e)
	if err := e.Remove(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{alt, neu, e.dir} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Error("übrig", p, err)
		}
	}
}

func TestStartmenuSnapshotStelltBeideNamenWieder(t *testing.T) {
	e, _, _ := newEntry(t)
	alt, neu := altUndNeu(t, e)
	restore, err := e.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	for p, inhalt := range map[string]string{alt: "alter Eintrag", neu: "neuer Eintrag"} {
		if b, err := os.ReadFile(p); err != nil || string(b) != inhalt {
			t.Error(p, string(b), err)
		}
	}
}

type linkLog struct{ calls [][2]string }

// writer ersetzt IShellLink: schreibt das Ziel in die Datei, damit Inhalt und Aufruf prüfbar sind.
func (l *linkLog) write(path, target string) error {
	l.calls = append(l.calls, [2]string{path, target})
	return os.WriteFile(path, []byte("lnk:"+target), 0o600)
}

func newEntry(t *testing.T) (startMenuEntry, *linkLog, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Programs", StartMenuFolder)
	l := &linkLog{}
	return startMenuEntry{dir: dir, link: l.write}, l, filepath.Join(dir, StartMenuLinkName)
}

func TestStartmenuCreateLegtOrdnerUndVerknuepfungAn(t *testing.T) {
	e, l, file := newEntry(t)
	if err := e.Create(`C:\Läufer\jnpt-bedienfeld.exe`); err != nil {
		t.Fatal(err)
	}
	if len(l.calls) != 1 || l.calls[0] != [2]string{file, `C:\Läufer\jnpt-bedienfeld.exe`} {
		t.Fatalf("Aufrufe %v", l.calls)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != `lnk:C:\Läufer\jnpt-bedienfeld.exe` {
		t.Fatal(string(b), err)
	}
}

func TestStartmenuCreateUeberschreibtOhneDoppelteEintraege(t *testing.T) {
	e, _, file := newEntry(t)
	for _, target := range []string{"a.exe", "b.exe"} {
		if err := e.Create(target); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(file))
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if b, _ := os.ReadFile(file); string(b) != "lnk:b.exe" {
		t.Fatal(string(b))
	}
}

func TestStartmenuCreateFehlerWirdGemeldet(t *testing.T) {
	e, _, _ := newEntry(t)
	e.link = func(string, string) error { return errors.New("com") }
	if err := e.Create("x.exe"); err == nil || !strings.Contains(err.Error(), "com") {
		t.Fatal(err)
	}
}

func TestStartmenuRemoveEntferntDateiUndLeerenOrdner(t *testing.T) {
	e, _, file := newEntry(t)
	if err := e.Create("x.exe"); err != nil {
		t.Fatal(err)
	}
	if err := e.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("Verknüpfung übrig", err)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Fatal("leerer Ordner übrig", err)
	}
}

func TestStartmenuRemoveLaesstFremdesUndDenOrdnerStehen(t *testing.T) {
	e, _, file := newEntry(t)
	if err := e.Create("x.exe"); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(filepath.Dir(file), "Anderes.lnk")
	if err := os.WriteFile(foreign, []byte("fremd"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.Remove(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(foreign); err != nil || string(b) != "fremd" {
		t.Fatal("fremde Datei berührt", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("eigene Verknüpfung übrig")
	}
}

func TestStartmenuRemoveOhneEintragIstKeinFehler(t *testing.T) {
	e, _, _ := newEntry(t)
	if err := e.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.Remove(); err != nil {
		t.Fatal(err)
	}
}

func TestStartmenuSnapshotStelltVorherigeVerknuepfungWieder(t *testing.T) {
	e, _, file := newEntry(t)
	if err := e.Create("alt.exe"); err != nil {
		t.Fatal(err)
	}
	restore, err := e.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Create("neu.exe"); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "lnk:alt.exe" {
		t.Fatalf("Stand nicht wiederhergestellt: %q", b)
	}
}

func TestStartmenuSnapshotOhneVorherigesRaeumtAufAuchNachHalbemSchreiben(t *testing.T) {
	e, _, file := newEntry(t)
	restore, err := e.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	e.link = func(path, _ string) error {
		_ = os.WriteFile(path, []byte("halb"), 0o600)
		return errors.New("com")
	}
	if err := e.Create("x.exe"); err == nil {
		t.Fatal("Fehler verschluckt")
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("halbe Verknüpfung übrig")
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Fatal("neu angelegter Ordner übrig")
	}
}

func TestStartmenuSnapshotLaesstVorhandenenOrdnerStehen(t *testing.T) {
	e, _, file := newEntry(t)
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	restore, err := e.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Create("x.exe"); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("Verknüpfung übrig")
	}
	if _, err := os.Stat(e.dir); err != nil {
		t.Fatal("vorhandener Ordner entfernt", err)
	}
}
