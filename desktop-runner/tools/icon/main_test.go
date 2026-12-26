package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// synthetisches Bild: transparenter Rand, innen ein Verlauf. Kein Markenzeichen, nur für die Prüfung der Schritte.
func testBild(w, h int, innen image.Rectangle) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := innen.Min.Y; y < innen.Max.Y; y++ {
		for x := innen.Min.X; x < innen.Max.X; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	return img
}

func TestGroessenSindDieSiebenWindowsStufen(t *testing.T) {
	want := []int{16, 24, 32, 48, 64, 128, 256}
	if len(Groessen) != len(want) {
		t.Fatalf("Größen %v", Groessen)
	}
	for i := range want {
		if Groessen[i] != want[i] {
			t.Fatalf("Größen %v, erwartet %v", Groessen, want)
		}
	}
}

func TestZuschneidenEntferntRandUndBleibtQuadratisch(t *testing.T) {
	// 400 breit, 300 hoch deckend: Kantenlänge 400, Rand 4 % = 16 je Seite.
	img := testBild(1000, 1000, image.Rect(300, 200, 700, 500))
	out, err := Zuschneiden(img)
	if err != nil {
		t.Fatal(err)
	}
	b := out.Bounds()
	if b.Dx() != b.Dy() || b.Dx() != 400+2*16 {
		t.Fatalf("Größe %dx%d, erwartet 432x432", b.Dx(), b.Dy())
	}
	// Die deckende Fläche liegt mittig: links/rechts 16 Rand, oben/unten (432-300)/2 = 66.
	at := func(x, y int) uint8 { _, _, _, a := out.At(x, y).RGBA(); return uint8(a >> 8) }
	if at(15, 216) != 0 || at(16, 216) != 255 || at(415, 216) != 255 || at(416, 216) != 0 {
		t.Error("linker/rechter Rand stimmt nicht")
	}
	if at(216, 65) != 0 || at(216, 66) != 255 || at(216, 365) != 255 || at(216, 366) != 0 {
		t.Error("oberer/unterer Rand stimmt nicht")
	}
}

func TestZuschneidenRandAmBildrandBleibtTransparent(t *testing.T) {
	// Deckend bis an die Bildkante: der Rand darf nicht aus dem Bild herausgelesen werden, sondern wird transparent aufgefüllt.
	img := testBild(100, 100, image.Rect(0, 0, 100, 100))
	out, err := Zuschneiden(img)
	if err != nil {
		t.Fatal(err)
	}
	if b := out.Bounds(); b.Dx() != 108 || b.Dy() != 108 {
		t.Fatalf("Größe %v", b)
	}
	if _, _, _, a := out.At(0, 0).RGBA(); a != 0 {
		t.Error("Rand nicht transparent")
	}
	if _, _, _, a := out.At(4, 4).RGBA(); a == 0 {
		t.Error("Inhalt fehlt")
	}
}

func TestZuschneidenLeeresBildIstFehler(t *testing.T) {
	if _, err := Zuschneiden(image.NewNRGBA(image.Rect(0, 0, 50, 50))); err == nil {
		t.Fatal("vollständig transparentes Bild angenommen")
	}
}

func TestObjektIstDeterministisch(t *testing.T) {
	img := testBild(700, 700, image.Rect(100, 120, 600, 560))
	a, err := Objekt(img)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Objekt(img)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("zwei Läufe liefern verschiedene Bytes")
	}
	// Gleiche Pixel aus frisch dekodierter Datei: die Bytes hängen nur von den Pixeln ab, nicht vom Speicher.
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	dec, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Objekt(dec)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, c) {
		t.Fatal("dekodiertes Bild liefert andere Bytes")
	}
	// COFF-Kopf: AMD64 (0x8664), keine Zeitmarke.
	if a[0] != 0x64 || a[1] != 0x86 {
		t.Errorf("Maschine %#x%02x", a[1], a[0])
	}
	if a[4] != 0 || a[5] != 0 || a[6] != 0 || a[7] != 0 {
		t.Error("Zeitstempel im COFF-Kopf gesetzt")
	}
}

func TestQuelleMitFalscherSummeWirdAbgewiesen(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, testBild(20, 20, image.Rect(2, 2, 18, 18))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	if _, err := LiesQuelleMit(p, hex.EncodeToString(sum[:])); err != nil {
		t.Fatalf("richtige Summe abgewiesen: %v", err)
	}
	_, err := LiesQuelleMit(p, strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("falsche Summe nicht gemeldet: %v", err)
	}
}

func TestQuelleSummeIstEinHexWert(t *testing.T) {
	if len(QuelleSHA256) != 64 {
		t.Fatal("QuelleSHA256 muss eine SHA-256-Summe sein")
	}
	if _, err := hex.DecodeString(QuelleSHA256); err != nil {
		t.Fatal(err)
	}
}

// Das Erzeugnis im Repo ist genau das, was der Erzeuger aus dem Markenzeichen macht (nur mit der Quelle zur Hand;
// JNPT_ICON_QUELLE zeigt auf Icon_Farbe2500px.png im Kern-Repo, JNPT_ICON_SYSO auf die eingecheckte .syso).
func TestEingechecktesSysoEntsprichtDerQuelle(t *testing.T) {
	quelle, syso := os.Getenv("JNPT_ICON_QUELLE"), os.Getenv("JNPT_ICON_SYSO")
	if quelle == "" || syso == "" {
		t.Skip("JNPT_ICON_QUELLE und JNPT_ICON_SYSO nicht gesetzt (Quelle liegt im Kern-Repo)")
	}
	img, err := LiesQuelle(quelle)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(syso)
	if err != nil {
		t.Fatal(err)
	}
	cropped, err := Zuschneiden(img)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Objekt(cropped)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("eingechecktes .syso weicht vom Erzeugnis ab")
	}
}

// Das Setup bekommt zum Zeichen ein Manifest: ohne Erhöhung, Common Controls 6, DPI je Monitor (#2136).
func TestSetupObjektTraegtSymbolUndManifest(t *testing.T) {
	img := testBild(300, 300, image.Rect(10, 10, 290, 290))
	a, err := SetupObjekt(img)
	if err != nil {
		t.Fatal(err)
	}
	b, err := SetupObjekt(img)
	if err != nil || !bytes.Equal(a, b) {
		t.Fatal("nicht deterministisch", err)
	}
	for _, teil := range []string{`level="asInvoker"`, `uiAccess="false"`, `Microsoft.Windows.Common-Controls`, `permonitorv2`, "\x89PNG"} {
		if !bytes.Contains(a, []byte(teil)) {
			t.Errorf("fehlt: %q", teil)
		}
	}
	ohne, err := Objekt(img)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ohne, []byte("asInvoker")) {
		t.Error("die Ressource der beiden EXE bekam ein Manifest")
	}
}
