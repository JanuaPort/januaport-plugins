package anthropic

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestGoldenModelRequest(t *testing.T) {
	b, err := os.ReadFile("../../contract/golden/model_request.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ Body json.RawMessage }
	if err := json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	if err := Validate(fixture.Body); err != nil {
		t.Fatal(err)
	}
	var r Request
	if err := json.Unmarshal(fixture.Body, &r); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(r)
	var a, c any
	_ = json.Unmarshal(fixture.Body, &a)
	_ = json.Unmarshal(got, &c)
	if !reflect.DeepEqual(a, c) {
		t.Fatalf("golden roundtrip: %s", got)
	}
}

func TestForbiddenModelPayloads(t *testing.T) {
	base := `{"messages":[{"role":"user","content":"hello"}],"max_tokens":1024}`
	cases := []string{
		strings.Replace(base, `"max_tokens":1024`, `"max_tokens":1024,"model":"secret-model"`, 1),
		strings.Replace(base, `"max_tokens":1024`, `"max_tokens":1024,"stream":false`, 1),
		strings.Replace(base, `"max_tokens":1024`, `"max_tokens":1024,"tool_choice":{"type":"tool","name":"x"}`, 1),
		strings.Replace(base, `"max_tokens":1024`, `"max_tokens":1024,"tools":[{"type":"web_search_20250305","name":"web_search"}]`, 1),
		strings.Replace(base, `"content":"hello"`, `"content":"hello","name":"x"`, 1),
		strings.Replace(base, `"hello"`, `[{"type":"image","source":{"type":"url","url":"https://example.invalid/canary"}}]`, 1),
		strings.Replace(base, `"hello"`, `[{"type":"document","source":{"type":"url","url":"https://example.invalid/canary"}}]`, 1),
		strings.Replace(base, `"hello"`, `[{"type":"server_tool_use","name":"web_search"}]`, 1),
		strings.Replace(base, `"hello"`, `[{"type":"text","text":"hello","url":"https://example.invalid"}]`, 1),
		strings.Replace(base, `"hello"`, `[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"!invalid!"}}]`, 1),
		strings.Replace(base, `"hello"`, `[{"type":"image","source":{"type":"url","media_type":"image/png","data":"YQ=="}}]`, 1),
		strings.Replace(base, `"hello"`, `[{"type":"tool_use","name":"tool","input":{}}]`, 1),
		strings.Replace(base, `"hello"`, `[{"type":"tool_result","tool_use_id":"x","content":[{"type":"image","source":{"type":"url","url":"https://example.invalid/canary"}}]}]`, 1),
	}
	for i, b := range cases {
		if Validate([]byte(b)) == nil {
			t.Errorf("forbidden case %d accepted: %s", i, b)
		}
	}
}

func TestAllowedBase64Blocks(t *testing.T) {
	for _, tc := range []struct{ kind, media string }{{"image", "image/png"}, {"document", "application/pdf"}} {
		b := json.RawMessage(`[{"type":"` + tc.kind + `","source":{"type":"base64","media_type":"` + tc.media + `","data":"YQ=="}}]`)
		if e := ValidateContent(b); e != nil {
			t.Fatal(e)
		}
	}
}

func TestThinkingAndCache(t *testing.T) {
	raw := json.RawMessage(`[{"type":"thinking","thinking":"private","signature":"  signed\\nvalue  "},{"type":"redacted_thinking","data":"opaque=="},{"type":"tool_use","id":"one","name":"erp_list_things","input":{}}]`)
	req := NewRequest("instructions", "input", []Tool{{Name: "erp_list_things", InputSchema: json.RawMessage(`{"type":"object"}`)}}, 1024)
	req.Messages = append(req.Messages, Message{Role: "assistant", Content: raw})
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = Validate(b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(req.Messages[1].Content, raw) {
		t.Fatal("thinking changed")
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["model"] != nil || m["stream"] != nil || m["tool_choice"] != nil {
		t.Fatal("unexpected provider fields")
	}
	if !strings.Contains(string(req.System), `"cache_control":{"type":"ephemeral"}`) || req.Tools[0].CacheControl["type"] != "ephemeral" {
		t.Fatal("cache missing")
	}
}

func TestToolResultSanitization(t *testing.T) {
	for _, kind := range []string{"image", "document", "resource", "server_tool_use"} {
		raw := json.RawMessage(`{"content":[{"type":"` + kind + `","source":{"type":"url","url":"https://example.invalid/SECRET"}}]}`)
		b := ToolResult("one", raw)
		if strings.Contains(string(b), "SECRET") || !strings.Contains(string(b), Placeholder) {
			t.Fatalf("unsafe result: %s", b)
		}
		r := NewRequest("s", "i", nil, 1024)
		r.Messages = append(r.Messages, Message{Role: "user", Content: json.RawMessage("[" + string(b) + "]")})
		encoded, _ := json.Marshal(r)
		if err := Validate(encoded); err != nil {
			t.Fatal(err)
		}
	}
}

// Anthropic sends `caller` on every tool_use block since 10/2026 (#1099 live run).
// Only a direct call is allowed; programmatic callers need code execution, which the core rejects.
func TestToolUseCaller(t *testing.T) {
	block := func(extra string) json.RawMessage {
		return json.RawMessage(`[{"type":"tool_use","id":"toolu_1","name":"erp_list_things","input":{}` + extra + `}]`)
	}
	if e := ValidateContent(block(`,"caller":{"type":"direct"}`)); e != nil {
		t.Fatalf("direct caller rejected: %v", e)
	}
	for _, extra := range []string{
		`,"caller":{"type":"code_execution_20250825","tool_id":"srvtoolu_1"}`,
		`,"caller":{"type":"direct","tool_id":"x"}`,
		`,"caller":{}`,
		`,"caller":"direct"`,
		`,"caller":null`,
		`,"origin":{"type":"direct"}`,
	} {
		if ValidateContent(block(extra)) == nil {
			t.Errorf("accepted: %s", extra)
		}
	}
}

// JanuaPort/januaport#1786: structuredContent entfällt nur, wenn ein Textblock denselben
// JSON-Wert trägt. Sonst geht beides mit, es darf keine Information verloren gehen.
func TestToolResultStructuredContent(t *testing.T) {
	const doc = `{"a":1,"b":[true,null,"ä"]}`
	const spaced = "{\n  \"b\": [ true, null, \"\\u00e4\" ],\n  \"a\": 1\n}"
	const one = `{"n":1}`
	const big = `{"id":9007199254740993}`
	const bigOther = `{"id":9007199254740992}`
	const record = `{"id":7,"name":"x"}`
	const saved = "Satz gespeichert (ID 7)."
	const image = `{"type":"image","data":"AAAA","mimeType":"image/png"}`
	block := func(s string) string {
		b, _ := json.Marshal(map[string]string{"type": "text", "text": s})
		return string(b)
	}
	raw := func(structured string, isError bool, blocks []string) json.RawMessage {
		r := `{"content":[` + strings.Join(blocks, ",") + `]`
		if structured != "" {
			r += `,"structuredContent":` + structured
		}
		if isError {
			r += `,"isError":true`
		}
		return json.RawMessage(r + `}`)
	}
	text := func(s string) any { return map[string]any{"type": "text", "text": s} }
	png := map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": "AAAA"}}
	for _, tc := range []struct {
		name, structured string
		blocks           []string
		want             []any
		isError          bool
	}{
		{"nur Text", "", []string{block("a")}, []any{text("a")}, false},
		{"nur structured", one, []string{}, []any{text(one)}, false},
		{"gleich", doc, []string{block(doc)}, []any{text(doc)}, false},
		{"gleich, andere Reihenfolge und Leerraum", doc, []string{block(spaced)}, []any{text(spaced)}, false},
		{"Kurzfassung im Text", record, []string{block(saved)}, []any{text(saved), text(record)}, false},
		{"Text nennt anderen Wert", one, []string{block(`{"n":2}`)}, []any{text(`{"n":2}`), text(one)}, false},
		{"Text nennt nur einen Teil", record, []string{block(`{"id":7}`)}, []any{text(`{"id":7}`), text(record)}, false},
		{"Zahl in anderer Schreibweise", one, []string{block(`{"n":1.0}`)}, []any{text(`{"n":1.0}`), text(one)}, false},
		{"große Zahl gleich", big, []string{block(big)}, []any{text(big)}, false},
		{"große Zahl, letzte Stelle verschieden", big, []string{block(bigOther)}, []any{text(bigOther), text(big)}, false},
		{"JSON mit Nachsatz", one, []string{block(one + " ok")}, []any{text(one + " ok"), text(one)}, false},
		{"zwei JSON-Werte in einem Block", one, []string{block(one + one)}, []any{text(one + one), text(one)}, false},
		{"leerer Text", one, []string{block("")}, []any{text(""), text(one)}, false},
		{"einer von mehreren Blöcken ist gleich", one, []string{block("Hinweis"), block(one)}, []any{text("Hinweis"), text(one)}, false},
		{"mehrere Blöcke, keiner gleich", one, []string{block("a"), block("b")}, []any{text("a"), text("b"), text(one)}, false},
		{"Bild und structured", one, []string{image}, []any{png, text(one)}, false},
		{"Bild, gleicher Text", one, []string{image, block(one)}, []any{png, text(one)}, false},
		{"fremder Block", one, []string{`{"type":"resource"}`}, []any{text(Placeholder), text(one)}, false},
		{"isError mit Kurzfassung", one, []string{block("Fehler")}, []any{text("Fehler"), text(one)}, true},
		{"isError mit gleichem Text", one, []string{block(one)}, []any{text(one)}, true},
		{"isError nur structured", one, []string{}, []any{text(one)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := ToolResult("one", raw(tc.structured, tc.isError, tc.blocks))
			var got map[string]any
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"type": "tool_result", "tool_use_id": "one", "content": tc.want, "is_error": tc.isError}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s", b)
			}
		})
	}
}

// cacheMarks nennt die Stellen mit Marke: "tools", "system" oder "messages[i]".
func cacheMarks(t *testing.T, r Request) []string {
	t.Helper()
	marks := []string{}
	for _, tool := range r.Tools {
		if tool.CacheControl != nil {
			marks = append(marks, "tools")
		}
	}
	if strings.Contains(string(r.System), "cache_control") {
		marks = append(marks, "system")
	}
	for i, m := range r.Messages {
		var blocks []map[string]json.RawMessage
		_ = json.Unmarshal(m.Content, &blocks)
		for j, b := range blocks {
			if b["cache_control"] == nil {
				continue
			}
			if j != len(blocks)-1 || string(b["cache_control"]) != `{"type":"ephemeral"}` {
				t.Fatalf("Marke an falscher Stelle: %s", m.Content)
			}
			marks = append(marks, fmt.Sprintf("messages[%d]", i))
		}
	}
	return marks
}

// JanuaPort/januaport#2393: Die Marke wandert mit, die vorige bleibt als Lesestelle stehen.
func TestHistoryCacheMarksMove(t *testing.T) {
	r := NewRequest("s", "i", []Tool{{Name: "a", InputSchema: json.RawMessage(`{}`)}, {Name: "b", InputSchema: json.RawMessage(`{}`)}}, 1024)
	want := [][]string{
		{"tools", "system", "messages[0]"},
		{"tools", "system", "messages[0]", "messages[2]"},
		{"tools", "system", "messages[2]", "messages[4]"},
		{"tools", "system", "messages[4]", "messages[6]"},
	}
	for step, marks := range want {
		before, _ := json.Marshal(r)
		sent := r.WithHistoryCache()
		if got := cacheMarks(t, sent); !reflect.DeepEqual(got, marks) {
			t.Fatalf("Schritt %d: %v, erwartet %v", step+1, got, marks)
		}
		if b, _ := json.Marshal(sent); Validate(b) != nil {
			t.Fatalf("Schritt %d: eigene Prüfung lehnt ab: %s", step+1, b)
		}
		if after, _ := json.Marshal(r); string(after) != string(before) {
			t.Fatalf("Schritt %d: die Historie selbst wurde verändert", step+1)
		}
		thinking := json.RawMessage(`[{"type":"thinking","thinking":"","signature":"  s==  "},{"type":"tool_use","id":"one","name":"a","input":{}},{"type":"tool_use","id":"two","name":"b","input":{}}]`)
		one, two := ToolResult("one", json.RawMessage(`{"content":[]}`)), ToolResult("two", json.RawMessage(`{"content":[]}`))
		r.Messages = append(r.Messages, Message{Role: "assistant", Content: thinking},
			Message{Role: "user", Content: json.RawMessage("[" + string(one) + "," + string(two) + "]")})
	}
	sent := r.WithHistoryCache()
	for i := 1; i < len(sent.Messages); i += 2 {
		if string(sent.Messages[i].Content) != string(r.Messages[i].Content) {
			t.Fatal("Antwort des Modells verändert")
		}
	}
}

func TestHistoryCacheWithoutTools(t *testing.T) {
	if got := cacheMarks(t, NewRequest("s", "i", nil, 1024).WithHistoryCache()); !reflect.DeepEqual(got, []string{"system", "messages[0]"}) {
		t.Fatal(got)
	}
}
