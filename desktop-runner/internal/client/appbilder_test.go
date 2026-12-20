package client

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var (
	pngBytes  = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	jpegBytes = []byte("\xff\xd8\xff\xe0\x00\x10JFIF")
)

func TestAppBilderHeaderName(t *testing.T) {
	if AppBilderHeader != "X-Jnpt-Desktop-App-Bilder" {
		t.Fatal("Headername ist Vertrag mit dem Kern:", AppBilderHeader)
	}
}

// Der Kern liefert PC-Apps mit Bildern nur an Läufer, die den Header senden (#1723). Der Windows-Läufer sendet ihn auf jedem
// Geräte-Request genau einmal; der Server-Läufer (Verträge 6 und 7) nie.
func TestAppBilderHeaderAufJedemGeraeteRequest(t *testing.T) {
	for _, server := range []bool{false, true} {
		t.Run(fmt.Sprint("server=", server), func(t *testing.T) {
			var mu sync.Mutex
			gesehen := map[string][]string{}
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				gesehen[r.URL.Path+" "+r.Method] = r.Header.Values(AppBilderHeader)
				mu.Unlock()
				if r.URL.Path == "/api/device/v1/jobs/claim" {
					w.WriteHeader(204)
					return
				}
				io.WriteString(w, `{}`)
			})
			if server {
				if err := a.Server("rootless"); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			a.Config(ctx)
			a.Claim(ctx)
			a.Manifest(ctx)
			mu.Lock()
			defer mu.Unlock()
			for _, pfad := range []string{"/api/device/v1/config GET", "/api/device/v1/jobs/claim POST", "/api/device/v1/manifest GET"} {
				werte, ok := gesehen[pfad]
				if !ok {
					t.Fatal("kein Request auf", pfad)
				}
				if server && len(werte) != 0 {
					t.Error("Server-Läufer sendet den Bilder-Header", pfad, werte)
				}
				if !server && (len(werte) != 1 || werte[0] != "1") {
					t.Error("Windows-Läufer ohne genau einen Bilder-Header", pfad, werte)
				}
			}
		})
	}
}

// PNG und JPEG mit passendem Inhalt liegen danach in der Ablage, bytegleich und versiegelt.
func TestAppBilderGuterFall(t *testing.T) {
	files := goodApp()
	files["bilder/a.png"] = pngBytes
	files["bilder/b.jpg"] = jpegBytes
	files["bilder/c.jpeg"] = append(append([]byte{}, jpegBytes...), 1) // eigener Inhalt: die Testfixture legt gleiche Blobs doppelt ab
	files["d.png"] = append(append([]byte{}, pngBytes...), bytes.Repeat([]byte{0}, maxAppBildBytes-len(pngBytes))...)
	store, _ := newStore(t)
	app, raw := buildApp(t, files, "")
	if err := store.Prepare(raw, app); err != nil {
		t.Fatal(err)
	}
	dir, err := store.Open(app)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bilder/a.png", "bilder/b.jpg", "bilder/c.jpeg", "d.png"} {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(got, files[name]) {
			t.Errorf("%s nicht bytegleich abgelegt: %v", name, err)
		}
	}
}

// Die Endung allein reicht nie: Inhalt und Endung müssen zusammenpassen, je Bild höchstens 512 KiB. Jede Abweichung
// weist das ganze Paket ab (wie jede andere Regel der apphost-Kopie), nichts wird abgelegt.
func TestAppBilderAbgewiesen(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		content    []byte
	}{
		{"pngMitJpegInhalt", "a.png", jpegBytes},
		{"jpgMitPngInhalt", "a.jpg", pngBytes},
		{"jpegMitPngInhalt", "a.jpeg", pngBytes},
		{"pngMitHTML", "a.png", []byte("<html><script src=x.js></script></html>")},
		{"pngMitSVG", "a.png", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>x()</script></svg>`)},
		{"pngLeer", "a.png", nil},
		{"pngNurHalbeSignatur", "a.png", pngBytes[:4]},
		{"pngZuGross", "a.png", append(append([]byte{}, pngBytes...), bytes.Repeat([]byte{0}, maxAppBildBytes-len(pngBytes)+1)...)},
		{"jpgZuGross", "a.jpg", append(append([]byte{}, jpegBytes...), bytes.Repeat([]byte{0}, maxAppBildBytes)...)},
		{"grossgeschriebeneEndung", "a.PNG", pngBytes},
		{"gif", "a.gif", []byte("GIF89a")},
		{"webp", "a.webp", []byte("RIFF\x00\x00\x00\x00WEBP")},
		{"geheimnisImBild", "a.png", append(append([]byte{}, pngBytes...), []byte(" jnptpc_"+strings.Repeat("A", 20))...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := goodApp()
			files[tc.file] = tc.content
			store, st := newStore(t)
			app, raw := buildApp(t, files, "")
			if err := store.Prepare(raw, app); err == nil {
				t.Fatal("Paket angenommen")
			}
			assertNichtsAbgelegt(t, st, app)
		})
	}
}

// Die Bildregel ist eine eigene Ergänzung des Läufers: die MIME-Liste der Kopie bleibt wortgleich mit der apphost
// (TestCopiedApphostFunctions), Bildendungen stehen nie darin.
func TestAppBilderNichtInDerKopiertenMIMEListe(t *testing.T) {
	for ext := range appBildSignaturen {
		if _, ok := mimeTypes[ext]; ok {
			t.Error("Bildendung in der kopierten MIME-Liste:", ext)
		}
	}
	if len(appBildSignaturen) != 3 {
		t.Error("Bildendungen sind genau .png, .jpg, .jpeg:", len(appBildSignaturen))
	}
}
