package panel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// #1653: Ein Tray-Menü schließt beim Klick daneben nur, wenn sein Besitzerfenster im Vordergrund ist (Microsoft-Doku
// TrackPopupMenu, Remarks). TestFokusWaechter verbot SetForegroundWindow überall; der Wächter ist verengt, nicht
// gestrichen: genau eine Deklaration des Procs, genau ein Aufruf, nur in menu, nur mit a.window, vor TrackPopupMenu,
// danach WM_NULL per PostMessage; menu hat genau einen Aufrufer (Tray-Mausklick). Dazu bleiben AllowSetForegroundWindow,
// AttachThreadInput, BringWindowToTop, SwitchToThisWindow, keybd_event und SendInput verboten, ebenso Schleife und
// ausgewerteter Rückgabewert. SetFocus, SetActiveWindow, MessageBoxW und aktivierende Dialogstile bleiben verboten
// (TestFokusWaechter).

const (
	foregroundProc = "SetForegroundWindow"
	foregroundVar  = "setForegroundWindow"
	menuFunc       = "menu"
	menuFile       = "main_windows.go"
)

// callOn erkennt <recv>.Call(...).
func callOn(n ast.Node, recv string) (*ast.CallExpr, bool) {
	c, ok := n.(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Call" {
		return nil, false
	}
	id, ok := sel.X.(*ast.Ident)
	return c, ok && id.Name == recv
}

func isWindowField(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "window" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "a"
}

func isZero(e ast.Expr) bool {
	lit, ok := e.(*ast.BasicLit)
	return ok && lit.Kind == token.INT && lit.Value == "0"
}

// isWMNull erkennt postMessage.Call(a.window, 0, 0, 0): WM_NULL an das eigene Fenster.
func isWMNull(c *ast.CallExpr) bool {
	if len(c.Args) != 4 || !isWindowField(c.Args[0]) {
		return false
	}
	return isZero(c.Args[1]) && isZero(c.Args[2]) && isZero(c.Args[3])
}

// aufrufeAufOberster liefert je Aufruf auf recv den Index der obersten Anweisung im Rumpf.
func aufrufeAufOberster(body *ast.BlockStmt, recv string) (idx []int, calls []*ast.CallExpr) {
	for i, stmt := range body.List {
		ast.Inspect(stmt, func(n ast.Node) bool {
			if c, ok := callOn(n, recv); ok {
				idx = append(idx, i)
				calls = append(calls, c)
			}
			return true
		})
	}
	return idx, calls
}

// istUnbedingt: Die oberste Anweisung ist genau dieser Aufruf (nicht in if/for/Zuweisung verpackt).
func istUnbedingt(stmt ast.Stmt, c *ast.CallExpr) bool {
	es, ok := stmt.(*ast.ExprStmt)
	return ok && es.X == ast.Expr(c)
}

func deklariertProc(files []bedienfeldFile) bool {
	found := false
	for _, f := range files {
		ast.Inspect(f.file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range spec.Names {
				if name.Name != foregroundVar || i >= len(spec.Values) {
					continue
				}
				call, ok := spec.Values[i].(*ast.CallExpr)
				if !ok || len(call.Args) != 1 {
					continue
				}
				fn, ok := call.Fun.(*ast.SelectorExpr)
				lit, isLit := call.Args[0].(*ast.BasicLit)
				if ok && fn.Sel.Name == "proc" && isLit && lit.Kind == token.STRING {
					if v, _ := strconv.Unquote(lit.Value); v == foregroundProc {
						found = true
					}
				}
			}
			return true
		})
	}
	return found
}

// erzwungeneFokusAPIs bleiben in cmd/bedienfeld verboten (SEC Ilka #1653): Die einzige Vordergrund-Ausnahme ist der
// eine SetForegroundWindow-Aufruf in menu. Seit #2136 (Ilka F4) kommt AllowSetForegroundWindow in zeigen_windows.go
// dazu; wie oft und wofür, prüft zeigenVerstoesse.
var erzwungeneFokusAPIs = []string{"AllowSetForegroundWindow", "AttachThreadInput", "BringWindowToTop", "SwitchToThisWindow", "keybd_event", "SendInput"}

func erzwungenerFokusVerstoesse(files []bedienfeldFile) []string {
	var out []string
	for _, f := range files {
		ast.Inspect(f.file, func(n ast.Node) bool {
			var name string
			switch x := n.(type) {
			case *ast.Ident:
				name = x.Name
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					name, _ = strconv.Unquote(x.Value)
				}
			}
			for _, bad := range erzwungeneFokusAPIs {
				if strings.EqualFold(name, bad) && !(f.name == zeigenFile && strings.EqualFold(bad, "AllowSetForegroundWindow")) {
					out = append(out, "verbotene Fokus-API "+bad+" in "+f.name)
				}
			}
			return true
		})
	}
	return out
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// istMausklickBedingung erkennt lp == 0x202 || lp == 0x205 (WM_LBUTTONUP, WM_RBUTTONUP).
func istMausklickBedingung(e ast.Expr) bool {
	or, ok := e.(*ast.BinaryExpr)
	if !ok || or.Op != token.LOR {
		return false
	}
	eq := func(e ast.Expr, want string) bool {
		b, ok := e.(*ast.BinaryExpr)
		if !ok || b.Op != token.EQL || !isIdent(b.X, "lp") {
			return false
		}
		lit, ok := b.Y.(*ast.BasicLit)
		return ok && lit.Kind == token.INT && strings.EqualFold(lit.Value, want)
	}
	return eq(or.X, "0x202") && eq(or.Y, "0x205")
}

// menuAufruferVerstoesse: menu() hat genau einen Aufrufer, den Tray-Zweig (case wmTray) in windowProc unter der
// Mausklick-Bedingung; kein Hotkey, Timer, Statusereignis oder Folgelauf, und keine Weitergabe als Methodenwert.
func menuAufruferVerstoesse(files []bedienfeldFile) []string {
	var out []string
	refs, okCalls := 0, 0
	for _, f := range files {
		var stack []ast.Node
		ast.Inspect(f.file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != menuFunc || !isIdent(sel.X, "a") {
				return true
			}
			refs++
			// stack: ... CallExpr, SelectorExpr; der Aufruf ist die Eltern-CallExpr mit dieser Selektor-Funktion.
			if len(stack) < 2 {
				return true
			}
			if c, ok := stack[len(stack)-2].(*ast.CallExpr); !ok || c.Fun != ast.Expr(sel) {
				return true
			}
			var fn *ast.FuncDecl
			var clause *ast.CaseClause
			var cond *ast.IfStmt
			for _, anc := range stack {
				switch x := anc.(type) {
				case *ast.FuncDecl:
					fn = x
				case *ast.CaseClause:
					clause = x
				case *ast.IfStmt:
					cond = x
				}
			}
			inTray := false
			if clause != nil {
				for _, e := range clause.List {
					inTray = inTray || isIdent(e, "wmTray")
				}
			}
			if fn != nil && fn.Name.Name == "windowProc" && f.name == menuFile && inTray && cond != nil && istMausklickBedingung(cond.Cond) {
				okCalls++
			}
			return true
		})
	}
	if refs != 1 || okCalls != 1 {
		out = append(out, "menu() braucht genau einen Aufrufer: case wmTray in windowProc unter lp == 0x202 || lp == 0x205 (Verweise: "+strconv.Itoa(refs)+")")
	}
	return out
}

// vordergrundVerstoesse prüft die verengte Ausnahme und nennt jeden Verstoß einzeln.
func vordergrundVerstoesse(files []bedienfeldFile) []string {
	out := append(menuAufruferVerstoesse(files), erzwungenerFokusVerstoesse(files)...)
	literals := 0
	for _, f := range files {
		literals += stringLiterals(f.file, foregroundProc)
	}
	if literals != 1 || !deklariertProc(files) {
		out = append(out, "\"SetForegroundWindow\" erlaubt: genau eine Deklaration setForegroundWindow = user.proc(...)")
	}
	// Deklaration plus ein Aufruf sind zwei Bezeichner-Treffer; jede Weitergabe oder Zuweisung wäre ein dritter.
	uses, calls := 0, 0
	var menuDecl *ast.FuncDecl
	for _, f := range files {
		ast.Inspect(f.file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				if x.Name == foregroundVar {
					uses++
				}
			case *ast.FuncDecl:
				if x.Name.Name == menuFunc && f.name == menuFile && x.Recv != nil {
					menuDecl = x
				}
			}
			if _, ok := callOn(n, foregroundVar); ok {
				calls++
			}
			return true
		})
	}
	if uses != 2 || calls != 1 {
		out = append(out, "setForegroundWindow: erlaubt sind Deklaration und genau ein Aufruf (Bezeichner: "+strconv.Itoa(uses)+", Aufrufe: "+strconv.Itoa(calls)+")")
	}
	if menuDecl == nil || menuDecl.Body == nil {
		return append(out, "Methode menu in "+menuFile+" fehlt")
	}
	fgIdx, fgCalls := aufrufeAufOberster(menuDecl.Body, foregroundVar)
	if len(fgCalls) != 1 {
		return append(out, "setForegroundWindow.Call muss genau einmal in menu stehen")
	}
	trackIdx, _ := aufrufeAufOberster(menuDecl.Body, "trackPopupMenu")
	if len(trackIdx) != 1 {
		return append(out, "menu muss genau einen trackPopupMenu.Call enthalten")
	}
	if len(fgCalls[0].Args) != 1 || !isWindowField(fgCalls[0].Args[0]) {
		out = append(out, "setForegroundWindow.Call: einziges Argument muss a.window sein")
	}
	if !istUnbedingt(menuDecl.Body.List[fgIdx[0]], fgCalls[0]) {
		out = append(out, "setForegroundWindow.Call muss eine unbedingte Anweisung im Rumpf von menu sein")
	}
	if fgIdx[0] >= trackIdx[0] {
		out = append(out, "setForegroundWindow.Call muss vor trackPopupMenu.Call stehen")
	}
	postIdx, postCalls := aufrufeAufOberster(menuDecl.Body, "postMessage")
	wmNullDanach := false
	for i, c := range postCalls {
		if postIdx[i] > trackIdx[0] && isWMNull(c) && istUnbedingt(menuDecl.Body.List[postIdx[i]], c) {
			wmNullDanach = true
		}
	}
	if !wmNullDanach {
		out = append(out, "nach trackPopupMenu.Call fehlt postMessage.Call(a.window, 0, 0, 0) (WM_NULL)")
	}
	return out
}

func TestFokusWaechterVordergrundNurImTrayMenue(t *testing.T) {
	if v := vordergrundVerstoesse(parseBedienfeld(t)); len(v) != 0 {
		t.Fatal(strings.Join(v, "\n"))
	}
}

type ersetzung struct{ datei, alt, neu string }

// mutierteQuellen liest cmd/bedienfeld und ersetzt je Ersetzung genau eine Fundstelle.
func mutierteQuellen(t *testing.T, ersetzungen ...ersetzung) []bedienfeldFile {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "cmd", "bedienfeld", "*.go"))
	if err != nil || len(paths) == 0 {
		t.Fatal("Bedienfeld fehlt", err)
	}
	var out []bedienfeldFile
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		for _, e := range ersetzungen {
			if e.datei != filepath.Base(path) {
				continue
			}
			if n := strings.Count(text, e.alt); n != 1 {
				t.Fatalf("Anker %q kommt %d-mal in %s vor, erwartet genau einmal", e.alt, n, e.datei)
			}
			text = strings.Replace(text, e.alt, e.neu, 1)
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, text, 0)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, bedienfeldFile{filepath.Base(path), f})
	}
	return out
}

// Mutantenprobe: Jede Abweichung von der engen Ausnahme macht den Wächter rot.
func TestFokusWaechterVordergrundMutanten(t *testing.T) {
	const (
		fg   = "setForegroundWindow.Call(a.window)"
		post = "postMessage.Call(a.window, 0, 0, 0)"
	)
	if v := vordergrundVerstoesse(mutierteQuellen(t)); len(v) != 0 {
		t.Fatalf("Grundzustand nicht grün, die Mutantenprobe beweist sonst nichts: %v", v)
	}
	cases := []struct {
		name string
		mut  []ersetzung
	}{
		{"anderes Argument", []ersetzung{{menuFile, fg, "setForegroundWindow.Call(0)"}}},
		{"zweiter Aufruf in menu", []ersetzung{{menuFile, fg, fg + "\n\t" + fg}}},
		{"Aufruf nach TrackPopupMenu", []ersetzung{{menuFile, fg, "_ = 0"}, {menuFile, post, fg + "\n\t" + post}}},
		{"Aufruf in anderer Funktion", []ersetzung{{menuFile, fg, "_ = 0"}, {menuFile, "func (a *application) notify(text string) {\n", "func (a *application) notify(text string) {\n\t" + fg + "\n"}}},
		{"Aufruf bedingt", []ersetzung{{menuFile, fg, "if a.window != 0 {\n\t\t" + fg + "\n\t}"}}},
		{"fehlendes WM_NULL", []ersetzung{{menuFile, post, "_ = 0"}}},
		{"WM_NULL mit anderer Nachricht", []ersetzung{{menuFile, post, "postMessage.Call(a.window, wmEvents, 0, 0)"}}},
		{"WM_NULL an anderes Fenster", []ersetzung{{menuFile, post, "postMessage.Call(0, 0, 0, 0)"}}},
		{"WM_NULL vor TrackPopupMenu", []ersetzung{{menuFile, post, "_ = 0"}, {menuFile, fg, fg + "\n\t" + post}}},
		{"zweiter Proc-String", []ersetzung{{"hotkey_windows.go", "messageBeep      = user.proc(\"MessageBeep\")", "messageBeep      = user.proc(\"MessageBeep\")\n\tzweiter = user.proc(\"SetForegroundWindow\")"}}},
		{"menu aus Statusereignis", []ersetzung{{menuFile, "a.eventsReady()", "a.menu()\n\t\t\ta.eventsReady()"}}},
		{"menu aus Hotkey/Timer-Fremdfunktion", []ersetzung{{menuFile, "func (a *application) notify(text string) {\n", "func (a *application) notify(text string) {\n\ta.menu()\n"}}},
		{"menu als Methodenwert weitergereicht", []ersetzung{{menuFile, "a.eventsReady()", "_ = a.menu\n\t\t\ta.eventsReady()"}}},
		{"Mausklick-Bedingung geändert", []ersetzung{{menuFile, "lp == 0x202 || lp == 0x205", "lp == 0x202 || lp == 0x203"}}},
		{"Mausklick-Bedingung entfernt", []ersetzung{{menuFile, "if lp == 0x202 || lp == 0x205 {", "if true {"}}},
		{"Schleife um den Aufruf", []ersetzung{{menuFile, fg, "for i := 0; i < 2; i++ {\n\t\t" + fg + "\n\t}"}}},
		{"Rückgabewert ausgewertet", []ersetzung{{menuFile, fg, "_, _, _ = " + fg}}},
		{"AllowSetForegroundWindow", []ersetzung{{"hotkey_windows.go", "messageBeep      = user.proc(\"MessageBeep\")", "messageBeep      = user.proc(\"MessageBeep\")\n\tx1 = user.proc(\"AllowSetForegroundWindow\")"}}},
		{"AttachThreadInput", []ersetzung{{"hotkey_windows.go", "messageBeep      = user.proc(\"MessageBeep\")", "messageBeep      = user.proc(\"MessageBeep\")\n\tx1 = user.proc(\"AttachThreadInput\")"}}},
		{"BringWindowToTop", []ersetzung{{"hotkey_windows.go", "messageBeep      = user.proc(\"MessageBeep\")", "messageBeep      = user.proc(\"MessageBeep\")\n\tx1 = user.proc(\"BringWindowToTop\")"}}},
		{"SwitchToThisWindow", []ersetzung{{"hotkey_windows.go", "messageBeep      = user.proc(\"MessageBeep\")", "messageBeep      = user.proc(\"MessageBeep\")\n\tx1 = user.proc(\"SwitchToThisWindow\")"}}},
		{"keybd_event", []ersetzung{{"hotkey_windows.go", "messageBeep      = user.proc(\"MessageBeep\")", "messageBeep      = user.proc(\"MessageBeep\")\n\tx1 = user.proc(\"keybd_event\")"}}},
		{"SendInput", []ersetzung{{"hotkey_windows.go", "messageBeep      = user.proc(\"MessageBeep\")", "messageBeep      = user.proc(\"MessageBeep\")\n\tx1 = user.proc(\"SendInput\")"}}},
		{"Proc weitergereicht", []ersetzung{{menuFile, fg, fg + "\n\t_ = setForegroundWindow"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if v := vordergrundVerstoesse(mutierteQuellen(t, tc.mut...)); len(v) == 0 {
				t.Fatal("Mutant überlebt: der Wächter bleibt grün")
			}
		})
	}
}
