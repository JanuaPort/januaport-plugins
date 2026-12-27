package apphost

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func openaiValue() string { return "sk-" + body48 }

func rejectedPackage(t *testing.T, files ...fileSpec) ([]byte, string) {
	t.Helper()
	return bundle(t, "a", files)
}

func TestLoadPackageRejectionIsTypedAndCarriesNoValue(t *testing.T) {
	value := openaiValue()
	big := strings.Repeat("x", (4<<20)+1)
	for _, tc := range []struct {
		name       string
		files      []fileSpec
		file, rule string
	}{
		{"Geheimnis in index.html", []fileSpec{{"index.html", "k=" + value, ""}}, "index.html", "openai"},
		{"A5: Geheimnis in jnpt.app.json", []fileSpec{{"index.html", "ok", ""}, {"jnpt.app.json", `{"k":"` + value + `"}`, ""}}, "jnpt.app.json", "openai"},
		{"Geheimnis in .map", []fileSpec{{"index.html", "ok", ""}, {"main.js.map", `{"x":"` + value + `"}`, ""}}, "main.js.map", "openai"},
		{"Geheimnis in .json", []fileSpec{{"index.html", "ok", ""}, {"data.json", `["` + value + `"]`, ""}}, "data.json", "openai"},
		{"jnpt-Regel", []fileSpec{{"index.html", "ok", ""}, {"c.txt", "t=" + join("jn", "ptapp_", body43), ""}}, "c.txt", "jnpt"},
		{"PEM", []fileSpec{{"index.html", join("-----BEGIN ", "PRIVATE KEY-----"), ""}}, "index.html", "pem_key"},
		{"aktives Markup", []fileSpec{{"index.html", "<script>x()</script>", ""}}, "index.html", "active_markup"},
		{"unbekannter Typ", []fileSpec{{"index.html", "ok", ""}, {"a.exe", "x", ""}}, "a.exe", "mime"},
		{"Modus", []fileSpec{{"index.html", "x", "100755"}}, "index.html", "mode"},
		{"zu groß", []fileSpec{{"index.html", big, ""}}, "index.html", "bytes"},
		{"index.html fehlt", []fileSpec{{"main.js", "ok", ""}}, "index.html", "required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, commit := rejectedPackage(t, tc.files...)
			_, err := loadPackage(b, commit, "a")
			var rej *RejectedError
			if !errors.As(err, &rej) {
				t.Fatalf("kein *RejectedError: %v", err)
			}
			if rej.Datei != tc.file || rej.Regel != tc.rule {
				t.Fatalf("Datei=%q Regel=%q, erwartet %q/%q", rej.Datei, rej.Regel, tc.file, tc.rule)
			}
			for _, leak := range []string{value, body48, body43} {
				if strings.Contains(err.Error(), leak) {
					t.Fatalf("Fehlertext enthält den Wert: %q", err.Error())
				}
			}
		})
	}
}

func TestLoadPackageIntegrityFailureIsNotAContentRejection(t *testing.T) {
	b, commit := rejectedPackage(t, fileSpec{"index.html", "<h1>app</h1>", ""})
	tampered := strings.Replace(string(b), "<h1>app</h1>", "<h1>bad</h1>", 1)
	_, err := loadPackage([]byte(tampered), commit, "a")
	var rej *RejectedError
	if err == nil || errors.As(err, &rej) {
		t.Fatalf("Integritätsfehler muss ein anderer Fehler sein: %v", err)
	}
	_, err = loadPackage(b, commit, "b") // fremder App-Pfad
	if err == nil || errors.As(err, &rej) {
		t.Fatalf("fremder Pfad muss ein anderer Fehler sein: %v", err)
	}
}

func (f *fixture) publish(t *testing.T, files ...fileSpec) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data, f.commit = bundle(t, "a", files)
	return f.commit
}

func (f *fixture) cycle(t *testing.T) *bodyResult {
	t.Helper()
	f.now = f.now.Add(5 * time.Second)
	r := f.get("/")
	return &bodyResult{status: r.StatusCode, body: contents(t, r)}
}

type bodyResult struct {
	status int
	body   string
}

func rejectedLines(f *fixture) []string {
	var out []string
	for _, l := range strings.Split(f.logs.String(), "\n") {
		if strings.Contains(l, "app_package_rejected") {
			out = append(out, l)
		}
	}
	return out
}

func TestContentRejectionKeepsServingOldVersionAndRetries(t *testing.T) {
	f := setup(t)
	oldCommit := f.commit
	if r := f.get("/"); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	newCommit := f.publish(t, fileSpec{"index.html", "<h1>neu</h1>", ""}, fileSpec{"jnpt.app.json", `{"k":"` + openaiValue() + `"}`, ""})
	before := f.packages
	for i := 0; i < 3; i++ {
		got := f.cycle(t)
		if got.status != 200 || !strings.Contains(got.body, "<h1>app</h1>") {
			t.Fatalf("Durchlauf %d: %d %q, erwartet die alte Version", i, got.status, got.body)
		}
	}
	if f.packages-before != 3 {
		t.Fatalf("%d Abrufe in 3 Durchläufen, jeder Abruf versucht es erneut", f.packages-before)
	}
	// Behoben: Die nächste gute Version löst die alte ab.
	f.publish(t, fileSpec{"index.html", "<h1>fixed</h1>", ""})
	if got := f.cycle(t); got.status != 200 || !strings.Contains(got.body, "<h1>fixed</h1>") {
		t.Fatalf("nach der Korrektur: %d %q", got.status, got.body)
	}
	lines := rejectedLines(f)
	if len(lines) != 1 {
		t.Fatalf("%d Logzeilen, erwartet genau 1 (gedrosselt): %v", len(lines), lines)
	}
	for _, want := range []string{"app=a", "file=jnpt.app.json", "rule=openai", "serving=" + oldCommit, "wanted=" + newCommit} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("Logzeile ohne %q: %s", want, lines[0])
		}
	}
}

// Ein zu großes Paket wird nicht ganz gelesen und nicht geprüft: Der Dienst hat 256 MB (JanuaPort/januaport#2245).
func TestOversizedPackageKeepsServingOldVersion(t *testing.T) {
	f := setup(t)
	oldCommit := f.commit
	requireStatus(t, f.get("/"), 200)
	newCommit := f.publish(t, fileSpec{"index.html", "<h1>neu</h1>", ""}, fileSpec{"gross.txt", strings.Repeat("x", 32<<20), ""})
	got := f.cycle(t)
	if got.status != 200 || !strings.Contains(got.body, "<h1>app</h1>") {
		t.Fatalf("%d %q, erwartet die alte Version", got.status, got.body)
	}
	lines := rejectedLines(f)
	if len(lines) != 1 {
		t.Fatalf("Logzeilen: %v", lines)
	}
	for _, want := range []string{"rule=package_bytes", "serving=" + oldCommit, "wanted=" + newCommit} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("Logzeile ohne %q: %s", want, lines[0])
		}
	}
}

func TestOversizedPackageWithoutOldVersionStays503(t *testing.T) {
	f := setup(t, fileSpec{"index.html", "x", ""}, fileSpec{"gross.txt", strings.Repeat("x", 32<<20), ""})
	if got := f.cycle(t); got.status != 503 {
		t.Fatalf("Status %d, erwartet 503", got.status)
	}
	if lines := rejectedLines(f); len(lines) != 1 || !strings.Contains(lines[0], "rule=package_bytes") {
		t.Fatalf("Logzeilen: %v", lines)
	}
}

// Genau an der Grenze liest der Dienst noch, ein Byte darüber nicht mehr. Der Inhalt ist
// kein gültiges Paket, deshalb trennt die Logzeile die beiden Fälle.
func TestPackageLimitIsExact(t *testing.T) {
	for _, tc := range []struct {
		size int
		log  string
	}{{20 << 20, "app_package_integrity"}, {20<<20 + 1, "app_package_rejected"}} {
		f := setup(t)
		f.mu.Lock()
		f.data, f.commit = make([]byte, tc.size), strings.Repeat("f", 64)
		f.mu.Unlock()
		f.cycle(t)
		if !strings.Contains(f.logs.String(), tc.log) {
			t.Errorf("%d Byte: %s fehlt im Log", tc.size, tc.log)
		}
	}
}

func TestRejectionLogNeverContainsTheValue(t *testing.T) {
	f := setup(t)
	f.publish(t, fileSpec{"index.html", "x=" + openaiValue() + "\n", ""})
	f.cycle(t)
	logs := f.logs.String()
	if !strings.Contains(logs, "app_package_rejected") {
		t.Fatal("keine Logzeile")
	}
	for _, leak := range []string{openaiValue(), body48, body48[:12]} {
		if strings.Contains(logs, leak) {
			t.Fatalf("Wert im Log: %q", leak)
		}
	}
}

func TestRejectionWithoutOldVersionStays503(t *testing.T) {
	f := setup(t, fileSpec{"index.html", "k=" + openaiValue(), ""})
	if got := f.cycle(t); got.status != 503 {
		t.Fatalf("Status %d, erwartet 503", got.status)
	}
	lines := rejectedLines(f)
	if len(lines) != 1 || !strings.Contains(lines[0], "rule=openai") || !strings.Contains(lines[0], "file=index.html") {
		t.Fatalf("Logzeilen: %v", lines)
	}
}

func TestIntegrityAndFetchErrorsNeverServeOldVersion(t *testing.T) {
	for name, mutate := range map[string]func(f *fixture, t *testing.T){
		"Hash verändert": func(f *fixture, _ *testing.T) {
			f.data = []byte(strings.Replace(string(f.data), "<h1>app</h1>", "<h1>bad</h1>", 1))
			f.commit = strings.Repeat("f", 64)
		},
		"fremder App-Pfad": func(f *fixture, t *testing.T) { f.data, f.commit = bundle(t, "b", []fileSpec{{"index.html", "x", ""}}) },
		"Status 500":       func(f *fixture, _ *testing.T) { f.status = 500 },
		"Status 403":       func(f *fixture, _ *testing.T) { f.status = 403 },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			if r := f.get("/"); r.StatusCode != 200 {
				t.Fatal(r.StatusCode)
			}
			mutate(f, t)
			if got := f.cycle(t); got.status != 503 {
				t.Fatalf("Status %d, erwartet 503", got.status)
			}
			if len(rejectedLines(f)) != 0 {
				t.Fatal("Integritäts- oder Abruffehler ist keine inhaltliche Abweisung")
			}
		})
	}
}

func TestStoppedAppNeverGetsTheOldVersion(t *testing.T) {
	f := setup(t)
	if r := f.get("/"); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	f.status = 404
	if got := f.cycle(t); got.status != 404 {
		t.Fatalf("Status %d, erwartet 404", got.status)
	}
	// App kehrt mit abgewiesenem Paket zurück: die alte Version ist nach dem 404 weg.
	f.status = 200
	f.publish(t, fileSpec{"index.html", "k=" + openaiValue(), ""})
	if got := f.cycle(t); got.status != 503 || strings.Contains(got.body, "<h1>app</h1>") {
		t.Fatalf("nach 404 und Abweisung: %d %q", got.status, got.body)
	}
}

func TestRejectionLogIsThrottledPerAppAndCommit(t *testing.T) {
	f := setup(t)
	if _, code := f.h.packageFor(context.Background(), "a", f.key); code != 200 {
		t.Fatal(code)
	}
	first := f.publish(t, fileSpec{"index.html", "k=" + openaiValue(), ""})
	pull := func() {
		f.now = f.now.Add(5 * time.Second)
		if _, code := f.h.packageFor(context.Background(), "a", f.key); code != 200 {
			t.Fatalf("Status %d, alte Version erwartet", code)
		}
	}
	for i := 0; i < 10; i++ {
		pull()
	}
	if n := len(rejectedLines(f)); n != 1 {
		t.Fatalf("%d Zeilen nach 10 Abrufen desselben Commits, erwartet 1", n)
	}
	second := f.publish(t, fileSpec{"index.html", "k2=" + openaiValue(), ""})
	pull()
	pull()
	lines := rejectedLines(f)
	if len(lines) != 2 || !strings.Contains(lines[1], "wanted="+second) || strings.Contains(lines[1], first) {
		t.Fatalf("neuer Commit muss genau einmal mehr loggen: %v", lines)
	}
	f.now = f.now.Add(rejectLogWindow)
	pull()
	pull()
	if n := len(rejectedLines(f)); n != 3 {
		t.Fatalf("%d Zeilen nach Ablauf des Zeitfensters, erwartet 3", n)
	}
}
