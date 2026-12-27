package setup

import (
	"os"
	"path/filepath"
	"testing"
)

func verweis(t *testing.T, ziel, pfad string) {
	t.Helper()
	if err := os.Symlink(ziel, pfad); err != nil {
		t.Skip("Verweise hier nicht anlegbar:", err)
	}
}

func TestOSDateienGegenEchteOrdner(t *testing.T) {
	d, r := OSDateien{}, t.TempDir()
	art := func(p string, soll Art) {
		t.Helper()
		if ist, err := d.Art(p); err != nil || ist != soll {
			t.Errorf("Art(%s) = %v %v, soll %v", filepath.Base(p), ist, err, soll)
		}
	}
	ordner := filepath.Join(r, "a", "b")
	art(ordner, Fehlt)
	if err := d.OrdnerAnlegen(ordner); err != nil {
		t.Fatal(err)
	}
	art(ordner, Ordner)
	if d.OrdnerAnlegen(ordner) == nil {
		t.Error("vorhandener Ordner wird nicht wiederverwendet")
	}
	datei := filepath.Join(ordner, "x")
	if err := d.Schreiben(datei, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	art(datei, Datei)
	if d.Schreiben(datei, []byte("neu")) == nil {
		t.Error("vorhandene Datei überschrieben")
	}
	if h, err := d.Hash(datei); err != nil || h != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Error("Hash", h, err)
	}
	nach := filepath.Join(r, "c")
	if err := d.Umbenennen(ordner, nach); err != nil {
		t.Fatal(err)
	}
	art(ordner, Fehlt)
	art(nach, Ordner)
	if d.Umbenennen(filepath.Join(r, "a"), nach) == nil {
		t.Error("auf einen vorhandenen Ordner umbenannt")
	}
	if err := d.Loeschen(filepath.Join(nach, "x")); err != nil {
		t.Fatal(err)
	}
	if err := d.Loeschen(filepath.Join(nach, "x")); err != nil {
		t.Error("fehlende Datei ist kein Fehler", err)
	}
	if err := d.Schreiben(filepath.Join(nach, "y"), nil); err != nil {
		t.Fatal(err)
	}
	if d.Loeschen(nach) == nil {
		t.Error("Loeschen entfernt nur Dateien")
	}
	link := filepath.Join(r, "link")
	verweis(t, nach, link)
	art(link, Anderes)
}
