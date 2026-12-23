package openairesponses

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Die Goldens unter contract/proposed/ sind aus dem SDK-Typ abgeleitet, nicht live
// mitgeschnitten (JanuaPort/januaport#1846). Sie tragen das in `_quelle`.
func golden(t *testing.T, name string) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("../../contract/proposed/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		t.Fatal("golden is not JSON: " + name)
	}
	if !strings.Contains(string(m["_quelle"]), "nicht live") {
		t.Fatalf("%s: _quelle muss „nicht live“ nennen", name)
	}
	return m
}

func goldenBody(t *testing.T, name string) json.RawMessage {
	t.Helper()
	var body json.RawMessage
	if json.Unmarshal(golden(t, name)["body"], &body) != nil {
		t.Fatal(name)
	}
	return body
}

func equalJSON(t *testing.T, a, b []byte) {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil || !reflect.DeepEqual(x, y) {
		t.Fatalf("JSON mismatch\n%s\n%s", a, b)
	}
}

func tools() []Tool {
	return []Tool{{Type: "function", Name: "erp_list_things", Description: "Lists things.", Parameters: json.RawMessage(`{"type":"object"}`)}}
}

func TestRequestFormMatchesGolden(t *testing.T) {
	b, err := json.Marshal(NewRequest("Prüfe Rechnungen.", "Prüfe die Rechnungen von heute.", tools(), 8192))
	if err != nil {
		t.Fatal(err)
	}
	var want struct{ Body json.RawMessage }
	_ = json.Unmarshal(mustRead(t, "model_request_openai_responses.json"), &want)
	equalJSON(t, b, want.Body)
	if err := Validate(b); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../contract/proposed/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Der Kern setzt store und include fest und weist jedes andere Feld ab: Der Läufer sendet
// sie nie, auch nicht leer, und nie einen Zustandsverweis.
func TestRequestNeverCarriesCoreOwnedOrStateFields(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tools []Tool
	}{{"mit Werkzeugen", tools()}, {"ohne Werkzeuge", nil}} {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := json.Marshal(NewRequest("a", "b", tc.tools, 100))
			var m map[string]json.RawMessage
			_ = json.Unmarshal(b, &m)
			for _, k := range []string{"store", "include", "reasoning", "previous_response_id", "conversation", "background", "prompt", "model", "stream", "parallel_tool_calls", "temperature", "metadata"} {
				if _, has := m[k]; has {
					t.Errorf("%s gesendet", k)
				}
			}
			_, hasTools := m["tools"]
			_, hasChoice := m["tool_choice"]
			if hasTools != (len(tc.tools) > 0) || hasChoice != hasTools {
				t.Errorf("tools=%v tool_choice=%v bei %d Werkzeugen", hasTools, hasChoice, len(tc.tools))
			}
			for _, k := range []string{"input", "instructions", "max_output_tokens"} {
				if _, has := m[k]; !has {
					t.Errorf("%s fehlt", k)
				}
			}
		})
	}
}

func TestToolsAreFlat(t *testing.T) {
	b, _ := json.Marshal(NewRequest("a", "b", tools(), 100))
	var m struct{ Tools []map[string]json.RawMessage }
	_ = json.Unmarshal(b, &m)
	got := map[string]bool{}
	for k := range m.Tools[0] {
		got[k] = true
	}
	if !reflect.DeepEqual(got, map[string]bool{"type": true, "name": true, "description": true, "parameters": true, "strict": true}) {
		t.Fatalf("Werkzeug nicht flach: %v", got)
	}
	if string(m.Tools[0]["strict"]) != "false" {
		t.Fatalf("Werkzeug nicht flach: %v", got)
	}
	if _, nested := m.Tools[0]["function"]; nested {
		t.Fatal("Chat-Form")
	}
}

func req(extra string) string {
	user := `{"type":"message","role":"user","content":[{"type":"input_text","text":"Aufgabe"}]}`
	return `{"input":[` + user + `],"instructions":"x","tools":[{"type":"function","name":"t","description":"d","parameters":{"type":"object"}}],"tool_choice":"auto","max_output_tokens":100` + extra + `}`
}

func withInput(items ...string) string {
	return `{"input":[` + strings.Join(items, ",") + `],"max_output_tokens":100}`
}

const (
	userItem   = `{"type":"message","role":"user","content":[{"type":"input_text","text":"Aufgabe"}]}`
	reasonItem = `{"id":"rs_1","type":"reasoning","summary":[],"encrypted_content":"gAAAA==","status":"completed"}`
	callItem   = `{"id":"fc_1","type":"function_call","call_id":"call_1","name":"t","arguments":"{}","status":"completed"}`
	outItem    = `{"type":"function_call_output","call_id":"call_1","output":"ok"}`
	msgItem    = `{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"fertig","annotations":[]}]}`
)

func TestValidateAcceptsTheRunnerVocabulary(t *testing.T) {
	for name, body := range map[string]string{
		"nur Aufgabe":            req(""),
		"phase commentary":       withInput(userItem, `{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"x"}]}`),
		"phase final_answer":     withInput(userItem, `{"type":"message","id":"m","role":"assistant","status":"completed","phase":"final_answer","content":[{"type":"output_text","text":"x"}]}`),
		"Werkzeug strict false":  strings.Replace(req(""), `"description":"d"`, `"description":"d","strict":false`, 1),
		"ganze Runde":            withInput(userItem, reasonItem, callItem, outItem, msgItem),
		"Reasoning mit Summary":  withInput(userItem, `{"id":"rs_1","type":"reasoning","summary":[{"type":"summary_text","text":"s"}],"content":[{"type":"reasoning_text","text":"c"}],"encrypted_content":"x","status":"completed"}`),
		"Aufruf ohne id":         withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":"{}"}`, outItem),
		"direkter caller":        withInput(userItem, `{"type":"function_call","call_id":"call_1","name":"t","arguments":"{}","caller":{"type":"direct"}}`, outItem),
		"Refusal-Teil":           withInput(userItem, `{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"nein"}]}`),
		"output_text ohne Liste": withInput(userItem, `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"x"}]}`),
		"leere logprobs":         withInput(userItem, `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"x","annotations":[],"logprobs":[]}]}`),
	} {
		t.Run(name, func(t *testing.T) {
			if err := Validate([]byte(body)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestValidateRejects(t *testing.T) {
	for name, body := range map[string]string{
		"kein JSON-Objekt":         `[]`,
		"store":                    req(`,"store":false`),
		"include":                  req(`,"include":["reasoning.encrypted_content"]`),
		"reasoning":                req(`,"reasoning":{"effort":"low"}`),
		"previous_response_id":     req(`,"previous_response_id":"resp_1"`),
		"conversation":             req(`,"conversation":"conv_1"`),
		"background":               req(`,"background":true`),
		"prompt":                   req(`,"prompt":{"id":"p"}`),
		"context_management":       req(`,"context_management":[]`),
		"prompt_cache_options":     req(`,"prompt_cache_options":{"comparison_response_id":"resp_1"}`),
		"metadata":                 req(`,"metadata":{}`),
		"parallel_tool_calls":      req(`,"parallel_tool_calls":true`),
		"model":                    req(`,"model":"gpt"`),
		"stream":                   req(`,"stream":true`),
		"Chat-Feld messages":       req(`,"messages":[]`),
		"max_tokens":               req(`,"max_tokens":5`),
		"max_output_tokens fehlt":  `{"input":[` + userItem + `]}`,
		"max_output_tokens null":   `{"input":[` + userItem + `],"max_output_tokens":null}`,
		"max_output_tokens 0":      `{"input":[` + userItem + `],"max_output_tokens":0}`,
		"max_output_tokens neg":    `{"input":[` + userItem + `],"max_output_tokens":-1}`,
		"max_output_tokens Text":   `{"input":[` + userItem + `],"max_output_tokens":"100"}`,
		"max_output_tokens Bruch":  `{"input":[` + userItem + `],"max_output_tokens":1.5}`,
		"tool_choice Objekt":       strings.Replace(req(""), `"tool_choice":"auto"`, `"tool_choice":{"type":"function","name":"t"}`, 1),
		"tool_choice required":     strings.Replace(req(""), `"tool_choice":"auto"`, `"tool_choice":"required"`, 1),
		"tool_choice none":         strings.Replace(req(""), `"tool_choice":"auto"`, `"tool_choice":"none"`, 1),
		"tool_choice allowed":      strings.Replace(req(""), `"tool_choice":"auto"`, `"tool_choice":{"type":"allowed_tools","mode":"auto","tools":[]}`, 1),
		"Werkzeug mcp":             strings.Replace(req(""), `{"type":"function","name":"t","description":"d","parameters":{"type":"object"}}`, `{"type":"mcp","server_label":"x","server_url":"https://x"}`, 1),
		"Werkzeug web_search":      strings.Replace(req(""), `{"type":"function","name":"t","description":"d","parameters":{"type":"object"}}`, `{"type":"web_search"}`, 1),
		"Werkzeug custom":          strings.Replace(req(""), `{"type":"function","name":"t","description":"d","parameters":{"type":"object"}}`, `{"type":"custom","name":"t"}`, 1),
		"Werkzeug Chat-Form":       strings.Replace(req(""), `{"type":"function","name":"t","description":"d","parameters":{"type":"object"}}`, `{"type":"function","function":{"name":"t","parameters":{}}}`, 1),
		"Werkzeug strict":          strings.Replace(req(""), `"description":"d"`, `"description":"d","strict":true`, 1),
		"phase an user":            withInput(`{"type":"message","role":"user","phase":"commentary","content":[{"type":"input_text","text":"x"}]}`),
		"phase an function_call":   withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","phase":"commentary"}`, outItem),
		"phase null":               withInput(userItem, `{"type":"message","role":"assistant","phase":null,"content":[{"type":"output_text","text":"x"}]}`),
		"phase final":              withInput(userItem, `{"type":"message","role":"assistant","phase":"final","content":[{"type":"output_text","text":"x"}]}`),
		"phase Zahl":               withInput(userItem, `{"type":"message","role":"assistant","phase":1,"content":[{"type":"output_text","text":"x"}]}`),
		"Werkzeug strict null":     strings.Replace(req(""), `"description":"d"`, `"description":"d","strict":null`, 1),
		"Werkzeug strict Text":     strings.Replace(req(""), `"description":"d"`, `"description":"d","strict":"false"`, 1),
		"Werkzeug defer_loading":   strings.Replace(req(""), `"description":"d"`, `"description":"d","defer_loading":true`, 1),
		"Werkzeug allowed_callers": strings.Replace(req(""), `"description":"d"`, `"description":"d","allowed_callers":["direct"]`, 1),
		"Werkzeug output_schema":   strings.Replace(req(""), `"description":"d"`, `"description":"d","output_schema":{}`, 1),
		"Werkzeug ohne Namen":      strings.Replace(req(""), `"name":"t"`, `"name":""`, 1),
		"Werkzeug ohne Schema":     strings.Replace(req(""), `"parameters":{"type":"object"}`, `"parameters":null`, 1),
		"tools null":               strings.Replace(req(""), `"tools":[{"type":"function","name":"t","description":"d","parameters":{"type":"object"}}]`, `"tools":null`, 1),
		"tool_choice ohne tools":   `{"input":[` + userItem + `],"tool_choice":"auto","max_output_tokens":100}`,
		"input fehlt":              `{"max_output_tokens":100}`,
		"input leer":               withInput(),
		"input Text":               `{"input":"hallo","max_output_tokens":100}`,
		"item_reference":           withInput(userItem, `{"type":"item_reference","id":"rs_1"}`),
		"unbekannter Typ":          withInput(userItem, `{"type":"web_search_call","id":"ws_1","status":"completed"}`),
		"Typ fehlt":                withInput(userItem, `{"id":"x"}`),
		"Rolle system":             withInput(`{"type":"message","role":"system","content":[{"type":"input_text","text":"x"}]}`),
		"Rolle developer":          withInput(`{"type":"message","role":"developer","content":[{"type":"input_text","text":"x"}]}`),
		"input_image":              withInput(`{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AAAA"}]}`),
		"input_file":               withInput(`{"type":"message","role":"user","content":[{"type":"input_file","file_id":"file_1"}]}`),
		"Nutzer mit output_text":   withInput(`{"type":"message","role":"user","content":[{"type":"output_text","text":"x"}]}`),
		"Assistent input_text":     withInput(userItem, `{"type":"message","role":"assistant","content":[{"type":"input_text","text":"x"}]}`),
		"Annotationen":             withInput(userItem, `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"x","annotations":[{"type":"url_citation","url":"https://x"}]}]}`),
		"logprobs gefüllt":         withInput(userItem, `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"x","annotations":[],"logprobs":[{"token":"a"}]}]}`),
		"message Zusatzfeld":       withInput(userItem, `{"type":"message","role":"assistant","phase":"x","content":[{"type":"output_text","text":"x"}]}`),
		"Teil Zusatzfeld":          withInput(`{"type":"message","role":"user","content":[{"type":"input_text","text":"x","cache":true}]}`),
		"Inhalt als Text":          withInput(`{"type":"message","role":"user","content":"x"}`),
		"Aufruf namespace":         withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","namespace":"n"}`),
		"Aufruf async":             withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","async":true}`),
		"Aufruf Programm-caller":   withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","caller":{"type":"program","caller_id":"p"}}`),
		"Aufruf caller + Feld":     withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","caller":{"type":"direct","x":1}}`),
		"Aufruf ohne call_id":      withInput(userItem, `{"type":"function_call","name":"t","arguments":"{}"}`),
		"Aufruf ohne Namen":        withInput(userItem, `{"type":"function_call","call_id":"c","arguments":"{}"}`),
		"Aufruf arguments Objekt":  withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":{}}`),
		"Aufruf Zusatzfeld":        withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","extra":1}`),
		"Aufruf status fremd":      withInput(userItem, `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","status":"queued"}`),
		"Ergebnis ohne call_id":    withInput(userItem, `{"type":"function_call_output","output":"x"}`),
		"Ergebnis Teile-Liste":     withInput(userItem, `{"type":"function_call_output","call_id":"c","output":[{"type":"input_text","text":"x"}]}`),
		"Ergebnis Bild-URL":        withInput(userItem, `{"type":"function_call_output","call_id":"c","output":[{"type":"input_image","image_url":"https://x/y.png"}]}`),
		"Ergebnis file_id":         withInput(userItem, `{"type":"function_call_output","call_id":"c","output":[{"type":"input_image","file_id":"file_1"}]}`),
		"Ergebnis input_file":      withInput(userItem, `{"type":"function_call_output","call_id":"c","output":[{"type":"input_file","file_id":"file_1"}]}`),
		"Ergebnis Zusatzfeld":      withInput(userItem, `{"type":"function_call_output","call_id":"c","output":"x","name":"t"}`),
		"Reasoning ohne id":        withInput(userItem, `{"type":"reasoning","summary":[],"encrypted_content":"x"}`),
		"Reasoning Zusatzfeld":     withInput(userItem, `{"id":"rs_1","type":"reasoning","summary":[],"foo":"x"}`),
		"Reasoning summary fremd":  withInput(userItem, `{"id":"rs_1","type":"reasoning","summary":[{"type":"other","text":"x"}]}`),
		"Reasoning content fremd":  withInput(userItem, `{"id":"rs_1","type":"reasoning","summary":[],"content":[{"type":"other","text":"x"}]}`),
		"Reasoning encrypted Zahl": withInput(userItem, `{"id":"rs_1","type":"reasoning","summary":[],"encrypted_content":5}`),
		"Reasoning status fremd":   withInput(userItem, `{"id":"rs_1","type":"reasoning","summary":[],"status":"queued"}`),
	} {
		t.Run(name, func(t *testing.T) {
			if err := Validate([]byte(body)); err == nil {
				t.Fatal("accepted: " + body)
			}
		})
	}
}

func TestEncryptedReasoningSurvivesRoundTrip(t *testing.T) {
	var envelope struct{ Response json.RawMessage }
	_ = json.Unmarshal(goldenBody(t, "model_response_openai_responses_tools.json"), &envelope)
	parsed, err := ParseResponse(envelope.Response)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Output) != 2 || len(parsed.Calls) != 1 {
		t.Fatalf("%+v", parsed)
	}
	r := NewRequest("Prüfe Rechnungen.", "Prüfe die Rechnungen von heute.", tools(), 8147)
	r.Input = append(r.Input, parsed.Output...)
	r.Input = append(r.Input, ToolResult(parsed.Calls[0].ID, json.RawMessage(`{"content":[{"type":"text","text":"CANARY-content-1099"}]}`)))
	b, _ := json.Marshal(r)
	if err := Validate(b); err != nil {
		t.Fatal(err)
	}
	equalJSON(t, b, goldenBody(t, "model_request_openai_responses_round2.json"))
	// Der Blob geht byte-gleich zurück, nicht nur inhaltsgleich.
	var sent struct{ Input []map[string]any }
	_ = json.Unmarshal(b, &sent)
	if sent.Input[1]["encrypted_content"] != "gAAAAABp-SDK-abgeleitet-nicht-live_AAAA==" || sent.Input[1]["id"] != "rs_0001" || sent.Input[1]["status"] != "completed" || sent.Input[2]["id"] != "fc_0001" {
		t.Fatalf("Reasoning oder Aufruf verändert: %v", sent.Input)
	}
}

func resp(status, details, output string) string {
	return `{"status":"` + status + `","incomplete_details":` + details + `,"output":[` + output + `]}`
}

func TestParseResponse(t *testing.T) {
	for _, tc := range []struct {
		name, body, status, reason, text string
		items, calls                     int
	}{
		{"Text", resp("completed", "null", msgItem), "completed", "", "fertig", 1, 0},
		{"Text aus mehreren Teilen", resp("completed", "null", `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"a"},{"type":"output_text","text":"b"}]}`), "completed", "", "ab", 1, 0},
		{"Aufruf", resp("completed", "null", reasonItem+","+callItem), "completed", "", "", 2, 1},
		{"zwei Aufrufe", resp("completed", "null", callItem+","+strings.Replace(strings.Replace(callItem, "call_1", "call_2", 1), "fc_1", "fc_2", 1)), "completed", "", "", 2, 2},
		{"incomplete Tokens", resp("incomplete", `{"reason":"max_output_tokens"}`, callItem), "incomplete", "max_output_tokens", "", 0, 0},
		{"incomplete Filter", resp("incomplete", `{"reason":"content_filter"}`, ""), "incomplete", "content_filter", "", 0, 0},
		{"incomplete ohne Grund", resp("incomplete", `null`, ""), "incomplete", "", "", 0, 0},
		{"incomplete mit unbekanntem Item", resp("incomplete", `{"reason":"max_output_tokens"}`, `{"type":"web_search_call"}`), "incomplete", "max_output_tokens", "", 0, 0},
		{"failed", `{"status":"failed","error":{"code":"server_error","message":"CANARY"},"output":[]}`, "failed", "", "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseResponse([]byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tc.status || got.IncompleteReason != tc.reason || got.Text != tc.text || len(got.Output) != tc.items || len(got.Calls) != tc.calls {
				t.Fatalf("%+v", got)
			}
			if strings.Contains(got.IncompleteReason+got.Status, "CANARY") {
				t.Fatal("Anbietertext übernommen")
			}
		})
	}
}

func TestParseResponseKeepsItemsUnchanged(t *testing.T) {
	got, err := ParseResponse([]byte(resp("completed", "null", reasonItem+","+callItem+","+msgItem)))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{reasonItem, callItem, msgItem} {
		if string(got.Output[i]) != want {
			t.Fatalf("Item %d verändert: %s", i, got.Output[i])
		}
	}
	if got.Calls[0] != (Call{ID: "call_1", Name: "t", Arguments: "{}"}) {
		t.Fatalf("%+v", got.Calls[0])
	}
}

func TestParseResponseUnknownOrUnsafeItem(t *testing.T) {
	for name, item := range map[string]string{
		"unbekannter Typ":      `{"type":"web_search_call","id":"ws_1","status":"completed"}`,
		"mcp_call":             `{"type":"mcp_call","id":"m","name":"x","arguments":"{}"}`,
		"computer_call":        `{"type":"computer_call","id":"c"}`,
		"Typ fehlt":            `{"id":"x"}`,
		"namespace":            `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","namespace":"n"}`,
		"async":                `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","async":true}`,
		"Programm-caller":      `{"type":"function_call","call_id":"c","name":"t","arguments":"{}","caller":{"type":"program","caller_id":"p"}}`,
		"Annotationen":         `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"x","annotations":[{"type":"url_citation"}]}]}`,
		"Reasoning Zusatzfeld": `{"id":"rs_1","type":"reasoning","summary":[],"foo":1}`,
		"Item kein Objekt":     `"text"`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseResponse([]byte(resp("completed", "null", msgItem+","+item)))
			if !errors.Is(err, ErrItem) {
				t.Fatalf("want ErrItem, got %v", err)
			}
		})
	}
}

func TestParseResponseMalformedEnvelope(t *testing.T) {
	for name, body := range map[string]string{
		"kein JSON":                `nope`,
		"kein Objekt":              `[]`,
		"Status fehlt":             `{"output":[]}`,
		"Status unbekannt":         `{"status":"cancelled","output":[]}`,
		"in_progress":              `{"status":"in_progress","output":[]}`,
		"queued":                   `{"status":"queued","output":[]}`,
		"output fehlt":             `{"status":"completed"}`,
		"output kein Array":        `{"status":"completed","output":{}}`,
		"completed leer":           `{"status":"completed","output":[]}`,
		"Status fehlt mit Inhalt":  `{"output":[` + msgItem + `]}`,
		"cancelled mit Inhalt":     `{"status":"cancelled","output":[` + msgItem + `]}`,
		"in_progress mit Inhalt":   `{"status":"in_progress","output":[` + msgItem + `]}`,
		"Status in Großschreibung": `{"status":"Completed","output":[` + msgItem + `]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseResponse([]byte(body))
			if err == nil || errors.Is(err, ErrItem) {
				t.Fatalf("want plain error, got %v", err)
			}
		})
	}
}

func TestToolResult(t *testing.T) {
	for name, tc := range map[string]struct{ raw, wantOutput string }{
		"Text":         {`{"content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}`, "a\nb"},
		"strukturiert": {`{"content":[{"type":"text","text":"a"}],"structuredContent":{"n":1}}`, "a\n{\"n\":1}"},
		"Bild":         {`{"content":[{"type":"image","data":"AAAA","mimeType":"image/png"}]}`, "[Werkzeug-Inhalt in diesem Modell-Durchgang nicht darstellbar.]"},
		"leer":         {`{}`, "[Werkzeug-Inhalt in diesem Modell-Durchgang nicht darstellbar.]"},
	} {
		t.Run(name, func(t *testing.T) {
			item := ToolResult("call_9", json.RawMessage(tc.raw))
			var got map[string]any
			_ = json.Unmarshal(item, &got)
			if !reflect.DeepEqual(got, map[string]any{"type": "function_call_output", "call_id": "call_9", "output": tc.wantOutput}) {
				t.Fatalf("%s", item)
			}
			if err := Validate([]byte(withInput(userItem, item2(item)))); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func item2(raw json.RawMessage) string { return string(raw) }
