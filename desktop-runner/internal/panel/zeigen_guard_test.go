package panel

import (
	"go/ast"
	"go/token"
	"strconv"
	"testing"
)

// #2136, Ilkas Auflagen F1 bis F4: Das Hauptfenster kommt nur durch den Start über das Startmenü, den Klick auf das
// Symbol und die Menüzeile „Zeitplan prüfen …“ (JanuaPort/januaport#2202) nach vorn. Der Weg dorthin ist eng: nachVorn
// ruft als einzige Stelle Zeigen(true) und wird nur vom Symbolklick, von genau dieser gewählten Menüzeile und vom
// Nachholen eines verlangten „zeigen“ gerufen. Verlangt wird „zeigen“ nur beim Start mit dem
// Argument und vom Signal des zweiten Starts, das nichts mitbringt. AllowSetForegroundWindow gibt es genau einmal, im
// zweiten Prozess und nur für die Prozesskennung des laufenden Bedienfelds.

const zeigenFile = "zeigen_windows.go"

// umgebung ist, wo eine Fundstelle steht: Funktion, case-Zweig und innerste if-Bedingung.
type umgebung struct {
	datei, funktion, zweig string
	bedingung              ast.Expr
	eltern                 []ast.Node
}

func fundstellen(files []bedienfeldFile, passt func(ast.Node) bool) []umgebung {
	var out []umgebung
	for _, f := range files {
		var stack []ast.Node
		ast.Inspect(f.file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			if !passt(n) {
				return true
			}
			u := umgebung{datei: f.name, eltern: append([]ast.Node(nil), stack[:len(stack)-1]...)}
			for _, anc := range u.eltern {
				switch x := anc.(type) {
				case *ast.FuncDecl:
					u.funktion = x.Name.Name
				case *ast.CaseClause:
					for _, e := range x.List {
						if id, ok := e.(*ast.Ident); ok {
							u.zweig = id.Name
						}
					}
				case *ast.IfStmt:
					u.bedingung = x.Cond
				}
			}
			out = append(out, u)
			return true
		})
	}
	return out
}

func methodenAufrufe(files []bedienfeldFile, name string) []umgebung {
	return fundstellen(files, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == name
	})
}

// gleichung erkennt name == wert.
func gleichung(e ast.Expr, name, wert string) bool {
	b, ok := e.(*ast.BinaryExpr)
	if !ok || b.Op != token.EQL || !isIdent(b.X, name) {
		return false
	}
	lit, ok := b.Y.(*ast.BasicLit)
	return ok && lit.Value == wert
}

func istSymbolklickPersoenlich(e ast.Expr) bool {
	and, ok := e.(*ast.BinaryExpr)
	if !ok || and.Op != token.LAND || !gleichung(and.X, "lp", "0x202") {
		return false
	}
	c, ok := and.Y.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "persoenlich" && isIdent(sel.X, "a")
}

// istMenuewahl erkennt choice > 0 && int(choice) <= len(items).
func istMenuewahl(e ast.Expr) bool {
	and, ok := e.(*ast.BinaryExpr)
	if !ok || and.Op != token.LAND {
		return false
	}
	b, ok := and.X.(*ast.BinaryExpr)
	return ok && b.Op == token.GTR && isIdent(b.X, "choice") && isZero(b.Y)
}

func istSignalOhneDaten(e ast.Expr) bool {
	and, ok := e.(*ast.BinaryExpr)
	return ok && and.Op == token.LAND && gleichung(and.X, "wp", "0") && gleichung(and.Y, "lp", "0")
}

// setztZeigen liefert jede Zuweisung an das Feld zeigenOffen mit dem gesetzten Wert.
func setztZeigen(files []bedienfeldFile) (wahr, falsch []umgebung, andere int) {
	for _, u := range fundstellen(files, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == "zeigenOffen"
	}) {
		as, ok := u.eltern[len(u.eltern)-1].(*ast.AssignStmt)
		if !ok {
			continue
		}
		if len(as.Rhs) != 1 {
			andere++
			continue
		}
		switch {
		case isIdent(as.Rhs[0], "true"):
			wahr = append(wahr, u)
		case isIdent(as.Rhs[0], "false"):
			falsch = append(falsch, u)
		default:
			andere++
		}
	}
	return wahr, falsch, andere
}

func zeigenVerstoesse(files []bedienfeldFile) []string {
	var out []string
	// 1. nachVorn: genau das Nachholen, der Symbolklick am persönlichen Rechner und die Menüzeile zum Zeitplan.
	vorn := methodenAufrufe(files, "nachVorn")
	klick, nachholen, zeile := 0, 0, 0
	for _, u := range vorn {
		switch {
		case u.funktion == "windowProc" && u.zweig == "wmTray" && istSymbolklickPersoenlich(u.bedingung):
			klick++
		case u.funktion == "zeigenNachholen":
			nachholen++
		case u.funktion == "gewaehlt" && gleichung(u.bedingung, "id", `"zeitplan_pruefen"`):
			zeile++
		}
	}
	if len(vorn) != 3 || klick != 1 || nachholen != 1 || zeile != 1 {
		out = append(out, "nachVorn hat "+strconv.Itoa(len(vorn))+" Aufrufer, erlaubt sind Symbolklick, Menüzeile zum Zeitplan und zeigenNachholen")
	}
	// gewaehlt läuft nur nach einer Wahl im nativen Menü.
	if g := methodenAufrufe(files, "gewaehlt"); len(g) != 1 || g[0].funktion != "menu" || !istMenuewahl(g[0].bedingung) {
		out = append(out, "gewaehlt ruft nur menu nach einer Wahl")
	}
	// 2. Zeigen(true) nur in nachVorn.
	zeigen := methodenAufrufe(files, "Zeigen")
	ok := len(zeigen) == 1 && zeigen[0].funktion == "nachVorn"
	if ok {
		c, isCall := zeigen[0].eltern[len(zeigen[0].eltern)-1].(*ast.CallExpr)
		ok = isCall && len(c.Args) == 1 && isIdent(c.Args[0], "true")
	}
	if !ok {
		out = append(out, "Zeigen(true) steht genau einmal in nachVorn")
	}
	// 3. „zeigen“ verlangen nur der Start und das Signal ohne Daten.
	wahr, falsch, andere := setztZeigen(files)
	start, signal := 0, 0
	for _, u := range wahr {
		switch {
		case u.funktion == "main" && u.bedingung != nil && isIdent(u.bedingung, "zeigen"):
			start++
		case u.funktion == "windowProc" && u.zweig == "wmZeigen" && istSignalOhneDaten(u.bedingung):
			signal++
		}
	}
	if len(wahr) != 2 || start != 1 || signal != 1 || andere != 0 {
		out = append(out, "zeigenOffen = true nur beim Start mit „zeigen“ und beim Signal ohne Daten")
	}
	for _, u := range falsch {
		if u.funktion != "zeigenNachholen" {
			out = append(out, "zeigenOffen wird außerhalb von zeigenNachholen gelöscht")
		}
	}
	// 4. Der zweite Start sendet nur aus main.
	zweiter := fundstellen(files, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		id, ok := c.Fun.(*ast.Ident)
		return ok && id.Name == "zweiterStart"
	})
	if len(zweiter) != 1 || zweiter[0].funktion != "main" {
		out = append(out, "zweiterStart ruft nur main")
	}
	// 5. AllowSetForegroundWindow: ein Proc, ein Aufruf, nur für die Kennung pid.
	literale := 0
	for _, f := range files {
		n := stringLiterals(f.file, "AllowSetForegroundWindow")
		literale += n
		if n > 0 && f.name != zeigenFile {
			out = append(out, "AllowSetForegroundWindow außerhalb von "+zeigenFile)
		}
	}
	aufrufe := fundstellen(files, func(n ast.Node) bool {
		_, ok := callOn(n, "allowSetForegroundWindow")
		return ok
	})
	uses := len(fundstellen(files, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		return ok && id.Name == "allowSetForegroundWindow"
	}))
	einmal := literale == 1 && len(aufrufe) == 1 && uses == 2 && aufrufe[0].funktion == "zweiterStart"
	if einmal {
		for _, f := range files {
			ast.Inspect(f.file, func(n ast.Node) bool {
				c, ok := callOn(n, "allowSetForegroundWindow")
				if !ok {
					return true
				}
				einmal = len(c.Args) == 1
				if einmal {
					conv, ok := c.Args[0].(*ast.CallExpr)
					einmal = ok && isIdent(conv.Fun, "uintptr") && len(conv.Args) == 1 && isIdent(conv.Args[0], "pid")
				}
				return true
			})
		}
	}
	if !einmal {
		out = append(out, "AllowSetForegroundWindow genau einmal in zweiterStart mit uintptr(pid)")
	}
	// 6. Die Signaldatei kann nichts als das Signal.
	for _, f := range files {
		if f.name != zeigenFile {
			continue
		}
		for _, bad := range []string{"SetForegroundWindow", "setForegroundWindow", "ShowWindow", "showWindow", "SendMessageW", "sendMessage",
			"BringWindowToTop", "SwitchToThisWindow", "keybd_event", "SendInput", "AttachThreadInput", "ShellExecuteW", "sendCommand", "pipe", "fensterio", "nachVorn"} {
			if mentions(f.file, bad) {
				out = append(out, zeigenFile+" nennt "+bad)
			}
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			if c, ok := callOn(n, "postMessage"); ok {
				if len(c.Args) != 4 || !isWindowField(c.Args[0]) || !isIdent(c.Args[1], "wmZeigen") || !isZero(c.Args[2]) || !isZero(c.Args[3]) {
					out = append(out, zeigenFile+": erlaubt ist nur postMessage.Call(a.window, wmZeigen, 0, 0)")
				}
			}
			return true
		})
	}
	return out
}

func TestZeigenNurVomStartmenueUndSymbol(t *testing.T) {
	for _, v := range zeigenVerstoesse(parseBedienfeld(t)) {
		t.Error(v)
	}
}

func TestZeigenWaechterMutanten(t *testing.T) {
	if v := zeigenVerstoesse(mutierteQuellen(t)); len(v) != 0 {
		t.Fatalf("Grundzustand nicht grün, die Mutantenprobe beweist sonst nichts: %v", v)
	}
	const allow = "allowSetForegroundWindow.Call(uintptr(pid))"
	for name, mut := range map[string][]ersetzung{
		"aus Statusereignis":  {{menuFile, "a.eventsReady()", "a.nachVorn()\n\t\t\ta.eventsReady()"}},
		"aus Hotkey":          {{menuFile, "a.model.PressHotkey(int(wp), time.Now())", "a.nachVorn()\n\t\t\ta.model.PressHotkey(int(wp), time.Now())"}},
		"jede Menüzeile":      {{menuFile, `if id == "zeitplan_pruefen" {`, "if true {"}},
		"Wahl ohne Klick":     {{menuFile, "a.eventsReady()", "a.gewaehlt(\"zeitplan_pruefen\")\n\t\t\ta.eventsReady()"}},
		"Menü ohne Wahl":      {{menuFile, "if choice > 0 && int(choice) <= len(items) {", "if len(items) > 0 {"}},
		"Signal mit Daten":    {{menuFile, "if wp == 0 && lp == 0 {", "if true {"}},
		"zeigen aus Liste":    {{"apps_windows.go", "func (a *application) drainApps() {\n", "func (a *application) drainApps() {\n\ta.zeigenOffen = true\n"}},
		"Zeigen direkt":       {{"apps_windows.go", "func (a *application) drainApps() {\n", "func (a *application) drainApps() {\n\ta.haupt.Zeigen(true)\n"}},
		"ASFW_ANY":            {{zeigenFile, allow, "allowSetForegroundWindow.Call(^uintptr(0))"}},
		"zweiter Aufruf":      {{zeigenFile, allow, allow + "\n\t\t" + allow}},
		"zweiter Start sonst": {{"apps_windows.go", "func (a *application) drainApps() {\n", "func (a *application) drainApps() {\n\tzweiterStart(true)\n"}},
		"Signal mit Wert":     {{zeigenFile, "postMessage.Call(a.window, wmZeigen, 0, 0)", "postMessage.Call(a.window, wmZeigen, 1, 0)"}},
	} {
		if len(zeigenVerstoesse(mutierteQuellen(t, mut...))) == 0 {
			t.Errorf("Mutant überlebt: %s", name)
		}
	}
}
