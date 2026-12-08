package panel

import (
	"go/ast"
	"strconv"
	"testing"
)

// Das Infobereich-Symbol behält seine Zustandsfarben (#1654, PO-Entscheid): grün, gelb, rot, violett und orange tragen
// Bedeutung. Es kommt aus Pixeldaten (CreateIcon), nie aus der Ressource der Exe und nie aus einer Klassen-Ikone;
// die Marken-Ressource gilt Explorer, Taskleiste und Startmenü.
func TestInfobereichSymbolBleibtZustandsfarbe(t *testing.T) {
	files := parseBedienfeld(t)
	verboten := []string{"LoadIconW", "LoadIconA", "LoadImageW", "LoadImageA", "ExtractIconW", "ExtractIconExW", "PrivateExtractIconsW",
		"CreateIconFromResource", "CreateIconFromResourceEx", "ExtractAssociatedIconW", "SHGetFileInfoW", "LoadIconMetric", "LoadIconWithScaleDown"}
	for _, f := range files {
		for _, bad := range verboten {
			if mentions(f.file, bad) {
				t.Errorf("%s lädt ein Symbol aus Ressource (%s); das Infobereich-Symbol bleibt zustandsfarben", f.name, bad)
			}
		}
	}
	// Die Fensterklasse trägt kein Symbol (sonst zeigte die Taskleiste/Alt-Tab-Ansicht eine Klassen-Ikone des Tray-Prozesses).
	// Das Feld Icon der NOTIFYICONDATA (das Infobereich-Symbol selbst) ist davon nicht betroffen.
	for _, f := range files {
		ast.Inspect(f.file, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if id, ok := cl.Type.(*ast.Ident); !ok || id.Name != "windowClass" {
				return true
			}
			for _, e := range cl.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if k, ok := kv.Key.(*ast.Ident); ok && (k.Name == "Icon" || k.Name == "SmallIcon") {
						t.Errorf("%s setzt %s in der Fensterklasse; das Bedienfeld setzt kein Klassensymbol", f.name, k.Name)
					}
				}
			}
			return true
		})
	}
	// Alle fünf Zustandsfarben stehen als Pixel-Symbole (makeIcon) in main.
	want := map[string]bool{"green": false, "yellow": false, "red": false, "purple": false, "orange": false}
	mk := findFunc(files, "main_windows.go", "makeIcon")
	if mk == nil || !mentions(mk, "createIcon") {
		t.Fatal("makeIcon erzeugt das Symbol nicht mehr aus Pixeldaten (CreateIcon)")
	}
	for _, f := range files {
		if f.name != "main_windows.go" {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			if cl, ok := n.(*ast.CompositeLit); ok {
				if mt, ok := cl.Type.(*ast.MapType); ok {
					if id, ok := mt.Key.(*ast.Ident); ok && id.Name == "string" {
						for _, e := range cl.Elts {
							if kv, ok := e.(*ast.KeyValueExpr); ok {
								if b, ok := kv.Key.(*ast.BasicLit); ok {
									s, _ := strconv.Unquote(b.Value)
									if _, known := want[s]; known {
										want[s] = true
									}
								}
							}
						}
					}
				}
			}
			return true
		})
	}
	for color, ok := range want {
		if !ok {
			t.Errorf("Zustandsfarbe %s fehlt im Bedienfeld", color)
		}
	}
}
