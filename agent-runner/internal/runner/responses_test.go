package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

// JanuaPort/januaport#1846: Protokoll openai-responses. Alle Antworten hier sind aus dem
// SDK-Typ abgeleitet (openai-python types/responses), nicht live mitgeschnitten.

const (
	respReasoning = `{"id":"rs_0001","type":"reasoning","summary":[],"encrypted_content":"gAAAAABp-SDK-abgeleitet-nicht-live_AAAA==","status":"completed"}`
	respMessage   = `{"id":"msg_0001","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"fertig","annotations":[]}]}`
)

func respCall(n int, arguments string) string {
	args, _ := json.Marshal(arguments)
	return fmt.Sprintf(`{"id":"fc_%04d","type":"function_call","call_id":"call_%04d","name":"erp_list_things","arguments":%s,"status":"completed"}`, n, n, args)
}

func responsesReply(w http.ResponseWriter, status, details, output string, tokensOut int) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"response": map[string]any{"id": "resp_1", "object": "response", "status": status, "incomplete_details": json.RawMessage(details), "error": nil, "output": json.RawMessage("[" + output + "]"),
			"usage": map[string]any{"input_tokens": 100, "output_tokens": 77, "input_tokens_details": map[string]int{"cached_tokens": 0}, "output_tokens_details": map[string]int{"reasoning_tokens": 5}}},
		"usage": map[string]int{"tokens_in": 100, "tokens_out": tokensOut},
	})
}

func responsesRequest(t *testing.T) fixture {
	t.Helper()
	q := requestFixture(t)
	q.Arguments.Model.Protocol = "openai-responses"
	return q
}

func keysOf(m map[string]any) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestResponsesRequestShapeAtAdapter(t *testing.T) {
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		responsesReply(w, "completed", "null", respMessage, 1)
	}}
	r, _, _ := setup(t, f)
	q := responsesRequest(t)
	q.Arguments.Limits.TokensOut = 60000
	_, out := invoke(t, r, context.Background(), q, nil)
	end(t, out, "ok", 1)
	req := f.requests[0]
	for _, k := range []string{"store", "include", "reasoning", "previous_response_id", "conversation", "background", "prompt", "model", "stream", "messages", "max_tokens", "max_completion_tokens", "parallel_tool_calls"} {
		if _, has := req[k]; has {
			t.Errorf("%s gesendet", k)
		}
	}
	want := map[string]bool{"input": true, "instructions": true, "tools": true, "tool_choice": true, "max_output_tokens": true}
	for _, k := range keysOf(req) {
		if !want[k] {
			t.Errorf("unerwartetes Feld %s", k)
		}
		delete(want, k)
	}
	if len(want) > 0 {
		t.Errorf("fehlt: %v", want)
	}
	if req["tool_choice"] != "auto" || req["max_output_tokens"] != float64(MaxTokensPerAnswer) || req["instructions"] != mitDatenSatz(q.Arguments.Instructions) {
		t.Fatalf("%v", req)
	}
	tool := req["tools"].([]any)[0].(map[string]any)
	if tool["type"] != "function" || tool["name"] != "erp_list_things" || tool["description"] != "Lists things." || tool["function"] != nil || tool["strict"] != false || len(tool) != 5 {
		t.Fatalf("Werkzeug nicht flach: %v", tool)
	}
	input := req["input"].([]any)
	first := input[0].(map[string]any)
	part := first["content"].([]any)[0].(map[string]any)
	if len(input) != 1 || first["type"] != "message" || first["role"] != "user" || part["type"] != "input_text" || part["text"] != q.Arguments.Input {
		t.Fatalf("input: %v", input)
	}
}

func TestResponsesLoopReasoningReturnsUnchangedAtAdapter(t *testing.T) {
	call := respCall(1, `{"q":"`+secret+`"}`)
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		if n == 1 {
			responsesReply(w, "completed", "null", respReasoning+","+call, 10)
			return
		}
		responsesReply(w, "completed", "null", respMessage, 5)
	}}
	r, _, logs := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "ok", 2)
	if !strings.Contains(string(out), `"text":"fertig"`) || f.calls != 1 || len(f.requests) != 2 {
		t.Fatalf("calls=%d requests=%d: %s", f.calls, len(f.requests), out)
	}
	input := f.requests[1]["input"].([]any)
	if len(input) != 4 {
		t.Fatalf("Historie: %v", input)
	}
	// Reihenfolge und Inhalt der Items: unverändert, mit id/status/encrypted_content.
	for i, want := range map[int]string{1: respReasoning, 2: call} {
		got, _ := json.Marshal(input[i])
		equalJSON(t, got, []byte(want))
	}
	if input[1].(map[string]any)["encrypted_content"] != "gAAAAABp-SDK-abgeleitet-nicht-live_AAAA==" {
		t.Fatal("encrypted_content verändert")
	}
	result := input[3].(map[string]any)
	if result["type"] != "function_call_output" || result["call_id"] != "call_0001" || result["output"] != secret || len(result) != 3 {
		t.Fatalf("Ergebnis: %v", result)
	}
	if strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), "gAAAA") || strings.Contains(string(out), "gAAAA") {
		t.Fatal("Inhalt in Protokoll oder Ergebnis")
	}
	// Das Restbudget zieht den äußeren Verbrauch ab.
	if f.requests[1]["max_output_tokens"] != float64(MaxTokensPerAnswer) {
		t.Fatalf("%v", f.requests[1]["max_output_tokens"])
	}
}

func TestResponsesMultipleCallsInOneAnswerAtAdapter(t *testing.T) {
	calls := respCall(1, `{"q":"`+secret+`"}`) + "," + respCall(2, `{"q":"`+secret+`"}`)
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		if n == 1 {
			responsesReply(w, "completed", "null", respReasoning+","+calls, 10)
			return
		}
		responsesReply(w, "completed", "null", respMessage, 5)
	}}
	r, _, logs := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "ok", 2)
	input := f.requests[1]["input"].([]any)
	if f.calls != 2 || len(input) != 6 {
		t.Fatalf("calls=%d input=%d", f.calls, len(input))
	}
	for i, id := range []string{"call_0001", "call_0002"} {
		m := input[4+i].(map[string]any)
		if m["type"] != "function_call_output" || m["call_id"] != id {
			t.Fatalf("Ergebnis %d: %v", i, m)
		}
	}
	if !strings.Contains(logs.String(), `"tool_calls":2`) {
		t.Fatal(logs.String())
	}
}

func TestResponsesInvalidCallRejectsWholeAnswerAtAdapter(t *testing.T) {
	unknown := strings.Replace(respCall(2, `{"q":"x"}`), "erp_list_things", "unbekannt", 1)
	dupe := respCall(1, `{"q":"`+secret+`"}`)
	for name, calls := range map[string]string{
		"unbekanntes Werkzeug": respCall(1, `{"q":"`+secret+`"}`) + "," + unknown,
		"doppelte call_id":     dupe + "," + dupe,
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
				responsesReply(w, "completed", "null", calls, 1)
			}}
			r, _, _ := setup(t, f)
			_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
			end(t, out, "error", 1)
			if !strings.Contains(string(out), `"detail":"rejected"`) || f.calls != 0 {
				t.Fatalf("calls=%d: %s", f.calls, out)
			}
		})
	}
}

func TestResponsesUnknownItemTypeRejectedAtAdapter(t *testing.T) {
	for name, item := range map[string]string{
		"web_search_call": `{"type":"web_search_call","id":"ws_1","status":"completed"}`,
		"mcp_call":        `{"type":"mcp_call","id":"m_1","name":"x","arguments":"{}"}`,
		"namespace":       strings.Replace(respCall(1, `{"q":"x"}`), `"status"`, `"namespace":"n","status"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
				responsesReply(w, "completed", "null", respCall(1, `{"q":"`+secret+`"}`)+","+item, 1)
			}}
			r, _, logs := setup(t, f)
			_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
			end(t, out, "error", 1)
			if !strings.Contains(string(out), `"detail":"rejected"`) || f.calls != 0 || len(f.requests) != 1 || strings.Contains(string(out)+logs.String(), secret) {
				t.Fatalf("calls=%d: %s", f.calls, out)
			}
		})
	}
}

func TestResponsesMalformedAnswerIsGatewayErrorAtAdapter(t *testing.T) {
	for name, body := range map[string]string{
		"Status fehlt":     `{"output":[]}`,
		"Status unbekannt": `{"status":"cancelled","output":[]}`,
		"kein output":      `{"status":"completed"}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
				_, _ = fmt.Fprintf(w, `{"response":%s,"usage":{"tokens_in":1,"tokens_out":1}}`, body)
			}}
			r, _, _ := setup(t, f)
			_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
			end(t, out, "error", 1)
			if !strings.Contains(string(out), `"detail":"gateway"`) {
				t.Fatal(string(out))
			}
		})
	}
}

// incomplete ist immer ein Ende, nie Erfolg, nie Wiederholung.
func TestResponsesIncompleteAndFailedEndWithoutRetryAtAdapter(t *testing.T) {
	for _, tc := range []struct {
		name, status, details, output, end, detail string
	}{
		{"max_output_tokens", "incomplete", `{"reason":"max_output_tokens"}`, respMessage, "limit", "tokens_out"},
		{"max_output_tokens mit Aufruf", "incomplete", `{"reason":"max_output_tokens"}`, respReasoning + "," + respCall(1, `{"q":"`+secret+`"}`), "limit", "tokens_out"},
		{"content_filter", "incomplete", `{"reason":"content_filter"}`, respMessage, "limit", "content_filter"},
		{"content_filter mit Aufruf", "incomplete", `{"reason":"content_filter"}`, respCall(1, `{"q":"`+secret+`"}`), "limit", "content_filter"},
		{"unbekannter Grund", "incomplete", `{"reason":"neu"}`, respMessage, "error", "gateway"},
		{"ohne Grund", "incomplete", `null`, respMessage, "error", "gateway"},
		{"failed", "failed", `null`, ``, "error", "provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
				responsesReply(w, tc.status, tc.details, tc.output, 8192)
			}}
			r, _, logs := setup(t, f)
			q := responsesRequest(t)
			q.Arguments.Limits.TokensOut = 60000
			_, out := invoke(t, r, context.Background(), q, nil)
			end(t, out, tc.end, 1)
			if !strings.Contains(string(out), `"detail":"`+tc.detail+`"`) || !strings.Contains(string(out), `"isError":true`) {
				t.Fatalf("wrong end: %s", out)
			}
			if f.calls != 0 || len(f.requests) != 1 || strings.Contains(string(out)+logs.String(), secret) || strings.Contains(string(out), "fertig") {
				t.Fatalf("ausgeführt, wiederholt oder Inhalt ausgegeben: calls=%d requests=%d %s", f.calls, len(f.requests), out)
			}
			if tc.status == "failed" && !strings.Contains(logs.String(), `"detail":"provider"`) {
				t.Fatal(logs.String())
			}
		})
	}
}

func TestResponsesFailedAnswerTextNeverLeavesAtAdapter(t *testing.T) {
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		_, _ = fmt.Fprintf(w, `{"response":{"status":"failed","error":{"code":"server_error","message":%q},"output":[]},"usage":{"tokens_in":1,"tokens_out":1}}`, secret)
	}}
	r, _, logs := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "error", 1)
	if strings.Contains(string(out)+logs.String(), secret) {
		t.Fatal("Anbietertext durchgereicht")
	}
}

func TestResponsesRemainingBudgetBelowMinimumSendsNothingAtAdapter(t *testing.T) {
	for _, tc := range []struct {
		name          string
		limit, first  int
		wantRequests  int
		wantMaxOutput float64
		wantEnd       string
		steps         int
	}{
		{"Budget 15 vorab", 15, 0, 0, 0, "limit", 0},
		{"Budget 16 sendet", 16, 0, 1, 16, "ok", 1},
		{"Budget 100 deckelt nicht", 100, 0, 1, 100, "ok", 1},
		{"Rest 15 nach der ersten Antwort", 30, 15, 1, 30, "limit", 1},
		{"Rest 16 nach der ersten Antwort", 32, 16, 2, 16, "ok", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
				if n == 1 && tc.first > 0 {
					responsesReply(w, "completed", "null", respCall(1, `{"q":"`+secret+`"}`), tc.first)
					return
				}
				responsesReply(w, "completed", "null", respMessage, 1)
			}}
			r, _, logs := setup(t, f)
			q := responsesRequest(t)
			q.Arguments.Limits.TokensOut = tc.limit
			_, out := invoke(t, r, context.Background(), q, nil)
			end(t, out, tc.wantEnd, tc.steps)
			if len(f.requests) != tc.wantRequests {
				t.Fatalf("requests=%d: %s", len(f.requests), out)
			}
			if tc.wantEnd == "limit" && !strings.Contains(string(out), `"detail":"tokens_out"`) {
				t.Fatal(string(out))
			}
			if tc.wantRequests > 0 {
				last := f.requests[len(f.requests)-1]
				if last["max_output_tokens"] != tc.wantMaxOutput {
					t.Fatalf("max_output_tokens=%v, want %v", last["max_output_tokens"], tc.wantMaxOutput)
				}
			}
			if strings.Contains(logs.String(), `"steps":0`) != (tc.steps == 0) {
				t.Fatal(logs.String())
			}
		})
	}
}

// Die Historie wächst mit jedem verschlüsselten Reasoning-Item; der Läufer verwirft es nie still,
// sondern endet als Limit (#1782: Summe der Historie, die der Kern auf 4 MiB je Anfrage begrenzt).
func TestResponsesHistoryCapCountsReasoningItemsAtAdapter(t *testing.T) {
	blob := strings.Repeat("A", 1500<<10)
	reasoning := `{"id":"rs_big","type":"reasoning","summary":[],"encrypted_content":"` + blob + `","status":"completed"}`
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		responsesReply(w, "completed", "null", reasoning+","+respCall(n, `{"q":"`+secret+`"}`), 1)
	}}
	r, _, logs := setup(t, f)
	q := responsesRequest(t)
	q.Arguments.Limits.Steps = 20
	q.Arguments.Limits.ToolCalls = 20
	_, out := invoke(t, r, context.Background(), q, nil)
	end(t, out, "limit", 3)
	if !strings.Contains(string(out), `"detail":"tokens_in"`) {
		t.Fatalf("%s", out)
	}
	// 3 x 1,5 MiB überschreiten 4 MiB: Die dritte Antwort endet den Lauf, bevor ihr Aufruf läuft.
	if len(f.requests) != 3 || f.calls != 2 {
		t.Fatalf("requests=%d calls=%d", len(f.requests), f.calls)
	}
	if strings.Contains(string(out)+logs.String(), "AAAA") {
		t.Fatal("Blob in Ergebnis oder Protokoll")
	}
}

// Ein Werkzeugergebnis, das die Summe erst zusammen mit den Modell-Antworten sprengt, endet den Lauf
// vor dem nächsten Modellaufruf; das Ergebnis wird nicht angehängt.
func TestResponsesHistoryCapAfterToolResultsAtAdapter(t *testing.T) {
	reasoning := `{"id":"rs_big","type":"reasoning","summary":[],"encrypted_content":"` + strings.Repeat("A", 3500<<10) + `","status":"completed"}`
	f := &fakeCore{
		tool: json.RawMessage(`{"content":[{"type":"text","text":"` + strings.Repeat("B", 700<<10) + `"}]}`),
		model: func(w http.ResponseWriter, r *http.Request, n int) {
			responsesReply(w, "completed", "null", reasoning+","+respCall(n, `{"q":"`+secret+`"}`), 1)
		},
	}
	r, _, logs := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "limit", 1)
	if !strings.Contains(string(out), `"detail":"tokens_in"`) || len(f.requests) != 1 || f.calls != 1 {
		t.Fatalf("requests=%d calls=%d: %s", len(f.requests), f.calls, out)
	}
	if strings.Contains(string(out)+logs.String(), "BBBB") {
		t.Fatal("Ergebnis in Ausgabe oder Protokoll")
	}
}

func TestResponsesHistoryBelowCapContinuesAtAdapter(t *testing.T) {
	blob := strings.Repeat("A", 1000<<10)
	reasoning := `{"id":"rs_big","type":"reasoning","summary":[],"encrypted_content":"` + blob + `","status":"completed"}`
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		if n < 3 {
			responsesReply(w, "completed", "null", reasoning+","+respCall(n, `{"q":"`+secret+`"}`), 1)
			return
		}
		responsesReply(w, "completed", "null", respMessage, 1)
	}}
	r, _, _ := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "ok", 3)
}

func TestResponsesUsageComesFromCoreEnvelopeAtAdapter(t *testing.T) {
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		// output_tokens des Anbieters (77) zählt nicht; maßgeblich ist usage.tokens_out des Kerns.
		if n == 1 {
			responsesReply(w, "completed", "null", respCall(1, `{"q":"`+secret+`"}`), 5000)
			return
		}
		responsesReply(w, "completed", "null", respMessage, 1)
	}}
	r, _, _ := setup(t, f)
	q := responsesRequest(t)
	q.Arguments.Limits.TokensOut = 10000
	_, out := invoke(t, r, context.Background(), q, nil)
	end(t, out, "ok", 2)
	if f.requests[0]["max_output_tokens"] != float64(8192) || f.requests[1]["max_output_tokens"] != float64(5000) {
		t.Fatalf("%v %v", f.requests[0]["max_output_tokens"], f.requests[1]["max_output_tokens"])
	}
}

func TestResponsesProviderErrorEndsWithoutRetryAtAdapter(t *testing.T) {
	var g struct {
		Status int
		Body   map[string]any
	}
	_ = json.Unmarshal(golden(t, "model_error_provider.json"), &g)
	g.Body["error"].(map[string]any)["message"] = secret
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		w.WriteHeader(g.Status)
		_ = json.NewEncoder(w).Encode(g.Body)
	}}
	r, _, logs := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "error", 1)
	if len(f.requests) != 1 || strings.Contains(string(out)+logs.String(), secret) {
		t.Fatalf("requests=%d %s", len(f.requests), out)
	}
}

func TestResponsesLogContainsNoContentAtAdapter(t *testing.T) {
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		if n == 1 {
			responsesReply(w, "completed", "null", respReasoning+","+respCall(1, `{"q":"`+secret+`"}`), 10)
			return
		}
		responsesReply(w, "completed", "null", strings.Replace(respMessage, "fertig", secret, 1), 5)
	}}
	r, _, logs := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "ok", 2)
	var record struct {
		End       string
		Steps     int
		ToolCalls int `json:"tool_calls"`
		Tools     []string
	}
	if json.Unmarshal(logs.Bytes(), &record) != nil || record.End != "ok" || record.Steps != 2 || record.ToolCalls != 1 || !reflect.DeepEqual(record.Tools, []string{"erp_list_things"}) {
		t.Fatal(logs.String())
	}
	if strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), "gAAAA") {
		t.Fatal("Inhalt im Protokoll")
	}
}

func TestResponsesProtocolAcceptedAndOthersStillRejected(t *testing.T) {
	for _, tc := range []struct {
		value any
		ok    bool
	}{
		{"openai-responses", true},
		{"openai", true},
		{"anthropic", true},
		{"OpenAI-Responses", false},
		{"openai-responses ", false},
		{"responses", false},
		{"openai_responses", false},
		{"", false},
		{nil, false},
		{1, false},
	} {
		t.Run(fmt.Sprint(tc.value), func(t *testing.T) {
			f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
				switch tc.value {
				case "openai-responses":
					responsesReply(w, "completed", "null", respMessage, 1)
				case "openai":
					openAIReply(w, `{"role":"assistant","content":"fertig"}`, "stop")
				default:
					modelReply(w, `[{"type":"text","text":"fertig"}]`, "end_turn")
				}
			}}
			r, _, _ := setup(t, f)
			_, out := invoke(t, r, context.Background(), requestFixture(t), protocolEdit(tc.value))
			if tc.ok {
				end(t, out, "ok", 1)
				return
			}
			if len(f.requests) != 0 {
				t.Fatalf("Lauf trotz ungültigem Protokoll: %s", out)
			}
		})
	}
}

// Ein alter Kern kennt protocols_ext nicht und ignoriert es; protocols bleibt, damit
// jedes Chat-Profil an ihm weiterläuft.
func TestAdvertisesResponsesOnlyInProtocolsExt(t *testing.T) {
	r, _, _ := setup(t, &fakeCore{})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
	req := httptest.NewRequest("POST", "http://runner/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-runtime-key")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/list")
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, req)
	var rpc struct {
		Result struct {
			Meta map[string]map[string]json.RawMessage `json:"_meta"`
		}
	}
	if json.Unmarshal(rec.Body.Bytes(), &rpc) != nil {
		t.Fatal(rec.Body.String())
	}
	meta := rpc.Result.Meta["januaport.ai/runner"]
	if string(meta["protocols"]) != `["anthropic","openai"]` || string(meta["protocols_ext"]) != `["openai-responses"]` || string(meta["contract"]) != "1" {
		t.Fatalf("%v", meta)
	}
}

func TestVersionAndChangelogNameResponses(t *testing.T) {
	if Version != "1.1.1" {
		t.Fatalf("Version %s, erwartet 1.1.1", Version)
	}
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil || !strings.Contains(string(b), "## 1.1.0") || !strings.Contains(string(b), "Kern mit #1846") {
		t.Fatal("CHANGELOG nennt 1.1.0 und den Mindest-Kern nicht")
	}
}

// Befund #1846 c-7727677262: Die Container-Zeile nennt Item-Typ und unbekannten Schlüssel, nie
// den Wert; das Ergebnis an den Kern bleibt der feste Satz.
func TestResponsesRejectedItemNamedInLogLineOnlyAtAdapter(t *testing.T) {
	item := `{"type":"message","id":"m_1","role":"assistant","status":"completed","mood":"` + secret + `","content":[{"type":"output_text","text":"` + secret + `"}]}`
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		responsesReply(w, "completed", "null", item, 1)
	}}
	r, _, logs := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "error", 1)
	line := logs.String()
	if !strings.Contains(line, `"rejected_item":"message"`) || !strings.Contains(line, `"rejected_key":"mood"`) {
		t.Fatalf("Container-Zeile: %s", line)
	}
	if strings.Contains(string(out), "rejected_item") || strings.Contains(string(out), "mood") || strings.Contains(string(out)+line, secret) {
		t.Fatalf("Diagnose oder Wert im Ergebnis: %s", out)
	}
}

// SEC C1/C2 (#1846 c-7727755003): phase an der Assistenten-Nachricht ist zulässig und steuert
// nichts. final_answer neben einem function_call führt den Aufruf trotzdem aus, und die Nachricht
// geht unverändert zurück.
func TestResponsesPhaseAcceptedButNeverSteersAtAdapter(t *testing.T) {
	vorAufruf := `{"type":"message","id":"m_0","role":"assistant","status":"completed","phase":"final_answer","content":[{"type":"output_text","text":"gleich"}]}`
	final := `{"type":"message","id":"m_1","role":"assistant","status":"completed","phase":"final_answer","content":[{"type":"output_text","text":"fertig"}]}`
	f := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
		if n == 1 {
			responsesReply(w, "completed", "null", vorAufruf+","+respCall(1, `{"q":"`+secret+`"}`), 1)
			return
		}
		responsesReply(w, "completed", "null", final, 1)
	}}
	r, _, _ := setup(t, f)
	_, out := invoke(t, r, context.Background(), responsesRequest(t), nil)
	end(t, out, "ok", 2)
	if f.calls != 1 || len(f.requests) != 2 {
		t.Fatalf("calls=%d requests=%d", f.calls, len(f.requests))
	}
	back, _ := json.Marshal(f.requests[1]["input"])
	if !strings.Contains(string(back), `"phase":"final_answer"`) {
		t.Fatalf("phase nicht unverändert zurück: %s", back)
	}
}
