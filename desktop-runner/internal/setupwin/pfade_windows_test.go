package setupwin

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func kurzname(t *testing.T, pfad string) string {
	t.Helper()
	p, err := windows.UTF16PtrFromString(pfad)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]uint16, 1024)
	n, err := windows.GetShortPathName(p, &b[0], uint32(len(b)))
	if err != nil || n == 0 {
		t.Fatal(err)
	}
	return windows.UTF16ToString(b[:n])
}

func TestWindowsAufloesenKurznameUndJunction(t *testing.T) {
	basis := t.TempDir()
	ordner := filepath.Join(basis, "Ein langer Ordnername")
	datei := kopie(t, ordner, "jnpt-bedienfeld.exe")
	link := filepath.Join(basis, "verweis")
	junction(t, link, ordner)
	d := Dateien{}
	lang, err := d.Aufloesen(datei)
	if err != nil || !strings.HasSuffix(lang, `\Ein langer Ordnername\jnpt-bedienfeld.exe`) || strings.HasPrefix(lang, `\\?\`) {
		t.Fatal(lang, err)
	}
	kurz := kurzname(t, datei)
	if strings.EqualFold(kurz, datei) {
		t.Log("Volume ohne Kurznamen, nur Junction geprüft")
	}
	for _, weg := range []string{kurz, filepath.Join(link, "jnpt-bedienfeld.exe"), strings.ToUpper(datei)} {
		if got, err := d.Aufloesen(weg); err != nil || !strings.EqualFold(got, lang) {
			t.Error(weg, got, err)
		}
	}
	// Was fehlt, behält seinen Namen unter dem aufgelösten Ordner.
	want := filepath.Join(filepath.Dir(lang), "fehlt.exe")
	if got, err := d.Aufloesen(filepath.Join(link, "fehlt.exe")); err != nil || !strings.EqualFold(got, want) {
		t.Error(got, err)
	}
	if lokal, err := (Herkunft{}).LokalesLaufwerk(link); err != nil || !lokal {
		t.Error("lokal", lokal, err)
	}
}

// Netzpfade werden nicht geöffnet, auch nicht über einen Verweis auf dem lokalen Laufwerk.
func TestWindowsNetzpfadWirdNichtGeoeffnet(t *testing.T) {
	netz := `\\127.0.0.1\freigabe-ohne-ziel\x.exe`
	basis := t.TempDir()
	wege := []string{netz}
	link := filepath.Join(basis, "insnetz")
	if out, err := exec.Command("cmd", "/c", "mklink", "/D", link, `\\127.0.0.1\freigabe-ohne-ziel`).CombinedOutput(); err == nil {
		wege = append(wege, filepath.Join(link, "x.exe"))
	} else {
		t.Log("Verweis ins Netz nicht anlegbar:", string(out), err)
	}
	for _, p := range wege {
		if lokal, err := (Herkunft{}).LokalesLaufwerk(p); lokal {
			t.Error("als lokal gemeldet", p, err)
		}
		if got, err := (Dateien{}).Aufloesen(p); err == nil {
			t.Error("aufgelöst", p, got)
		}
	}
}

func TestWindowsUmbenennenNieAufVorhandenes(t *testing.T) {
	basis := t.TempDir()
	von, nach := filepath.Join(basis, "von"), filepath.Join(basis, "nach")
	for _, p := range []string{von, nach} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	d := Dateien{}
	if d.Umbenennen(von, nach) == nil {
		t.Fatal("auf vorhandenen Ordner umbenannt")
	}
	datei, andere := filepath.Join(basis, "d"), filepath.Join(basis, "a")
	for _, p := range []string{datei, andere} {
		if err := os.WriteFile(p, []byte(p), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if d.Umbenennen(datei, andere) == nil {
		t.Fatal("vorhandene Datei überschrieben")
	}
	if err := d.Umbenennen(von, filepath.Join(basis, "neu")); err != nil {
		t.Fatal(err)
	}
}
