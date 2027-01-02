package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	ModelPath       = "/api/plugin/agent-runner/model"
	MCPPath         = "/api/plugin/agent-runner/mcp"
	DefaultMaxWallS = 24 * 60 * 60
	maxBody         = 4 << 20
)

type Arguments struct {
	Contract int `json:"contract"`
	Gateway  struct {
		MCPPath   string `json:"mcp_path"`
		ModelPath string `json:"model_path"`
	} `json:"gateway"`
	Input        string `json:"input"`
	Instructions string `json:"instructions"`
	Limits       struct {
		Steps     int `json:"steps"`
		TokensIn  int `json:"tokens_in"`
		TokensOut int `json:"tokens_out"`
		ToolCalls int `json:"tool_calls"`
		WallS     int `json:"wall_s"`
	} `json:"limits"`
	Model struct {
		Binding  string        `json:"binding"`
		ModelID  string        `json:"model_id"`
		Protocol modelProtocol `json:"protocol,omitempty"`
	} `json:"model"`
	Run struct {
		ID       string `json:"id"`
		Profile  string `json:"profile"`
		Revision int    `json:"revision"`
	} `json:"run"`
}

var errRequest = errors.New("Agenten-Anfrage ist nicht zulässig")

type modelProtocol string

// Only omission selects the legacy default; a supplied value must be known.
func (p *modelProtocol) UnmarshalJSON(raw []byte) error {
	var value string
	if json.Unmarshal(raw, &value) != nil || (value != "anthropic" && value != "openai" && value != protocolOpenAIResponses) {
		return errRequest
	}
	*p = modelProtocol(value)
	return nil
}

func parse(raw []byte, h http.Header) (Arguments, string, error) {
	var a Arguments
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > maxBody || d.Decode(&a) != nil || d.Decode(new(any)) != io.EOF {
		return a, "", errRequest
	}
	token := h.Get("X-Jnpt-Run-Token")
	if !singleHeader(h, "X-Jnpt-Run-Token") || !singleHeader(h, "X-Jnpt-Run-Id") || h.Get("X-Jnpt-Run-Id") != a.Run.ID {
		return a, "", errRequest
	}
	if a.Contract != 1 || a.Gateway.ModelPath != ModelPath || a.Gateway.MCPPath != MCPPath {
		return a, "", errRequest
	}
	if a.Limits.Steps <= 0 || a.Limits.ToolCalls < 0 || a.Limits.WallS <= 0 || a.Limits.TokensIn <= 0 || a.Limits.TokensOut <= 0 || a.Model.Binding == "" || a.Model.ModelID == "" || a.Run.Profile == "" || a.Run.Revision <= 0 {
		return a, "", errRequest
	}
	return a, token, nil
}
func singleHeader(h http.Header, key string) bool {
	values := h.Values(key)
	if len(values) != 1 || len(values[0]) == 0 || len(values[0]) > 512 {
		return false
	}
	return strings.IndexFunc(values[0], func(r rune) bool { return r < 33 || r > 126 }) < 0
}

// limitMessages nennen die Grenze, an der ein Lauf endete. Das Detail steht nie
// wörtlich im Satz; ein unbekanntes Detail behält den allgemeinen Satz.
var limitMessages = map[string]string{
	"steps":          "Der Agenten-Lauf hat die Grenze für Schritte erreicht und ist beendet.",
	"tool_calls":     "Der Agenten-Lauf hat die Grenze für Werkzeug-Aufrufe erreicht und ist beendet.",
	"tokens_in":      "Der Agenten-Lauf hat die Grenze für Eingabe-Tokens erreicht und ist beendet.",
	"tokens_out":     "Der Agenten-Lauf hat die Grenze für Ausgabe-Tokens erreicht und ist beendet.",
	"wall":           "Der Agenten-Lauf hat die Grenze für die Laufzeit erreicht und ist beendet.",
	"content_filter": "Der Modellanbieter hat die Antwort gefiltert; der Agenten-Lauf ist beendet.",
}

func fixedMessage(end, detail string) string {
	switch end {
	case "limit":
		if m, ok := limitMessages[detail]; ok {
			return m
		}
		return "Der Agenten-Lauf hat eine seiner Grenzen erreicht und ist beendet."
	case "cancelled":
		return "Der Agenten-Lauf wurde abgebrochen."
	case "revoked":
		return "Die Freigabe für den Agenten-Lauf wurde entzogen."
	case endFreigabe:
		return "Der Agenten-Lauf ist beendet und wartet auf eine Freigabe durch einen Menschen."
	}
	switch detail {
	case "tools":
		return "Der Agenten-Lauf ist beendet, weil im letzten Werkzeug-Schritt ein Aufruf gescheitert ist."
	case "provider":
		return "Der Modellanbieter hat den Aufruf mit einem Fehler beantwortet; sein Text wird nicht weitergegeben."
	case "rejected":
		return "Der Modell-Durchgang hat die Anfrage des Agenten-Läufers abgewiesen."
	case endDetailEmptyInput:
		return "Der Agenten-Lauf wurde beendet, weil seine Eingabe leer war; es ging kein Aufruf an das Modell."
	default:
		return "Der Agenten-Lauf ist wegen eines Fehlers beendet."
	}
}

// endFreigabe ist das Ende eines Laufs, dessen letzter Werkzeug-Schritt nur an wartenden Freigaben hing.
const endFreigabe = "freigabe"

// wartetAufFreigabe liest das Merkmal des Kerns. Es zählt nur zusammen mit isError und nur mit genau dem festen Wert;
// alles andere ist ein Fehler (JanuaPort/januaport#2394, SEC F3).
func wartetAufFreigabe(res *mcp.CallToolResult) bool {
	m, _ := res.Meta["januaport.ai/freigabe"].(map[string]any)
	wartet, _ := m["wartet"].(bool)
	return res.IsError && wartet && len(m) == 1
}

func result(end, detail, text string, steps int) *mcp.CallToolResult {
	meta := map[string]any{"end": end, "steps": steps}
	if detail != "" {
		meta["detail"] = detail
	}
	content := []mcp.Content{&mcp.TextContent{Text: text}}
	if end != "ok" {
		content = []mcp.Content{&mcp.TextContent{Text: fixedMessage(end, detail)}}
		// Nur hier hat das Modell regulär geendet. Sein Bericht steht im zweiten Block: Ein Kern, der
		// ihn nicht kennt, ersetzt den ganzen Inhalt durch seinen Satz (#2394).
		regulaer := end == endFreigabe || end == "error" && detail == "tools"
		if regulaer && strings.TrimSpace(text) != "" {
			content = append(content, &mcp.TextContent{Text: text})
		}
	}
	return &mcp.CallToolResult{Meta: mcp.Meta{"januaport.ai/run": meta}, Content: content, IsError: end != "ok"}
}
