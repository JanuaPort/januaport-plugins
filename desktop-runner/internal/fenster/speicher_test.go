package fenster

import (
	"strings"
	"testing"
)

func probeSpeicher() Speicher {
	return Speicher{"index.html": []byte("<!doctype html>"), "app.js": []byte("1"), "app.css": []byte("a{}"), "geheim.txt": []byte("x")}
}

// #2136 Schritt 0: Die Oberfläche kommt nur aus dem Speicher. Ausgeliefert wird genau die exakte Adresse einer
// eingebetteten Datei mit bekanntem Typ, sonst nichts.
func TestSpeicherAntwortNurExakteAdressen(t *testing.T) {
	s := probeSpeicher()
	const base = "https://" + SpeicherHost + "/"
	for name, typ := range map[string]string{"index.html": "text/html; charset=utf-8", "app.js": "text/javascript; charset=utf-8", "app.css": "text/css; charset=utf-8"} {
		body, got, ok := s.Antwort(base + name)
		if !ok || got != typ || string(body) != string(s[name]) {
			t.Errorf("%s: ok=%v typ=%q", name, ok, got)
		}
	}
	for _, raw := range []string{
		"", base, base + "geheim.txt", base + "fehlt.js", base + "index.html?x=1", base + "index.html#a", base + "INDEX.html",
		base + "./index.html", base + "a/../index.html", base + "%69ndex.html", base + "index.html/", base + "index.html\n",
		"http://" + SpeicherHost + "/index.html", "https://" + SpeicherHost + ":443/index.html", "https://u@" + SpeicherHost + "/index.html",
		"https://" + SpeicherHost + ".evil.example/index.html", "https://evil.example/index.html", "https://app-demo-pc.jnpt.invalid/index.html",
		"HTTPS://" + SpeicherHost + "/index.html", "file:///C:/index.html", "data:text/html,x", "about:blank",
	} {
		if _, _, ok := s.Antwort(raw); ok {
			t.Errorf("ausgeliefert: %q", raw)
		}
	}
}

// Navigiert wird nur auf die eine Seite, und nur sie darf Nachrichten schicken.
func TestSpeicherNavigationUndQuelle(t *testing.T) {
	start := SpeicherStartURL()
	if start != "https://"+SpeicherHost+"/index.html" || !SpeicherSeite(start) {
		t.Fatalf("Start %q", start)
	}
	for _, raw := range []string{"", "about:blank", start + "?x", start + "#x", "https://" + SpeicherHost + "/", "https://" + SpeicherHost + "/app.js",
		"https://" + SpeicherHost + "/andere.html", "https://app-demo-pc.jnpt.invalid/index.html", "https://evil.example/index.html"} {
		if SpeicherSeite(raw) {
			t.Errorf("zugelassen: %q", raw)
		}
	}
}

// Der Host der Oberfläche kann mit keinem App-Host zusammenfallen.
func TestSpeicherHostKollidiertMitKeinerApp(t *testing.T) {
	if strings.HasPrefix(SpeicherHost, "app-") || !strings.HasSuffix(SpeicherHost, ".invalid") {
		t.Fatalf("Host %q", SpeicherHost)
	}
}

func TestSpeicherKopfzeilen(t *testing.T) {
	h := SpeicherKopfzeilen("text/html; charset=utf-8")
	for _, want := range []string{"Content-Type: text/html; charset=utf-8", "Content-Security-Policy: " + CSP + "; frame-ancestors 'none'", "Cache-Control: no-store", "X-Content-Type-Options: nosniff"} {
		if !strings.Contains(h, want) {
			t.Errorf("fehlt %q in %q", want, h)
		}
	}
}
