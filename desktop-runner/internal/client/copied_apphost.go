// Kopie aus script-runner/internal/apphost/package.go (JanuaPort/januaport#1048 K6b-1): MIME-Liste,
// Markup und Geheimnisregeln (secretrules.go, #1942 SEC R1) sind wortgleich.
// loadAppPackage ist die Anpassung von loadPackage
// an die Läufer-Pakete (Vertrag 5, decodePackage statt gitobjects.Objects, rohe Bytes statt Assets) und nimmt zusätzlich
// PNG/JPEG mit Inhaltsprüfung an (appBild, #1726); die MIME-Liste selbst bleibt unverändert.
// Die CSP der apphost (HTTP-Header) wird nicht übernommen; stattdessen setzt der Läufer nach der
// Paketprüfung das Meta-Literal fenster.CSP als erstes Element in jedes <head> (appload.go).
// Wächter: TestCopiedApphostFunctions.
package client

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

var mimeTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".svg": "image/svg+xml", ".json": "application/json", ".map": "application/json",
	".txt": "text/plain; charset=utf-8", ".webmanifest": "application/manifest+json",
}

// lead verlangt vor einem Schlüsselpräfix eine Wortgrenze, damit `mask-image`,
// `task-list` oder `desk-top` nicht über ihr `sk-` treffen. `-` und `_` zählen zum Wort.
const lead = `(?m)(?:^|[^A-Za-z0-9_-])`

// secretRule ist eine benannte Regel. Gruppe 1 ist der Treffer ohne Grenzzeichen,
// bei needsMix ist Gruppe 2 der Teil nach dem festen Präfix.
// needsMix verlangt in diesem Teil mindestens eine Ziffer oder einen Großbuchstaben
// (nie im Präfix, sonst trifft `jnpt2_…` wieder, SEC R1):
// echte Schlüssel sind zufälliges Base62, Bezeichner in kebab- oder snake_case
// sind klein geschrieben (SEC A2; RE2 kennt keine Lookaheads).
type secretRule struct {
	name     string
	re       *regexp.Regexp
	needsMix bool
}

// Öffentliche, bewusst kleine Regelmenge; keine Kopie eines Gateway-Redaktors.
// Reihenfolge und Namen gelten gleich im Kern (contract/golden/app_geheimnisregeln.json).
var secretRules = []secretRule{
	{"openai", regexp.MustCompile(lead + `(sk-([A-Za-z0-9_-]{20,}))`), true},
	{"aws", regexp.MustCompile(lead + `((?:AKIA|ASIA)[A-Z0-9]{16})`), false},
	{"github", regexp.MustCompile(lead + `(gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})`), false},
	{"slack", regexp.MustCompile(lead + `(xox[abprs]-([A-Za-z0-9-]{10,}))`), true},
	{"jnpt", regexp.MustCompile(lead + `(jnpt[a-z0-9]*_([A-Za-z0-9_-]{20,}))`), true},
	{"pem_key", regexp.MustCompile(`()-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`), false},
	{"pem_cert", regexp.MustCompile(`()-----BEGIN CERTIFICATE-----`), false},
}

// scanSecret liefert den Namen der ersten Regel mit annehmbarem Treffer.
// Ein abgewiesener Kandidat verdeckt spätere Treffer nicht.
func scanSecret(content []byte) (string, bool) {
	for _, r := range secretRules {
		for _, m := range r.re.FindAllSubmatchIndex(content, -1) {
			if !r.needsMix || hasDigitOrUpper(content[m[4]:m[5]]) {
				return r.name, true
			}
		}
	}
	return "", false
}

func hasDigitOrUpper(b []byte) bool {
	for _, c := range b {
		if c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' {
			return true
		}
	}
	return false
}

// loadAppPackage verifiziert das Gitobjekt-Paket vollständig (SHA-256 bzw. SHA-1DC, Objektmenge,
// Namen) und liefert danach die Dateien des App-Baums, jede nach den apphost-Regeln geprüft.
func loadAppPackage(b []byte, app App) (map[string][]byte, error) {
	if !validAppEntry(app) || decodePackage(b, "sha256", app.Commit, app.Path) != nil {
		return nil, fmt.Errorf("package: integrity")
	}
	objects := packageObjects(b, "sha256")
	first, _, _ := strings.Cut(string(objects[app.Commit].data), "\n")
	root := strings.TrimPrefix(first, "tree ")
	files := map[string][]byte{}
	total, count := 0, 0
	var walk func(string, []string, string) error
	walk = func(id string, remaining []string, prefix string) error {
		data := objects[id].data
		for len(data) > 0 {
			n := bytes.IndexByte(data, 0)
			if n < 0 || len(data) < n+33 {
				return fmt.Errorf("package: tree")
			}
			mode, name, _ := strings.Cut(string(data[:n]), " ")
			child := hex.EncodeToString(data[n+1 : n+33])
			data = data[n+33:]
			if len(remaining) > 0 {
				if name == remaining[0] {
					if e := walk(child, remaining[1:], ""); e != nil {
						return e
					}
				}
				continue
			}
			file := prefix + name
			if mode == "40000" {
				if e := walk(child, nil, file+"/"); e != nil {
					return e
				}
				continue
			}
			if mode != "100644" {
				return fmt.Errorf("%s: mode", file)
			}
			content := objects[child].data
			total += len(content)
			count++
			if total > 4<<20 {
				return fmt.Errorf("%s: bytes", file)
			}
			if count > 1000 {
				return fmt.Errorf("%s: files", file)
			}
			// Läufer-Ergänzung (#1726): PNG/JPEG mit Inhaltsprüfung (appbilder.go); die MIME-Liste bleibt wortgleich.
			if bild, err := appBild(file, content); err != nil {
				return err
			} else if _, ok := mimeTypes[path.Ext(file)]; !ok && !bild {
				return fmt.Errorf("%s: mime", file)
			}
			if _, found := scanSecret(content); found {
				return fmt.Errorf("%s: secret", file)
			}
			if path.Ext(file) == ".html" || path.Ext(file) == ".svg" {
				if !safeMarkup(content) {
					return fmt.Errorf("%s: active_markup", file)
				}
			}
			if path.Ext(file) == ".html" {
				var err error
				if content, err = injectCSP(content); err != nil {
					return fmt.Errorf("%s: csp", file)
				}
			}
			// Die jnpt.app.json der Wurzel bleibt in der Rückgabe: Prepare liest daraus tasten (#1240) und legt sie
			// nie im Ordner der WebView ab. Eine tiefer liegende Datei dieses Namens wird wie bisher verworfen.
			if path.Base(file) != "jnpt.app.json" || file == "jnpt.app.json" {
				files[file] = content
			}
		}
		return nil
	}
	if err := walk(root, strings.Split(app.Path, "/"), ""); err != nil {
		return nil, err
	}
	if _, ok := files["index.html"]; !ok {
		return nil, fmt.Errorf("index.html: required")
	}
	return files, nil
}

func safeMarkup(b []byte) bool {
	z := html.NewTokenizer(bytes.NewReader(b))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return z.Err() == io.EOF
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			src := false
			for _, a := range t.Attr {
				if strings.HasPrefix(strings.ToLower(a.Key), "on") {
					return false
				}
				value := strings.Map(func(r rune) rune {
					if unicode.IsSpace(r) || unicode.IsControl(r) {
						return -1
					}
					return unicode.ToLower(r)
				}, a.Val)
				if strings.HasPrefix(value, "javascript:") {
					return false
				}
				if a.Key == "src" && strings.TrimSpace(a.Val) != "" {
					src = true
				}
			}
			if t.Data == "script" && !src {
				return false
			}
		}
	}
}
