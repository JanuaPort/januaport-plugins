package panel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
)

// Zeigt das Bedienfeld einen Windows-Hinweis (NIF_INFO), dann nur hier: eigener NIM_MODIFY, fester Text,
// ohne Aktivierung. Es gibt genau zwei feste Hinweistexte (JanuaPort/januaport#1726 S3): panel.NoticeText einmal je
// neuer Rückfrage (TakeNotice) und panel.FernstartNoticeText einmal je Fernstart (TakeFernNotice). Beide gehen nur über
// notify, und notify wird nur in render aufgerufen. Die Quelle ist Windows-only; der Wächter liest sie als Text.
func TestHinweisNurAnEinerStelle(t *testing.T) {
	path := filepath.Join("..", "..", "cmd", "bedienfeld", "main_windows.go")
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	constants := map[string]ast.Expr{}
	funcs := map[string]*ast.FuncDecl{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ValueSpec:
			for i, name := range x.Names {
				if i < len(x.Values) {
					constants[name.Name] = x.Values[i]
				}
			}
		case *ast.FuncDecl:
			funcs[x.Name.Name] = x
		}
		return true
	})
	notify, render := funcs["notify"], funcs["render"]
	if notify == nil || render == nil {
		t.Fatal("notify oder render fehlt")
	}

	// Feste Werte: NIF_INFO, NIM_MODIFY, NIIF_INFO | NIIF_NOSOUND.
	for name, want := range map[string]uint64{"nifInfo": 0x10, "nimModify": 1, "noticeInfoFlags": 0x11} {
		expr, ok := constants[name]
		if !ok || evalConst(t, constants, expr) != want {
			t.Errorf("Konstante %s fehlt oder hat nicht den Wert %#x", name, want)
		}
	}

	// Inhalt: nur die festen Konstanten, kein Zugriff auf Modell, Dialog oder Rückfragetext. Der Text kommt als
	// Parameter von notify; der Titel ist immer panel.NoticeTitle.
	if notify.Type.Params == nil || len(notify.Type.Params.List) != 1 || len(notify.Type.Params.List[0].Names) != 1 {
		t.Fatal("notify hat genau einen Parameter: den festen Hinweistext")
	}
	textParam := notify.Type.Params.List[0].Names[0].Name
	flagsUsed, titleUsed, textUsed, nimUsed, calls, converted := false, false, false, false, 0, 0
	ast.Inspect(notify, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if pkg, ok := x.X.(*ast.Ident); ok && pkg.Name == "panel" && x.Sel.Name != "NoticeTitle" {
				t.Errorf("notify nutzt panel.%s: der Text kommt nur als Parameter, der Titel ist panel.NoticeTitle", x.Sel.Name)
			}
			switch x.Sel.Name {
			case "model", "View", "Dialog", "Text", "Title", "Titel", "Options", "Tooltip", "Menu":
				t.Errorf("Hinweis liest %s: er trägt weder Rückfrage noch Pin", x.Sel.Name)
			}
		case *ast.Ident:
			if x.Name == "noticeInfoFlags" {
				flagsUsed = true
			}
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "StringToUTF16" {
				// Das Argument ist genau der Titel oder der Textparameter, nie ein zusammengesetzter Ausdruck.
				converted++
				if len(x.Args) != 1 {
					t.Error("StringToUTF16 im Hinweis ohne genau ein Argument")
				} else if arg, ok := x.Args[0].(*ast.SelectorExpr); ok && isPanelNotice(arg) && arg.Sel.Name == "NoticeTitle" {
					titleUsed = true
				} else if id, ok := x.Args[0].(*ast.Ident); ok && id.Name == textParam {
					textUsed = true
				} else {
					t.Error("Hinweistext ist weder panel.NoticeTitle noch der unveränderte Parameter von notify")
				}
			}
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "notifyIcon" && sel.Sel.Name == "Call" {
					calls++
					if len(x.Args) > 0 {
						if first, ok := x.Args[0].(*ast.Ident); ok && first.Name == "nimModify" {
							nimUsed = true
						}
					}
				}
			}
		}
		return true
	})
	if !titleUsed || !textUsed || converted != 2 {
		t.Errorf("Hinweis wandelt %d Texte (Titel: %t, Text: %t), erwartet genau Titel und Text", converted, titleUsed, textUsed)
	}
	if !flagsUsed {
		t.Error("InfoFlags ohne noticeInfoFlags (NIIF_NOSOUND)")
	}
	if calls != 1 || !nimUsed {
		t.Error("Hinweis ist genau ein NIM_MODIFY-Aufruf")
	}

	// Einmaligkeit und feste Texte: notify wird genau zweimal aufgerufen, beide in render, jeweils mit genau einer der
	// zwei festen Konstanten, jeweils unter dem eigenen Take-Aufruf und als einzige Anweisung des Zweigs.
	want := map[string]string{"NoticeText": "TakeNotice", "FernstartNoticeText": "TakeFernNotice"}
	notifyCalls := 0
	for name, fn := range funcs {
		ast.Inspect(fn, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "notify" {
					notifyCalls++
					if name != "render" {
						t.Errorf("notify wird in %s aufgerufen", name)
					}
				}
			}
			return true
		})
	}
	guarded := map[string]bool{}
	ast.Inspect(render, func(n ast.Node) bool {
		stmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		var take string
		ast.Inspect(stmt.Cond, func(c ast.Node) bool {
			if call, ok := c.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "TakeNotice" || sel.Sel.Name == "TakeFernNotice") {
					take = sel.Sel.Name
				}
			}
			return true
		})
		if take == "" {
			return true
		}
		notifies := false
		ast.Inspect(stmt.Body, func(c ast.Node) bool {
			if call, ok := c.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "notify" {
					notifies = true
				}
			}
			return true
		})
		if !notifies {
			return true
		}
		// Der Zweig besteht nur aus a.notify(<feste Konstante>): Der Dialog öffnet sich nie von selbst.
		if len(stmt.Body.List) != 1 {
			t.Errorf("Hinweiszweig in render hat %d Anweisungen, erwartet genau einen Aufruf von a.notify", len(stmt.Body.List))
			return true
		}
		only, ok := stmt.Body.List[0].(*ast.ExprStmt)
		constant := noticeConstant(only)
		if !ok || constant == "" {
			t.Error("Hinweiszweig in render besteht nicht nur aus a.notify(panel.<feste Konstante>)")
			return true
		}
		if want[constant] != take {
			t.Errorf("a.notify(panel.%s) steht unter %s, erwartet %s", constant, take, want[constant])
		}
		if guarded[constant] {
			t.Errorf("a.notify(panel.%s) kommt mehrfach vor", constant)
		}
		guarded[constant] = true
		return true
	})
	if notifyCalls != 2 || len(guarded) != 2 || !guarded["NoticeText"] || !guarded["FernstartNoticeText"] {
		t.Errorf("notify muss genau zweimal in render stehen, je unter TakeNotice/TakeFernNotice (Aufrufe: %d, geschützt: %v)", notifyCalls, guarded)
	}
}

func isPanelNotice(s *ast.SelectorExpr) bool {
	pkg, ok := s.X.(*ast.Ident)
	return ok && pkg.Name == "panel" && (s.Sel.Name == "NoticeTitle" || s.Sel.Name == "NoticeText" || s.Sel.Name == "FernstartNoticeText")
}

// noticeConstant liefert den Namen der festen Konstante, wenn die Anweisung genau a.notify(panel.<Konstante>) ist.
func noticeConstant(stmt *ast.ExprStmt) string {
	if stmt == nil {
		return ""
	}
	call, ok := stmt.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return ""
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "notify" {
		return ""
	}
	arg, ok := call.Args[0].(*ast.SelectorExpr)
	if !ok || !isPanelNotice(arg) || arg.Sel.Name == "NoticeTitle" {
		return ""
	}
	return arg.Sel.Name
}

func evalConst(t *testing.T, constants map[string]ast.Expr, e ast.Expr) uint64 {
	t.Helper()
	switch x := e.(type) {
	case *ast.BasicLit:
		v, err := strconv.ParseUint(x.Value, 0, 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	case *ast.Ident:
		inner, ok := constants[x.Name]
		if !ok {
			t.Fatalf("Konstante %s fehlt", x.Name)
		}
		return evalConst(t, constants, inner)
	case *ast.BinaryExpr:
		if x.Op == token.OR {
			return evalConst(t, constants, x.X) | evalConst(t, constants, x.Y)
		}
	case *ast.ParenExpr:
		return evalConst(t, constants, x.X)
	}
	t.Fatalf("unprüfbarer Ausdruck %T", e)
	return 0
}
