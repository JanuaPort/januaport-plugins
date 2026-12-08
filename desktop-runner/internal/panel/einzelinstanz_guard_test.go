package panel

import (
	"go/ast"
	"go/token"
	"strconv"
	"testing"
)

// #1653 (PO-Entscheid): Das zweite Bedienfeld desselben Benutzers beendet sich sofort und still. Es holt kein Fenster
// nach vorn, zeigt keine Sprechblase, öffnet nichts und fragt nicht nach dem ersten. Der Grund sind die Wächter:
// TestFokusWaechter (kein Fokusraub außer dem einen Aufruf im Tray-Menü) und TestHinweisNurAnEinerStelle (nur zwei feste
// Hinweistexte, nur über notify) dürfen nicht aufgeweicht werden. Dieser Wächter hält die Stille fest.

const (
	instanceFile = "instance_windows.go"
	instanceFunc = "anotherInstance"
	mutexProc    = "CreateMutexW"
)

// stilleVerbote: Alles, womit ein zweites Bedienfeld sich bemerkbar oder das erste sichtbar machen könnte.
var stilleVerbote = []string{
	"SetForegroundWindow", "setForegroundWindow", "FindWindowW", "FindWindowExW", "EnumWindows", "ShowWindow", "showWindow",
	"PostMessageW", "postMessage", "SendMessageW", "sendMessage", "BroadcastSystemMessageW", "Shell_NotifyIconW", "notifyIcon",
	"MessageBoxW", "FlashWindowEx", "AllowSetForegroundWindow", "BringWindowToTop", "SwitchToThisWindow", "notify", "nifInfo",
	"menu", "openDialog", "createWindowEx", "CreateWindowExW", "ShellExecuteW",
}

func findFunc(files []bedienfeldFile, file, name string) *ast.FuncDecl {
	for _, f := range files {
		if f.name != file {
			continue
		}
		for _, d := range f.file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == name && fn.Recv == nil {
				return fn
			}
		}
	}
	return nil
}

func mentions(n ast.Node, names ...string) bool {
	found := false
	ast.Inspect(n, func(x ast.Node) bool {
		switch v := x.(type) {
		case *ast.Ident:
			for _, name := range names {
				if v.Name == name {
					found = true
				}
			}
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				s, _ := strconv.Unquote(v.Value)
				for _, name := range names {
					if s == name {
						found = true
					}
				}
			}
		}
		return true
	})
	return found
}

// einzelinstanzVerstoesse prüft die Bedienfeld-Quellen und meldet jede Abweichung von der stillen Einzelinstanz.
func einzelinstanzVerstoesse(files []bedienfeldFile) []string {
	var out []string
	check := findFunc(files, instanceFile, instanceFunc)
	if check == nil {
		return []string{instanceFile + ": " + instanceFunc + " fehlt"}
	}
	// 1. Die Sperre ist ein einziges CreateMutexW in genau dieser Datei.
	lits := 0
	for _, f := range files {
		ast.Inspect(f.file, func(n ast.Node) bool {
			if b, ok := n.(*ast.BasicLit); ok && b.Kind == token.STRING {
				if s, _ := strconv.Unquote(b.Value); s == mutexProc {
					lits++
					if f.name != instanceFile {
						out = append(out, mutexProc+" außerhalb von "+instanceFile+": "+f.name)
					}
				}
			}
			return true
		})
	}
	if lits != 1 {
		out = append(out, mutexProc+" kommt "+strconv.Itoa(lits)+"-mal vor, erwartet genau einmal")
	}
	// 2. Die Prüfung selbst bleibt stumm: keine Fenster-, Nachrichten-, Hinweis- oder Fokus-API.
	for _, f := range files {
		if f.name != instanceFile {
			continue
		}
		for _, bad := range stilleVerbote {
			if mentions(f.file, bad) {
				out = append(out, instanceFile+" nennt "+bad)
			}
		}
	}
	// 3. main ruft sie als eine der ersten Anweisungen auf, ohne Else, und der Zweig ist ein bloßes return.
	mainFn := findFunc(files, "main_windows.go", "main")
	if mainFn == nil {
		return append(out, "main fehlt")
	}
	idx := -1
	for i, stmt := range mainFn.Body.List {
		ifs, ok := stmt.(*ast.IfStmt)
		if !ok || ifs.Init != nil {
			continue
		}
		call, ok := ifs.Cond.(*ast.CallExpr)
		if !ok {
			continue
		}
		if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != instanceFunc || len(call.Args) != 0 {
			continue
		}
		idx = i
		if ifs.Else != nil {
			out = append(out, "die Einzelinstanzprüfung hat einen Else-Zweig")
		}
		if len(ifs.Body.List) != 1 {
			out = append(out, "der Zweig der zweiten Instanz tut mehr als zu beenden")
		} else if ret, ok := ifs.Body.List[0].(*ast.ReturnStmt); !ok || len(ret.Results) != 0 {
			out = append(out, "der Zweig der zweiten Instanz ist kein bloßes return")
		}
	}
	if idx < 0 {
		return append(out, "main prüft die Einzelinstanz nicht (if "+instanceFunc+"() { return })")
	}
	// Vor dem UI-Thread, vor COM, vor dem ersten Fenster: nichts davon darf die zweite Instanz noch erreichen.
	for i := 0; i < idx; i++ {
		if mentions(mainFn.Body.List[i], "LockOSThread", "EnterUI", "createWindowEx", "registerClass", "render", "setTimer") {
			out = append(out, "vor der Einzelinstanzprüfung läuft schon UI-Code")
		}
	}
	// 4. Genau ein Aufrufer: main.
	callers := 0
	for _, f := range files {
		ast.Inspect(f.file, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == instanceFunc {
					callers++
				}
			}
			return true
		})
	}
	if callers != 1 {
		out = append(out, instanceFunc+" hat "+strconv.Itoa(callers)+" Aufrufer, erwartet genau einen (main)")
	}
	return out
}

func TestEinzelinstanzBeendetStill(t *testing.T) {
	for _, v := range einzelinstanzVerstoesse(parseBedienfeld(t)) {
		t.Error(v)
	}
}
