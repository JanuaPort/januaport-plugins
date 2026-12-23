// Package openairesponses builds and checks bodies for the core gateway's OpenAI Responses
// protocol ("openai-responses", POST /v1/responses; JanuaPort/januaport#1846).
//
// Der Läufer ist die weniger vertraute Seite: Er sendet nur input, instructions, tools,
// tool_choice und max_output_tokens. store, include und model setzt der Kern fest, ein
// Zustandsverweis (previous_response_id, conversation, item_reference) ist nie erlaubt.
// Die Feldlisten stammen aus den SDK-Typen von openai-python (types/responses), nicht aus
// einer Live-Antwort.
package openairesponses

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/januaport/januaport-plugins/agent-runner/internal/openai"
)

// MinOutputTokens ist der vermutete Mindestwert von max_output_tokens beim Anbieter (nicht
// belegt). Darunter sendet der Läufer nichts: Der Anbieter antwortete 400, und der wird abgebucht.
const MinOutputTokens = 16

const (
	StatusCompleted  = "completed"
	StatusIncomplete = "incomplete"
	StatusFailed     = "failed"

	ReasonMaxOutputTokens = "max_output_tokens"
	ReasonContentFilter   = "content_filter"
)

var (
	errPayload = errors.New("Modell-Nachricht ist nicht zulässig")
	// ErrItem steht für ein Item, das der Läufer nicht kennt oder nicht zurückgeben darf. Es ist
	// ein Fehler des Anbieters oder des Kerns, den der Läufer als abgewiesen (rejected) meldet.
	ErrItem = errors.New("Modell-Item ist nicht zulässig")
)

type Tool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
	// Strict ist immer false: Die Responses-API prüft Funktionen sonst streng und behandelt jedes
	// Feld als Pflicht; das Modell füllt dann auch freiwillige Filter (Befund #1846 c-7727594876).
	Strict bool `json:"strict"`
}

type Request struct {
	Input           []json.RawMessage `json:"input"`
	Instructions    string            `json:"instructions,omitempty"`
	Tools           []Tool            `json:"tools,omitempty"`
	ToolChoice      string            `json:"tool_choice,omitempty"`
	MaxOutputTokens int               `json:"max_output_tokens"`
}

type Call struct{ ID, Name, Arguments string }

type Response struct {
	Status, IncompleteReason string
	// Output sind die Items der Antwort, byte-gleich und in Reihenfolge; nur bei completed.
	Output []json.RawMessage
	Text   string
	Calls  []Call
}

func NewRequest(instructions, input string, tools []Tool, maxOutputTokens int) Request {
	user, _ := json.Marshal(map[string]any{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": input}}})
	r := Request{Input: []json.RawMessage{user}, Instructions: instructions, Tools: tools, MaxOutputTokens: maxOutputTokens}
	if len(tools) > 0 {
		r.ToolChoice = "auto"
	}
	return r
}

func object(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	err := json.Unmarshal(raw, &m)
	return m, err == nil && m != nil
}

func only(m map[string]json.RawMessage, names ...string) bool {
	for k := range m {
		found := false
		for _, n := range names {
			found = found || k == n
		}
		if !found {
			return false
		}
	}
	return true
}

func isNull(raw json.RawMessage) bool { return len(raw) == 0 || string(raw) == "null" }

func str(raw json.RawMessage) (string, bool) {
	var s string
	return s, json.Unmarshal(raw, &s) == nil && !isNull(raw)
}

func nonEmptyString(raw json.RawMessage) bool { s, ok := str(raw); return ok && s != "" }

// optionalString lässt fehlend und null zu, sonst nur einen String.
func optionalString(raw json.RawMessage) bool { _, ok := str(raw); return isNull(raw) || ok }

func validStatus(raw json.RawMessage) bool {
	if isNull(raw) {
		return true
	}
	s, ok := str(raw)
	return ok && (s == "in_progress" || s == "completed" || s == "incomplete")
}

func list(raw json.RawMessage) ([]json.RawMessage, bool) {
	var l []json.RawMessage
	return l, json.Unmarshal(raw, &l) == nil && l != nil
}

// Validate protects every outgoing request, including the items the model returned.
func Validate(raw []byte) error {
	m, ok := object(raw)
	if !ok || !only(m, "input", "instructions", "tools", "tool_choice", "max_output_tokens") {
		return errPayload
	}
	if n, err := strconv.Atoi(string(m["max_output_tokens"])); err != nil || n < 1 {
		return errPayload
	}
	items, ok := list(m["input"])
	if !ok || len(items) == 0 {
		return errPayload
	}
	for _, item := range items {
		if validateItem(item) != nil {
			return errPayload
		}
	}
	if raw, has := m["instructions"]; has && !optionalString(raw) {
		return errPayload
	}
	return validateTools(m)
}

func validateTools(m map[string]json.RawMessage) error {
	rawTools, hasTools := m["tools"]
	choice, hasChoice := m["tool_choice"]
	if hasChoice && (!hasTools || string(choice) != `"auto"`) {
		return errPayload
	}
	if !hasTools {
		return nil
	}
	tools, ok := list(rawTools)
	if !ok || len(tools) == 0 {
		return errPayload
	}
	for _, raw := range tools {
		t, ok := object(raw)
		_, schemaOK := object(t["parameters"])
		if !ok || !only(t, "type", "name", "description", "parameters", "strict") || string(t["type"]) != `"function"` || !nonEmptyString(t["name"]) || !optionalString(t["description"]) || !schemaOK || !strictOff(t) {
			return errPayload
		}
	}
	return nil
}

// strictOff lässt `strict` nur fehlen oder als false zu; strenge Prüfung beim Anbieter ist nie gewollt.
func strictOff(t map[string]json.RawMessage) bool {
	raw, has := t["strict"]
	return !has || string(raw) == "false"
}

// validateItem erlaubt je Typ genau die Felder, die die API selbst ausgibt (S1), aber nichts,
// was auf gespeicherte oder entfernte Inhalte verweist (S2). Alles andere ist ErrItem.
func validateItem(raw json.RawMessage) error {
	m, ok := object(raw)
	if !ok {
		return ErrItem
	}
	typ, _ := str(m["type"])
	valid := false
	switch typ {
	case "message":
		valid = validMessage(m)
	case "function_call":
		valid = validFunctionCall(m)
	case "function_call_output":
		valid = only(m, functionCallOutputKeys...) && nonEmptyString(m["call_id"]) && isString(m["output"])
	case "reasoning":
		valid = validReasoning(m)
	}
	if !valid {
		return ErrItem
	}
	return nil
}

func isString(raw json.RawMessage) bool { _, ok := str(raw); return ok }

func validMessage(m map[string]json.RawMessage) bool {
	role, _ := str(m["role"])
	parts, ok := list(m["content"])
	if !only(m, messageKeys...) || !validPhase(role, m) || !optionalString(m["id"]) || !validStatus(m["status"]) || !ok || (role != "user" && role != "assistant") || (role == "user" && len(parts) == 0) {
		return false
	}
	for _, raw := range parts {
		if !validPart(role, raw) {
			return false
		}
	}
	return true
}

// validPhase lässt `phase` nur an Assistenten-Nachrichten und nur mit den zwei Werten der API zu
// (SEC C1, #1846 c-7727755003). Der Läufer liest phase nie für den Ablauf (C2): Ende und
// Werkzeugläufe folgen allein aus Status und function_call-Items.
func validPhase(role string, m map[string]json.RawMessage) bool {
	raw, has := m["phase"]
	if !has {
		return true
	}
	p := string(raw)
	return role == "assistant" && (p == `"commentary"` || p == `"final_answer"`)
}

func validPart(role string, raw json.RawMessage) bool {
	p, ok := object(raw)
	if !ok {
		return false
	}
	typ, _ := str(p["type"])
	switch {
	case role == "user" && typ == "input_text":
		return only(p, "type", "text") && isString(p["text"])
	case role == "assistant" && typ == "output_text":
		return only(p, outputTextKeys...) && isString(p["text"]) && emptyOrAbsent(p["annotations"]) && emptyOrAbsent(p["logprobs"])
	case role == "assistant" && typ == "refusal":
		return only(p, "type", "refusal") && isString(p["refusal"])
	}
	return false
}

func emptyOrAbsent(raw json.RawMessage) bool {
	if isNull(raw) {
		return true
	}
	l, ok := list(raw)
	return ok && len(l) == 0
}

func validFunctionCall(m map[string]json.RawMessage) bool {
	// namespace und async fehlen mit Absicht: Sie führen zur Werkzeug-Suche beim Anbieter bzw.
	// zu programmatischen Aufrufen (S1).
	if !only(m, functionCallKeys...) || !optionalString(m["id"]) || !validStatus(m["status"]) || !nonEmptyString(m["call_id"]) || !nonEmptyString(m["name"]) || !isString(m["arguments"]) {
		return false
	}
	if isNull(m["caller"]) {
		return true
	}
	caller, ok := object(m["caller"])
	return ok && only(caller, "type") && string(caller["type"]) == `"direct"`
}

func validReasoning(m map[string]json.RawMessage) bool {
	if !only(m, reasoningKeys...) || !nonEmptyString(m["id"]) || !validStatus(m["status"]) || !optionalString(m["encrypted_content"]) {
		return false
	}
	return validTexts(m["summary"], "summary_text") && validTexts(m["content"], "reasoning_text")
}

func validTexts(raw json.RawMessage, typ string) bool {
	if isNull(raw) {
		return true
	}
	l, ok := list(raw)
	if !ok {
		return false
	}
	for _, r := range l {
		p, ok := object(r)
		if !ok || !only(p, "type", "text") || string(p["type"]) != `"`+typ+`"` || !isString(p["text"]) {
			return false
		}
	}
	return true
}

// ParseResponse liest die Antwort des Anbieters aus dem Umschlag des Kerns. Nur bei completed
// werden die Items geprüft und übernommen: Bei incomplete und failed endet der Lauf, ihr Inhalt
// wird nie weitergegeben, und ein Anbietertext (error.message) wird gar nicht gelesen.
func ParseResponse(raw []byte) (Response, error) {
	var envelope struct {
		Status            string
		IncompleteDetails *struct{ Reason string } `json:"incomplete_details"`
		Output            json.RawMessage
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return Response{}, errPayload
	}
	switch envelope.Status {
	case StatusFailed:
		return Response{Status: StatusFailed}, nil
	case StatusIncomplete:
		out := Response{Status: StatusIncomplete}
		if envelope.IncompleteDetails != nil {
			out.IncompleteReason = envelope.IncompleteDetails.Reason
		}
		return out, nil
	case StatusCompleted:
		return completed(envelope.Output)
	}
	return Response{}, errPayload
}

func completed(rawOutput json.RawMessage) (Response, error) {
	items, ok := list(rawOutput)
	if !ok || len(items) == 0 {
		return Response{}, errPayload
	}
	out := Response{Status: StatusCompleted, Output: items}
	var text strings.Builder
	for _, item := range items {
		if validateItem(item) != nil {
			return Response{}, diagnose(item)
		}
		var typed struct {
			Type      string
			CallID    string `json:"call_id"`
			Name      string
			Arguments string
			Content   []struct{ Type, Text string }
		}
		_ = json.Unmarshal(item, &typed)
		switch typed.Type {
		case "function_call":
			out.Calls = append(out.Calls, Call{ID: typed.CallID, Name: typed.Name, Arguments: typed.Arguments})
		case "message":
			for _, part := range typed.Content {
				if part.Type == "output_text" {
					text.WriteString(part.Text)
				}
			}
		}
	}
	out.Text = text.String()
	return out, nil
}

// ToolResult projects an MCP result into a function_call_output item. Like the Chat adapter,
// it passes text (or, without text, the structured result) as text and everything else as a
// fixed placeholder.
func ToolResult(id string, raw json.RawMessage) json.RawMessage {
	item, _ := json.Marshal(struct {
		Type   string          `json:"type"`
		CallID string          `json:"call_id"`
		Output json.RawMessage `json:"output"`
	}{"function_call_output", id, openai.ToolResult(id, raw).Content})
	return item
}
