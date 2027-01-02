package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// JanuaPort/januaport#2382: Über MaxDirectTools Werkzeugen sieht das Modell nur die
// Basis-Werkzeuge und die zwei Werkzeuge des Läufers.

// grosseListe nennt n Werkzeuge: erp_list_things, zwei Basis-Werkzeuge, Rest Füllung.
func grosseListe(n int, extra ...string) json.RawMessage {
	tools := []map[string]any{}
	add := func(name, description string) {
		tools = append(tools, map[string]any{"name": name, "description": description,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}}})
	}
	add("erp_list_things", "Lists things.")
	add("memory_read", "Reads a note.")
	add("ping", "Answers pong.")
	for _, name := range extra {
		add(name, "Extra.")
	}
	for i := len(tools); i < n; i++ {
		add(fmt.Sprintf("crm_filler_%03d", i), "Filler tool.")
	}
	b, _ := json.Marshal(map[string]any{"tools": tools})
	return b
}

type modellAufruf struct{ name, args string }

// skript lässt das Modell je Schritt die genannten Aufrufe machen und danach enden.
func skript(protocol string, steps ...[]modellAufruf) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, _ *http.Request, n int) {
		if n > len(steps) {
			if protocol == protocolOpenAIResponses {
				responsesReply(w, "completed", "null", respMessage, 1)
				return
			}
			replyDone(w, protocol)
			return
		}
		blocks := []string{}
		for i, c := range steps[n-1] {
			id := fmt.Sprintf("c%d_%d", n, i)
			quoted, _ := json.Marshal(c.args)
			switch protocol {
			case "openai":
				blocks = append(blocks, fmt.Sprintf(`{"id":%q,"type":"function","function":{"name":%q,"arguments":%s}}`, id, c.name, quoted))
			case protocolOpenAIResponses:
				blocks = append(blocks, fmt.Sprintf(`{"id":"fc_%s","type":"function_call","call_id":%q,"name":%q,"arguments":%s,"status":"completed"}`, id, id, c.name, quoted))
			default:
				blocks = append(blocks, fmt.Sprintf(`{"type":"tool_use","id":%q,"name":%q,"input":%s}`, id, c.name, c.args))
			}
		}
		joined := strings.Join(blocks, ",")
		switch protocol {
		case "openai":
			openAIReply(w, `{"role":"assistant","content":null,"tool_calls":[`+joined+`]}`, "tool_calls")
		case protocolOpenAIResponses:
			responsesReply(w, "completed", "null", joined, 1)
		default:
			modelReply(w, "["+joined+"]", "tool_use")
		}
	}
}

func laufe(t *testing.T, protocol string, f *fakeCore, limits func(*Arguments)) (json.RawMessage, map[string]any) {
	t.Helper()
	r, _, logs := setup(t, f)
	q := requestFixture(t)
	q.Arguments.Limits.Steps = 20
	q.Arguments.Limits.ToolCalls = 20
	if limits != nil {
		limits(&q.Arguments)
	}
	_, out := invoke(t, r, context.Background(), q, protocolEdit(protocol))
	return out, logLine(t, logs)
}

func toolNames(t *testing.T, request map[string]any) []string {
	t.Helper()
	names := []string{}
	list, _ := request["tools"].([]any)
	for _, raw := range list {
		tool := raw.(map[string]any)
		if fn, ok := tool["function"].(map[string]any); ok {
			tool = fn
		}
		names = append(names, tool["name"].(string))
	}
	return names
}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

var (
	suche     = modellAufruf{"werkzeuge_suchen", `{"suche":"list things"}`}
	aufruf    = modellAufruf{"werkzeug_aufrufen", `{"name":"erp_list_things","argumente":{"q":"` + secret + `"}}`}
	protokoll = []string{"anthropic", "openai", protocolOpenAIResponses}
)

func TestBisZurGrenzeBleibtAllesWieBisher(t *testing.T) {
	// Die zwei Basis-Werkzeuge der Liste zählen nicht mit.
	for count, want := range map[int]int{MaxDirectTools + 2: MaxDirectTools + 2, MaxDirectTools + 3: 4} {
		f := &fakeCore{list: grosseListe(count), model: skript("anthropic")}
		out, _ := laufe(t, "anthropic", f, nil)
		end(t, out, "ok", 1)
		names := toolNames(t, f.requests[0])
		if len(names) != want || strings.Contains(strings.Join(names, " "), suchenName) != (want == 4) {
			t.Fatalf("%d: %d Werkzeuge", count, len(names))
		}
	}
}

func TestNachladenSuchtUndRuftAuf(t *testing.T) {
	for _, protocol := range protokoll {
		t.Run(protocol, func(t *testing.T) {
			f := &fakeCore{list: grosseListe(250), model: skript(protocol, []modellAufruf{suche}, []modellAufruf{aufruf})}
			out, line := laufe(t, protocol, f, nil)
			end(t, out, "ok", 3)
			if f.calls != 1 {
				t.Fatalf("Kern-Aufrufe: %d", f.calls)
			}
			// Die Liste ist klein und in jeder Anfrage byte-gleich: Neue Modelle binden
			// ihre Denkschritte an die Werkzeugliste.
			if got := strings.Join(toolNames(t, f.requests[0]), ","); got != "memory_read,ping,werkzeuge_suchen,werkzeug_aufrufen" {
				t.Fatal(got)
			}
			for _, request := range f.requests[1:] {
				if jsonText(request["tools"]) != jsonText(f.requests[0]["tools"]) {
					t.Fatal("Werkzeugliste hat sich im Lauf geändert")
				}
			}
			if !strings.Contains(jsonText(f.requests[1]), "Lists things.") || strings.Contains(jsonText(f.requests[0]), "Lists things.") {
				t.Fatal("Beschreibung kommt nicht erst mit der Suche")
			}
			// Im Protokoll steht das echte Werkzeug, die Suche zählt nicht als Aufruf.
			if line["tool_calls"] != float64(1) || jsonText(line["tools"]) != `["erp_list_things"]` || line["searches"] != float64(1) {
				t.Fatal(line)
			}
		})
	}
}

func TestBasisWerkzeugDirektUndGruppenGenannt(t *testing.T) {
	f := &fakeCore{list: grosseListe(250), model: skript("anthropic")}
	laufe(t, "anthropic", f, nil)
	text := jsonText(f.requests[0]["tools"])
	if !strings.Contains(text, "crm_filler (247)") || !strings.Contains(text, "erp_list_things (1)") {
		t.Fatal(text)
	}
}

// Ein Werkzeug, dessen Beschreibung das Modell nicht kennt, läuft nie ungesehen.
func TestUnbekannteBeschreibungWirdErstGezeigt(t *testing.T) {
	direkt := modellAufruf{"erp_list_things", `{"q":"` + secret + `"}`}
	for _, tc := range []struct {
		name  string
		erst  []modellAufruf
		calls int
	}{
		{"über werkzeug_aufrufen", []modellAufruf{aufruf}, 1},
		{"direkt beim Namen", []modellAufruf{direkt}, 1},
		{"Suche und Aufruf in einer Antwort", []modellAufruf{suche, aufruf}, 1},
	} {
		for _, protocol := range protokoll {
			t.Run(tc.name+"/"+protocol, func(t *testing.T) {
				f := &fakeCore{list: grosseListe(250), model: skript(protocol, tc.erst, []modellAufruf{aufruf})}
				out, line := laufe(t, protocol, f, nil)
				end(t, out, "ok", 3)
				if f.calls != tc.calls || line["tool_calls"] != float64(tc.calls) {
					t.Fatalf("Kern-Aufrufe %d, %v", f.calls, line)
				}
				if !strings.Contains(jsonText(f.requests[1]), "Lists things.") {
					t.Fatal("Beschreibung fehlt")
				}
			})
		}
	}
}

// Nach der Beschreibung geht auch der direkte Aufruf beim Namen.
func TestDirekterAufrufNachDerSuche(t *testing.T) {
	f := &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{suche}, []modellAufruf{{"erp_list_things", `{"q":"` + secret + `"}`}})}
	out, _ := laufe(t, "anthropic", f, nil)
	end(t, out, "ok", 3)
	if f.calls != 1 {
		t.Fatal(f.calls)
	}
}

func TestAusserhalbDesProfils(t *testing.T) {
	t.Run("nicht zu finden", func(t *testing.T) {
		f := &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{{"werkzeuge_suchen", `{"suche":"admin_geheim"}`}})}
		out, _ := laufe(t, "anthropic", f, nil)
		end(t, out, "ok", 2)
		if !strings.Contains(jsonText(f.requests[1]["messages"]), "Kein Werkzeug gefunden") {
			t.Fatal(jsonText(f.requests[1]["messages"]))
		}
	})
	t.Run("über werkzeug_aufrufen", func(t *testing.T) {
		f := &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{{"werkzeug_aufrufen", `{"name":"admin_geheim","argumente":{}}`}})}
		out, line := laufe(t, "anthropic", f, nil)
		// Nichts ausgeführt und danach kein guter Schritt: Der Lauf gilt als gescheitert.
		end(t, out, "error", 2)
		if f.calls != 0 || line["tool_calls"] != float64(0) || strings.Contains(jsonText(line), "admin_geheim") {
			t.Fatal(line)
		}
	})
	// Das Modell sieht nicht mehr alle Namen: Ein Tippfehler darf keinen langen Lauf kosten.
	for _, p := range protokoll {
		t.Run("direkt, der Lauf geht weiter/"+p, func(t *testing.T) {
			f := &fakeCore{list: grosseListe(250), model: skript(p, []modellAufruf{suche, {"admin_geheim", `{}`}}, []modellAufruf{aufruf})}
			out, line := laufe(t, p, f, nil)
			end(t, out, "ok", 3)
			if f.calls != 1 || line["tool_calls"] != float64(1) || strings.Contains(jsonText(line), "admin_geheim") ||
				!strings.Contains(jsonText(f.requests[1]), "gibt es in diesem Lauf nicht") {
				t.Fatal(line)
			}
		})
	}
	t.Run("kein gültiger Name weist die ganze Antwort ab", func(t *testing.T) {
		f := &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{suche, {"x y", `{}`}})}
		out, _ := laufe(t, "anthropic", f, nil)
		end(t, out, "error", 1)
		if f.calls != 0 || len(f.requests) != 1 {
			t.Fatal("Antwort nicht abgewiesen")
		}
	})
	// Die zwei Läufer-Werkzeuge sind über werkzeug_aufrufen nicht erreichbar.
	t.Run("keine Schachtelung", func(t *testing.T) {
		f := &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{{"werkzeug_aufrufen", `{"name":"werkzeug_aufrufen","argumente":{}}`}})}
		out, _ := laufe(t, "anthropic", f, nil)
		end(t, out, "error", 2)
		if f.calls != 0 {
			t.Fatal(f.calls)
		}
	})
}

func TestUngueltigeEingabenDerLaeuferWerkzeuge(t *testing.T) {
	for _, c := range []modellAufruf{
		{"werkzeuge_suchen", `{"suche":7}`},
		{"werkzeug_aufrufen", `{}`}, {"werkzeug_aufrufen", `{"name":["erp_list_things"]}`},
		{"werkzeug_aufrufen", `{"name":"erp_list_things","argumente":"text"}`}, {"werkzeug_aufrufen", `{"name":"erp_list_things","argumente":[1]}`},
	} {
		t.Run(c.name+c.args, func(t *testing.T) {
			f := &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{suche}, []modellAufruf{c})}
			out, line := laufe(t, "anthropic", f, nil)
			end(t, out, "error", 3)
			if f.calls != 0 || line["tool_calls"] != float64(0) || !strings.Contains(jsonText(f.requests[2]["messages"]), `is_error":true`) {
				t.Fatal(line)
			}
		})
	}
}

// Ohne Suchwort kommen alle Namen des Laufs; ein Aufruf danach liefert erst die Beschreibung.
func TestSucheOhneWortNenntAlleNamen(t *testing.T) {
	for _, args := range []string{`{}`, `{"suche":""}`, `{"suche":"  "}`} {
		t.Run(args, func(t *testing.T) {
			f := &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{{"werkzeuge_suchen", args}}, []modellAufruf{aufruf})}
			out, _ := laufe(t, "anthropic", f, nil)
			end(t, out, "error", 3)
			namen := jsonText(f.requests[1]["messages"])
			if strings.Count(namen, "crm_filler_") != 247 || !strings.Contains(namen, "erp_list_things") || strings.Contains(namen, "memory_read") {
				t.Fatal(namen)
			}
			if strings.Contains(namen, "eingabeschema") || strings.Contains(namen, "Filler tool") {
				t.Fatal("Beschreibungen in der Namensliste")
			}
			if f.calls != 0 || !strings.Contains(jsonText(f.requests[2]["messages"]), "Lists things.") {
				t.Fatal("ohne bekannte Beschreibung ausgeführt, oder sie kam nicht")
			}
		})
	}
}

// Die Suche kostet einen Schritt, aber keinen Werkzeugaufruf; echte Aufrufe zählen weiter.
func TestNachladenGrenzen(t *testing.T) {
	f := &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{suche}, []modellAufruf{aufruf}, []modellAufruf{aufruf})}
	out, _ := laufe(t, "anthropic", f, func(a *Arguments) { a.Limits.ToolCalls = 1 })
	end(t, out, "limit", 3)
	if f.calls != 1 {
		t.Fatal(f.calls)
	}
	f = &fakeCore{list: grosseListe(250), model: skript("anthropic", []modellAufruf{suche}, []modellAufruf{suche}, []modellAufruf{suche})}
	out, _ = laufe(t, "anthropic", f, func(a *Arguments) { a.Limits.Steps = 2 })
	end(t, out, "limit", 2)
}

// Heißt ein Werkzeug des Kerns wie eines des Läufers, startet der Lauf nicht.
func TestNamensgleichheitWirdAbgewiesen(t *testing.T) {
	for _, name := range []string{"werkzeuge_suchen", "werkzeug_aufrufen"} {
		f := &fakeCore{list: grosseListe(250, name), model: skript("anthropic")}
		out, _ := laufe(t, "anthropic", f, nil)
		end(t, out, "error", 0)
		if len(f.requests) != 0 {
			t.Fatal("Modell gefragt")
		}
	}
}

func TestLaeuferMeldetMaxTools(t *testing.T) {
	r, _, _ := setup(t, &fakeCore{})
	if got := string(runnerReport(t, r.Handler())["max_tools"]); got != "1000" {
		t.Fatal(got)
	}
}
