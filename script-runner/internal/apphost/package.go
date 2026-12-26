package apphost

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode"

	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
	"golang.org/x/net/html"
)

type asset struct {
	data []byte
	mime string
}

var mimeTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".svg": "image/svg+xml", ".json": "application/json", ".map": "application/json",
	".txt": "text/plain; charset=utf-8", ".webmanifest": "application/manifest+json",
}

// maxPackageBytes reicht für 4 MiB Inhalt, 4 MiB Ordnerlisten der App und die Listen auf
// dem Weg dorthin. Mehr würde die Prüfung im Behälter mit 256 MB nicht tragen (JanuaPort/januaport#2245).
const maxPackageBytes = 20 << 20

func loadPackage(b []byte, commit, app string) (map[string]asset, error) {
	objects, err := gitobjects.Objects(b, commit, "apps/"+app) // Objects calls Verify before exposing bytes.
	if err != nil {
		return nil, fmt.Errorf("package: integrity")
	}
	first, _, _ := strings.Cut(string(objects[commit].Data), "\n")
	root := strings.TrimPrefix(first, "tree ")
	files := map[string]asset{}
	total, count := 0, 0
	var walk func(string, []string, string) error
	walk = func(id string, remaining []string, prefix string) error {
		data := objects[id].Data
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
				return &RejectedError{file, "mode"}
			}
			content := objects[child].Data
			total += len(content)
			count++
			if total > 4<<20 {
				return &RejectedError{file, "bytes"}
			}
			if count > 1000 {
				return &RejectedError{file, "files"}
			}
			mime, ok := mimeTypes[path.Ext(file)]
			if !ok {
				return &RejectedError{file, "mime"}
			}
			// Vor dem Ausschluss von jnpt.app.json: auch diese Datei wird geprüft (SEC A5).
			if rule, found := scanSecret(content); found {
				return &RejectedError{file, rule}
			}
			if path.Ext(file) == ".html" || path.Ext(file) == ".svg" {
				if !safeMarkup(content) {
					return &RejectedError{file, "active_markup"}
				}
			}
			if path.Base(file) != "jnpt.app.json" {
				files[file] = asset{content, mime}
			}
		}
		return nil
	}
	if err := walk(root, []string{"apps", app}, ""); err != nil {
		return nil, err
	}
	if _, ok := files["index.html"]; !ok {
		return nil, &RejectedError{"index.html", "required"}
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
