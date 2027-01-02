package runner

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/januaport/januaport-plugins/agent-runner/internal/anthropic"
	"github.com/januaport/januaport-plugins/agent-runner/internal/runlog"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var toolName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

const (
	// Eine leere erste Nutzernachricht beantwortet Anthropic mit 400 (#1650). Der Kern
	// kennt dafür das eigene Detail `eingabe_leer` (internal/agentende); ein Kern ohne es
	// verwirft das Detail und behält das Ende `error`.
	endDetailEmptyInput = "eingabe_leer"
	reasonEmptyInput    = "eingabe_leer"
)

func (r *Runner) run(parent context.Context, a Arguments, token string) (out *mcp.CallToolResult) {
	start := time.Now()
	record := runlog.Record{Tools: []string{}}
	ctx, cancel := context.WithTimeout(parent, time.Duration(min(a.Limits.WallS, r.cfg.MaxWallS))*time.Second)
	defer cancel()
	var revoked atomic.Bool
	finish := func(end, detail, text string) *mcp.CallToolResult {
		if revoked.Load() {
			end, detail, text = "revoked", "", ""
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			end, detail, text = "limit", "wall", ""
		} else if ctx.Err() != nil {
			end, detail, text = "cancelled", "", ""
		}
		record.End = end
		record.Detail = detail
		return result(end, detail, text, record.Steps)
	}
	defer func() { record.DurationMS = time.Since(start).Milliseconds(); r.log.Write(record) }()
	// Vor Sitzung und Modellaufruf, für beide Protokolle; kein stiller Ersatztext.
	if strings.TrimSpace(a.Input) == "" {
		record.Reason = reasonEmptyInput
		return finish("error", endDetailEmptyInput, "")
	}
	client := r.client(token)
	client.Transport = bearer{token: token, base: r.transport, revoked: &revoked, scope: ctx}
	mc := mcp.NewClient(&mcp.Implementation{Name: "agent-runner", Version: Version}, nil)
	session, e := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: r.cfg.GatewayURL + MCPPath, HTTPClient: client, DisableStandaloneSSE: true}, nil)
	if e != nil {
		return finish("error", "gateway", "")
	}
	// The SDK detaches connection cleanup from Connect's context. Cancel the
	// transport scope before Close so a session DELETE cannot extend the run.
	defer func() { cancel(); _ = session.Close() }()
	tools := []anthropic.Tool{}
	allowed := map[string]bool{}
	cursor := ""
	seen := map[string]bool{}
	for {
		listed, e := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if e != nil {
			return finish("error", "gateway", "")
		}
		for _, t := range listed.Tools {
			if !toolName.MatchString(t.Name) || allowed[t.Name] || len(tools) >= 1024 {
				return finish("error", "rejected", "")
			}
			schema, e := json.Marshal(t.InputSchema)
			if e != nil {
				return finish("error", "rejected", "")
			}
			tools = append(tools, anthropic.Tool{Name: t.Name, Description: t.Description, InputSchema: schema})
			allowed[t.Name] = true
		}
		cursor = listed.NextCursor
		if cursor == "" {
			break
		}
		if seen[cursor] || len(seen) >= 1024 {
			return finish("error", "gateway", "")
		}
		seen[cursor] = true
	}
	// Nur über der Grenze: Bis dahin bleibt jede Anfrage wie bisher (#2382).
	var lader *nachlader
	visible := tools
	if brauchtSuche(tools) {
		var ok bool
		if lader, visible, ok = newNachlader(tools); !ok {
			return finish("error", "rejected", "")
		}
	}
	history := newConversation(a, visible)
	remainingTokensOut := a.Limits.TokensOut
	// Nur der letzte Werkzeug-Schritt zählt: Ein Fehler, nach dem ein Schritt ohne
	// Fehler folgt, ist Erholung. Das Merkmal ist isError, nie ein Inhalt.
	lastStepFailed := false
	// Hingen die Fehler des letzten Schritts nur an wartenden Freigaben, ist der Lauf nicht gescheitert (#2394).
	lastStepWaits := false
	toolResultBytes := 0
	for record.Steps < a.Limits.Steps {
		if ctx.Err() != nil {
			return finish("cancelled", "", "")
		}
		if remainingTokensOut <= 0 {
			return finish("limit", "tokens_out", "")
		}
		// Unter dem Mindestwert des Protokolls ginge die Anfrage an den Anbieter verloren (400, abgebucht).
		if remainingTokensOut < history.minOutputTokens() {
			return finish("limit", "tokens_out", "")
		}
		record.Steps++
		response, end, detail := history.next(ctx, r, client, min(MaxTokensPerAnswer, remainingTokensOut))
		if end != "" {
			record.ProviderStatus = response.ProviderStatus
			if response.Rejected != nil {
				record.RejectedItem, record.RejectedKey = response.Rejected.Typ, response.Rejected.Schluessel
			}
			return finish(end, detail, "")
		}
		// Count the core envelope's usage, including answers that use tools.
		// Missing usage is zero; negative usage must never replenish the budget.
		remainingTokensOut -= max(0, response.TokensOut)
		record.CacheReadTokens += response.Cache.Read
		record.CacheWriteTokens += response.Cache.Write
		if response.Stop == "end_turn" && len(response.Calls) == 0 {
			if lastStepFailed {
				return finish("error", "tools", response.Text)
			}
			if lastStepWaits {
				return finish(endFreigabe, "", response.Text)
			}
			return finish("ok", "", response.Text)
		}
		if response.Stop == "max_tokens" {
			return finish("limit", "tokens_out", "")
		}
		if response.Stop != "tool_use" || len(response.Calls) == 0 {
			return finish("error", "gateway", "")
		}
		// Erst die ganze Antwort prüfen, dann ausführen: Ein unzulässiger Aufruf
		// weist die Antwort ab, bevor ein anderer eine Wirkung hatte.
		ids := map[string]bool{}
		for _, b := range response.Calls {
			known := allowed[b.Name]
			if lader != nil {
				// Das Modell sieht nicht alle Namen. Einen unbekannten beantwortet loese, der Kern
				// wird nicht gerufen; nur die Form muss stimmen, der Name steht danach in der Historie.
				known = toolName.MatchString(b.Name)
			}
			if !known || ids[b.ID] {
				return finish("error", "rejected", "")
			}
			ids[b.ID] = true
		}
		// Die Antworten des Modells (Reasoning, Aufrufe) wachsen mit in die Historie; wer die
		// Grenze erreicht, endet als Limit, der Läufer verwirft nie still (#1846, SEC S5).
		if toolResultBytes+history.modelBytes() > MaxToolResultBytes {
			return finish("limit", "tokens_in", "")
		}
		results := []toolResult{}
		stepFailed, stepWaits := false, false
		for _, b := range response.Calls {
			var own *antwort
			if lader != nil {
				if b.Name == suchenName {
					record.Searches++
				}
				b, own = lader.loese(b)
			}
			if own == nil && record.ToolCalls >= a.Limits.ToolCalls {
				return finish("limit", "tool_calls", "")
			}
			if ctx.Err() != nil {
				return finish("cancelled", "", "")
			}
			var input map[string]json.RawMessage
			var raw json.RawMessage
			if own == nil {
				record.ToolCalls++
				record.Tools = append(record.Tools, b.Name)
			}
			if own != nil {
				raw = own.raw
				stepFailed = stepFailed || own.fehler
			} else if json.Unmarshal(b.Input, &input) != nil || input == nil {
				// OpenAI arguments are a JSON string. Give the model a fixed
				// MCP-style error result instead of sending invalid tool input.
				raw = json.RawMessage(`{"isError":true,"content":[{"type":"text","text":"Werkzeug-Eingabe ist kein gültiges JSON-Objekt."}]}`)
				stepFailed = true
			} else {
				res, e := session.CallTool(ctx, &mcp.CallToolParams{Name: b.Name, Arguments: b.Input})
				if e != nil {
					return finish("error", "gateway", "")
				}
				if wartetAufFreigabe(res) {
					stepWaits = true
				} else {
					stepFailed = stepFailed || res.IsError
				}
				raw, e = json.Marshal(res)
				if e != nil {
					return finish("error", "gateway", "")
				}
			}
			result := toolResult{ID: b.ID, Raw: raw}
			// Vor dem nächsten Aufruf und vor dem nächsten Modellaufruf: Das Ergebnis, das die
			// Summe sprengt, wird verworfen, nicht angehängt (#1782).
			toolResultBytes += history.historyBytes(result)
			if toolResultBytes > MaxToolResultBytes {
				return finish("limit", "tokens_in", "")
			}
			results = append(results, result)
		}
		if toolResultBytes+history.modelBytes() > MaxToolResultBytes {
			return finish("limit", "tokens_in", "")
		}
		lastStepFailed, lastStepWaits = stepFailed, stepWaits
		history.appendResults(results)
		if lader != nil {
			lader.schrittFertig()
		}
	}
	return finish("limit", "steps", "")
}
