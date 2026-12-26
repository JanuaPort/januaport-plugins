package platform

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Die Anmeldewege des Setups (#2136) gegen echten Taskplaner, HKCU Run und IShellLink, aber mit Testnamen und einem
// Testordner statt des Startmenüs.
func testWege(t *testing.T) Anmeldewege {
	t.Helper()
	name := "JanuaPort-Setup-Test-" + strconv.Itoa(os.Getpid())
	w := Anmeldewege{
		laeufer:    nativeAutostart{name: name, value: name},
		bedienfeld: nativeAutostart{name: name + "-Panel", value: name + "-Panel", panel: true},
		menu:       startMenuEntry{dir: filepath.Join(t.TempDir(), StartMenuFolder), link: writeShellLink},
	}
	t.Cleanup(func() { _ = w.Entfernen() })
	return w
}

func TestWindowsAnmeldewege(t *testing.T) {
	w := testWege(t)
	dir := l6WorkDirTemp(t)
	laeufer, bedienfeld := filepath.Join(dir, "a b", "desktop-runner.exe"), filepath.Join(dir, "a b", "jnpt-bedienfeld.exe")
	if err := os.MkdirAll(filepath.Dir(laeufer), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{laeufer, bedienfeld} {
		if err := os.WriteFile(p, []byte("MZ"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if exe, _, err := w.Stand(); err != nil || exe != "" {
		t.Fatal("vorher leer", exe, err)
	}
	zurueck, err := w.Schnappschuss()
	if err != nil {
		t.Fatal(err)
	}
	rueckfall, err := w.Eintragen(laeufer, bedienfeld)
	if err != nil || rueckfall {
		t.Fatal(rueckfall, err)
	}
	if exe, ueber, err := w.Stand(); err != nil || !ueber || !strings.EqualFold(exe, laeufer) {
		t.Fatal("Stand aus der Aufgabe", exe, ueber, err)
	}
	// W8: Aufgabe und Verknüpfung arbeiten im Systemordner.
	for _, n := range []nativeAutostart{w.laeufer, w.bedienfeld} {
		x, err := taskXML(n.name)
		if err != nil || !strings.Contains(x, "<WorkingDirectory>"+escape(systemOrdner(t))+"</WorkingDirectory>") {
			t.Fatal("Arbeitsverzeichnis der Aufgabe", err, x)
		}
	}
	menu := w.menu.(startMenuEntry)
	if _, workdir, _, err := readShellLink(menu.file()); err != nil || !strings.EqualFold(workdir, systemOrdner(t)) {
		t.Fatal("Arbeitsverzeichnis der Verknüpfung", workdir, err)
	}
	if err := zurueck(); err != nil {
		t.Fatal(err)
	}
	if exe, _, err := w.Stand(); err != nil || exe != "" {
		t.Fatal("Schnappschuss nicht zurück", exe, err)
	}
	if _, err := os.Stat(menu.file()); !os.IsNotExist(err) {
		t.Fatal("Verknüpfung nach Rückweg", err)
	}

	// Ohne Aufgabe gilt der Run-Eintrag.
	if err := w.laeufer.SetRun(laeufer); err != nil {
		t.Fatal(err)
	}
	if exe, ueber, err := w.Stand(); err != nil || ueber || !strings.EqualFold(exe, laeufer) {
		t.Fatal("Stand aus Run", exe, ueber, err)
	}
	// Der alte Startmenü-Name verschwindet beim Entfernen und bei AlteVerknuepfungEntfernen.
	if err := os.MkdirAll(menu.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	alt := filepath.Join(menu.dir, alterStartMenuLinkName)
	if err := os.WriteFile(alt, []byte("alt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.AlteVerknuepfungEntfernen(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(alt); !os.IsNotExist(err) {
		t.Fatal("alter Eintrag übrig", err)
	}
	if _, err := w.Eintragen(laeufer, bedienfeld); err != nil {
		t.Fatal(err)
	}
	if err := w.Entfernen(); err != nil {
		t.Fatal(err)
	}
	if exe, _, err := w.Stand(); err != nil || exe != "" {
		t.Fatal("nach Entfernen", exe, err)
	}
}
