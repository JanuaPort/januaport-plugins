//go:build windows

package fensterio

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// #1725: Auf bigboy (Läufer 0.6.2) öffnete eine PC-App im selben Bedienfeld-Prozess nur einmal; jedes weitere Öffnen
// endete nach der Startfrist mit „kann nicht angezeigt werden (WebView2)“, erst ein Neustart des Bedienfelds half.
// Die übrigen Sonden öffnen jedes Fenster mit einem frischen Benutzerdatenordner und sahen das nie. Diese Sonde öffnet
// dieselbe App dreimal nacheinander im selben Prozess mit demselben Benutzerdatenordner, wie das Bedienfeld es tut.
func TestWindowsWebViewZweitesOeffnenGleichesProfil(t *testing.T) {
	b := newProbeBed(t)
	b.run(t, 3*probeFrist, func(t *testing.T) {
		dataRoot, err := os.MkdirTemp("", "probe-")
		if err != nil {
			t.Fatal(err)
		}
		b.closers = append(b.closers, func() { removeWhenFree(t, dataRoot) })
		udd := filepath.Join(dataRoot, "webview", "probe")
		dir := t.TempDir()
		for name, body := range map[string]string{
			"index.html": probePage(`<script src="probe.js"></script>`, ""),
			"probe.js":   probeJS,
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= 3; i++ {
			b.gw.reset()
			host, err := NewHost(HostConfig{App: "probe", Gateway: b.gw, Lokal: probeLokal{}, Wake: func() {}})
			if err != nil {
				t.Fatal(err)
			}
			o := &Opened{Name: "probe", Dir: dir, UserDataDir: udd, TestDevice: true, Host: host}
			start := time.Now()
			s, err := NewSurface(o, SurfaceConfig{Probe: func(ev, detail string) { t.Logf("Öffnen %d: %s %s", i, ev, detail) }})
			if err != nil {
				var se *StepError
				step := "?"
				if errors.As(err, &se) {
					step = se.Step
				}
				t.Fatalf("Öffnen %d mit demselben Profil scheitert im Schritt %q nach %v: %v", i, step, time.Since(start).Round(time.Millisecond), err)
			}
			t.Logf("Öffnen %d: Fenster nach %v", i, time.Since(start).Round(time.Millisecond))
			forceForeground(t, s.hwnd)
			if !pump(t, s, 20*time.Second, func() bool { return b.gw.has("js_ok") }) {
				s.Close()
				t.Fatalf("Öffnen %d: die Seite meldet sich nicht", i)
			}
			s.Close()
			if !pump(t, nil, 10*time.Second, func() bool { return openSurfaces() == 0 }) {
				t.Fatalf("Öffnen %d: das Fenster schließt nicht", i)
			}
		}
	})
}
