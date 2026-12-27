// Erzeuger der Windows-Icon-Ressource für desktop-runner.exe und jnpt-bedienfeld.exe (JanuaPort/januaport#1654).
//
// Aus dem Markenzeichen (Icon_Farbe2500px.png im Kern-Repo) entsteht eine COFF-Objektdatei (.syso) mit einer
// Symbolgruppe in sieben Größen. Der Go-Linker bindet sie in jeden Windows/amd64-Bau des Pakets ein, in dessen
// Ordner sie liegt; Dateiname und Endung `_windows_amd64.syso` sorgen dafür, dass kein anderer Bau sie sieht.
// Nichts wird neu gezeichnet: Das Bild wird nur auf seine deckende Fläche zugeschnitten und verkleinert.
//
//	cd desktop-runner/tools/icon && go run . -quelle <Kern-Repo>/pitch/brand/januaport-logo/png-2500/Icon_Farbe2500px.png
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/tc-hib/winres"
)

// QuelleSHA256 pinnt die Quelle: Icon_Farbe2500px.png aus dem Markendatensatz vom 14.09.2026
// (pitch/brand/januaport-logo/png-2500, Kern-Repo). Ein anderes Bild wird nicht verarbeitet.
const QuelleSHA256 = "1d61164593067fcf83dce5696511a8ab72679073bab5e54e12ddb06cd96eefe3"

// Groessen sind die Seitenlängen der Symbolgruppe: Infobereich und kleine Listen (16, 24), Standard (32, 48),
// große Ansichten (64, 128) und die Explorer-Vorschau (256).
var Groessen = []int{16, 24, 32, 48, 64, 128, 256}

// randAnteil ist der transparente Rand um die deckende Fläche in Prozent der Kantenlänge, je Seite.
const randAnteil = 4

// LiesQuelle liest und dekodiert die Quelle und prüft vorher ihre SHA-256-Summe gegen QuelleSHA256.
func LiesQuelle(pfad string) (image.Image, error) { return LiesQuelleMit(pfad, QuelleSHA256) }

// LiesQuelleMit ist LiesQuelle mit frei gewählter Soll-Summe (für Tests).
func LiesQuelleMit(pfad, erwartet string) (image.Image, error) {
	b, err := os.ReadFile(pfad)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != erwartet {
		return nil, fmt.Errorf("sha256 der Quelle %s, erwartet %s", got, erwartet)
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

// Zuschneiden schneidet auf die deckende Fläche zu, macht das Bild quadratisch (Mitte bleibt) und lässt
// randAnteil Prozent transparenten Rand je Seite. Ohne Zuschnitt füllte das Zeichen bei 16 px nur gut zwei Drittel der Fläche.
// Liegt der Rand außerhalb des Quellbilds, wird er transparent aufgefüllt.
func Zuschneiden(img image.Image) (image.Image, error) {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				minX, maxX = min(minX, x), max(maxX, x+1)
				minY, maxY = min(minY, y), max(maxY, y+1)
			}
		}
	}
	if maxX <= minX || maxY <= minY {
		return nil, errors.New("Bild ist vollständig transparent")
	}
	w, h := maxX-minX, maxY-minY
	side := max(w, h)
	rand := side * randAnteil / 100
	total := side + 2*rand
	out := image.NewNRGBA(image.Rect(0, 0, total, total))
	// Quellpunkt (minX, minY) landet so, dass die deckende Fläche mittig sitzt.
	dx := rand + (side-w)/2
	dy := rand + (side-h)/2
	draw.Draw(out, image.Rect(dx, dy, dx+w, dy+h), img, image.Pt(minX, minY), draw.Src)
	return out, nil
}

// Objekt liefert die .syso (COFF, AMD64) mit der Symbolgruppe „APP“ in allen Größen. Die Ausgabe hängt nur von
// den Pixeln ab: kein Zeitstempel, keine Zufallswerte, feste Reihenfolge.
func Objekt(img image.Image) ([]byte, error) { return objekt(img, nil) }

// SetupObjekt ist Objekt mit dem Manifest des Setups (JanuaPort/januaport#2136): ohne Erhöhung, Common Controls 6
// für die Dialoge, DPI je Monitor wie beim Bedienfeld.
func SetupObjekt(img image.Image) ([]byte, error) {
	return objekt(img, &winres.AppManifest{
		ExecutionLevel:      winres.AsInvoker,
		UseCommonControlsV6: true,
		DPIAwareness:        winres.DPIPerMonitorV2,
		Compatibility:       winres.Win10AndAbove,
	})
}

func objekt(img image.Image, manifest *winres.AppManifest) ([]byte, error) {
	icon, err := winres.NewIconFromResizedImage(img, Groessen)
	if err != nil {
		return nil, err
	}
	rs := &winres.ResourceSet{}
	if err := rs.SetIcon(winres.Name("APP"), icon); err != nil {
		return nil, err
	}
	if manifest != nil {
		rs.SetManifest(*manifest)
	}
	var buf bytes.Buffer
	if err := rs.WriteObject(&buf, winres.ArchAMD64); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func main() {
	quelle := flag.String("quelle", "", "Pfad zu Icon_Farbe2500px.png (Kern-Repo, pitch/brand/januaport-logo/png-2500)")
	ziele := flag.String("ziele", "../..,../../cmd/bedienfeld", "Ordner der beiden Hauptpakete, kommagetrennt")
	setupZiel := flag.String("setup", "../../cmd/setup", "Ordner des Setups (Symbol und Manifest); leer lässt ihn aus")
	flag.Parse()
	if *quelle == "" {
		fmt.Fprintln(os.Stderr, "-quelle fehlt")
		os.Exit(2)
	}
	if err := erzeuge(*quelle, strings.Split(*ziele, ","), *setupZiel); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func erzeuge(quelle string, ziele []string, setupZiel string) error {
	img, err := LiesQuelle(quelle)
	if err != nil {
		return err
	}
	cropped, err := Zuschneiden(img)
	if err != nil {
		return err
	}
	obj, err := Objekt(cropped)
	if err != nil {
		return err
	}
	for _, dir := range ziele {
		if err := schreibe(dir, obj); err != nil {
			return err
		}
	}
	if setupZiel == "" {
		return nil
	}
	if obj, err = SetupObjekt(cropped); err != nil {
		return err
	}
	return schreibe(setupZiel, obj)
}

func schreibe(dir string, obj []byte) error {
	p := filepath.Join(dir, "rsrc_windows_amd64.syso")
	if err := os.WriteFile(p, obj, 0o644); err != nil {
		return err
	}
	fmt.Printf("%s (%d Bytes)\n", p, len(obj))
	return nil
}
