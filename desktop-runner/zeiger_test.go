package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// JanuaPort/januaport#2157: Zeiger, die als uintptr an Windows gehen, bleiben während des Aufrufs am Ort. Go sichert
// das nur, wenn die Umwandlung direkt in der Argumentliste eines Aufrufs mit //go:uintptrescapes steht (oder bei
// syscall). Der Wächter liest die Quellen der Windows-Dateien und läuft deshalb auch unter Linux.

// zeigerAusnahmen: "datei: aufgerufene Funktion" -> Begründung, warum die Regel dort nicht gebraucht wird.
var zeigerAusnahmen = map[string]string{}

type quellen struct {
	fset    *token.FileSet
	dateien map[string]*ast.File // Pfad -> Datei
	procs   map[string]bool      // Ordner/Name einer Variablen aus NewProc (LazyProc, Proc)
	// huellen: Ordner/Name einer eigenen Funktion -> trägt die Direktive; Methoden stehen als Ordner/.Name, und eine
	// einzige ohne Direktive zählt für alle gleichnamigen.
	huellen map[string]bool
}

func TestWindowsZeigerBleibenAmOrt(t *testing.T) {
	q := windowsQuellen(t, ".")
	umwandlungen, syscallHuellen := 0, 0
	for pfad, datei := range q.dateien {
		ordner := filepath.Dir(pfad)
		for _, d := range datei.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if ok && uintptrParameter(fn) && ruftSyscallN(fn) {
				syscallHuellen++
				if !direktive(fn) {
					t.Errorf("%s: %s ruft syscall.SyscallN ohne //go:uintptrescapes", q.fset.Position(fn.Pos()), fn.Name.Name)
				}
			}
		}
		var eltern []ast.Node
		ast.Inspect(datei, func(n ast.Node) bool {
			if n == nil {
				eltern = eltern[:len(eltern)-1]
				return true
			}
			if adresseAlsUintptr(n) {
				umwandlungen++
				ziel, erlaubt := "keinem Aufruf", false
				if aufruf, ok := eltern[len(eltern)-1].(*ast.CallExpr); ok {
					ziel, erlaubt = q.aufgerufen(aufruf), q.haelt(ordner, aufruf)
				}
				if !erlaubt && zeigerAusnahmen[filepath.ToSlash(pfad)+": "+ziel] == "" {
					t.Errorf("%s: uintptr(unsafe.Pointer(&…)) geht an %s, das den Zeiger nicht am Ort hält",
						q.fset.Position(n.Pos()), ziel)
				}
			}
			eltern = append(eltern, n)
			return true
		})
	}
	// Ohne Fundstellen prüfte der Wächter nichts.
	if umwandlungen < 20 || syscallHuellen < 3 {
		t.Fatal("zu wenig gefunden", umwandlungen, syscallHuellen)
	}
}

func windowsQuellen(t *testing.T, wurzel string) quellen {
	t.Helper()
	q := quellen{fset: token.NewFileSet(), dateien: map[string]*ast.File{}, procs: map[string]bool{}, huellen: map[string]bool{}}
	err := filepath.WalkDir(wurzel, func(pfad string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && pfad != wurzel && versteckt(d.Name()) {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(pfad, "_windows.go") {
			return err
		}
		datei, err := parser.ParseFile(q.fset, pfad, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		q.dateien[pfad] = datei
		ordner := filepath.Dir(pfad)
		ast.Inspect(datei, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				name := x.Name.Name
				if x.Recv != nil {
					name = "." + name
				}
				alt, da := q.huellen[ordner+"/"+name]
				q.huellen[ordner+"/"+name] = direktive(x) && (!da || alt)
			case *ast.ValueSpec:
				for i, wert := range x.Values {
					if i < len(x.Names) && istNewProc(wert) {
						q.procs[ordner+"/"+x.Names[i].Name] = true
					}
				}
			case *ast.AssignStmt:
				for i, wert := range x.Rhs {
					if name, ok := x.Lhs[i].(*ast.Ident); ok && istNewProc(wert) {
						q.procs[ordner+"/"+name.Name] = true
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// haelt sagt, ob der Aufruf seine Zeiger-Argumente am Ort hält: syscall.SyscallN, .Call eines NewProc oder eine eigene
// Funktion oder Methode mit der Direktive.
func (q quellen) haelt(ordner string, aufruf *ast.CallExpr) bool {
	switch f := aufruf.Fun.(type) {
	case *ast.Ident:
		return q.huellen[ordner+"/"+f.Name]
	case *ast.SelectorExpr:
		if istSelektor(f, "syscall", "SyscallN") {
			return true
		}
		if x, ok := f.X.(*ast.Ident); ok && f.Sel.Name == "Call" && q.procs[ordner+"/"+x.Name] {
			return true
		}
		if f.Sel.Name == "Call" && istNewProc(f.X) {
			return true
		}
		return q.huellen[ordner+"/."+f.Sel.Name]
	}
	return false
}

func (q quellen) aufgerufen(aufruf *ast.CallExpr) string {
	switch f := aufruf.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok {
			return x.Name + "." + f.Sel.Name
		}
		return f.Sel.Name
	}
	return "einem Ausdruck"
}

func istSelektor(e ast.Expr, paket, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != name {
		return false
	}
	x, ok := s.X.(*ast.Ident)
	return ok && x.Name == paket
}

func istNewProc(e ast.Expr) bool {
	aufruf, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	s, ok := aufruf.Fun.(*ast.SelectorExpr)
	return ok && s.Sel.Name == "NewProc"
}

// adresseAlsUintptr erkennt uintptr(unsafe.Pointer(&x)).
func adresseAlsUintptr(n ast.Node) bool {
	aussen, ok := n.(*ast.CallExpr)
	if !ok || len(aussen.Args) != 1 {
		return false
	}
	if id, ok := aussen.Fun.(*ast.Ident); !ok || id.Name != "uintptr" {
		return false
	}
	innen, ok := aussen.Args[0].(*ast.CallExpr)
	if !ok || len(innen.Args) != 1 || !istSelektor(innen.Fun, "unsafe", "Pointer") {
		return false
	}
	u, ok := innen.Args[0].(*ast.UnaryExpr)
	return ok && u.Op == token.AND
}

func uintptrParameter(fn *ast.FuncDecl) bool {
	for _, p := range fn.Type.Params.List {
		typ := p.Type
		if e, ok := typ.(*ast.Ellipsis); ok {
			typ = e.Elt
		}
		if id, ok := typ.(*ast.Ident); ok && id.Name == "uintptr" {
			return true
		}
	}
	return false
}

func ruftSyscallN(fn *ast.FuncDecl) bool {
	gefunden := false
	ast.Inspect(fn, func(n ast.Node) bool {
		if aufruf, ok := n.(*ast.CallExpr); ok && istSelektor(aufruf.Fun, "syscall", "SyscallN") {
			gefunden = true
		}
		return true
	})
	return gefunden
}

func direktive(fn *ast.FuncDecl) bool {
	if fn.Doc != nil {
		for _, c := range fn.Doc.List {
			if c.Text == "//go:uintptrescapes" {
				return true
			}
		}
	}
	return false
}

// Wie „./...“: Ordner mit „.“ oder „_“ am Anfang gehören nicht zum Quellbaum. Tests legen dort Wegwerfordner an und
// löschen sie, während dieser Wächter liest. Importiert baut Go sie aber mit; das verbietet der Wächter darunter.
func TestWaechterUeberspringtVersteckteOrdner(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"a/x_windows.go", ".probe/y_windows.go", "a/.jnpt-l6-1/z_windows.go", "_alt/w_windows.go"} {
		pfad := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pfad, []byte("package p\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if q := windowsQuellen(t, root); len(q.dateien) != 1 {
		t.Fatal("gelesen", len(q.dateien))
	}
}

func TestKeinImportAusVerstecktenOrdnern(t *testing.T) {
	funde, dateien := versteckteImporte(t, ".")
	if dateien < 100 {
		t.Fatal("zu wenig gelesen", dateien)
	}
	for _, f := range funde {
		t.Error(f, "liegt in einem Ordner, den TestWindowsZeigerBleibenAmOrt nicht liest")
	}
}

func TestWaechterFindetImportAusVerstecktenOrdnern(t *testing.T) {
	root := t.TempDir()
	quelle := "package p\n\nimport (\n\t_ \"fmt\"\n\t_ \"m/internal/_a\"\n\t_ \"m/.b/c\"\n\t_ \"m/a_b.c\"\n)\n"
	if err := os.WriteFile(filepath.Join(root, "x.go"), []byte(quelle), 0o600); err != nil {
		t.Fatal(err)
	}
	if funde, _ := versteckteImporte(t, root); len(funde) != 2 {
		t.Fatal(funde)
	}
}

// versteckteImporte nennt jeden Import mit einem Glied, das mit „.“ oder „_“ beginnt, und die Zahl gelesener Dateien.
func versteckteImporte(t *testing.T, wurzel string) (funde []string, dateien int) {
	t.Helper()
	err := filepath.WalkDir(wurzel, func(pfad string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && pfad != wurzel && versteckt(d.Name()) {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(pfad, ".go") {
			return err
		}
		datei, err := parser.ParseFile(token.NewFileSet(), pfad, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		dateien++
		for _, i := range datei.Imports {
			ziel, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(strings.Split(ziel, "/"), versteckt) {
				funde = append(funde, pfad+": "+ziel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return funde, dateien
}

func versteckt(name string) bool { return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") }
