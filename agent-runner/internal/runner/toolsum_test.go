package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/agent-runner/internal/anthropic"
	"github.com/januaport/januaport-plugins/agent-runner/internal/openai"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// JanuaPort/januaport#1782: Die Summe aller Werkzeugergebnisse eines Laufs ist begrenzt.
// Der Kern nimmt höchstens 4 MiB Anfrage an (internal/modelgate/request.go:27 im Kern-Repo),
// und jeder Modellaufruf schickt die ganze Historie neu.

const (
	nearLimitText = 3900 * 1024 // 3,9 MiB: passt einzeln unter die Antwortgrenze von 4 MiB
	toolSumLimit  = 4 << 20
)

func textResult(n int) json.RawMessage {
	return json.RawMessage(`{"content":[{"type":"text","text":"` + strings.Repeat("x", n) + `"}]}`)
}

// historyBytes bildet nach, was der Läufer zählt: Ergebnis wie das SDK es liefert,
// so wie es in die Historie des Protokolls geht.
func historyBytes(t *testing.T, protocol, id string, n int) int {
	t.Helper()
	var res mcp.CallToolResult
	if err := json.Unmarshal(textResult(n), &res); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(&res)
	if err != nil {
		t.Fatal(err)
	}
	if protocol == "openai" {
		return len(openai.ToolResult(id, raw).Content)
	}
	return len(anthropic.ToolResult(id, raw))
}

// splitSum liefert zwei Textlängen (Aufrufe c1 und c2), deren Ergebnisse in der Historie
// zusammen genau toolSumLimit+over Byte belegen.
func splitSum(t *testing.T, protocol string, over int) []int {
	t.Helper()
	const first = 2 << 20
	firstText := first - historyBytes(t, protocol, "c1", 0)
	secondText := toolSumLimit + over - first - historyBytes(t, protocol, "c2", 0)
	if got := historyBytes(t, protocol, "c1", firstText) + historyBytes(t, protocol, "c2", secondText); got != toolSumLimit+over {
		t.Fatalf("Aufteilung stimmt nicht: %d", got)
	}
	return []int{firstText, secondText}
}

func toolUses(protocol string, ids []string) (string, string) {
	uses := []string{}
	for _, id := range ids {
		if protocol == "openai" {
			uses = append(uses, openAIUse(id, `{"q":"`+secret+`"}`))
		} else {
			uses = append(uses, `{"type":"tool_use","id":"`+id+`","name":"erp_list_things","input":{"q":"`+secret+`"}}`)
		}
	}
	if protocol == "openai" {
		return `{"role":"assistant","content":null,"tool_calls":[` + strings.Join(uses, ",") + `]}`, "tool_calls"
	}
	return "[" + strings.Join(uses, ",") + "]", "tool_use"
}

func replyWithUses(w http.ResponseWriter, protocol string, ids []string) {
	body, reason := toolUses(protocol, ids)
	if protocol == "openai" {
		openAIReply(w, body, reason)
		return
	}
	modelReply(w, body, reason)
}

func replyDone(w http.ResponseWriter, protocol string) {
	if protocol == "openai" {
		openAIReply(w, `{"role":"assistant","content":"fertig"}`, "stop")
		return
	}
	modelReply(w, `[{"type":"text","text":"fertig"}]`, "end_turn")
}

func idsFor(from, count int) []string {
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		ids = append(ids, fmt.Sprintf("c%d", from+i))
	}
	return ids
}

func editFor(protocol string) func(*http.Request) {
	if protocol == "openai" {
		return protocolEdit("openai")
	}
	return nil
}

func runToolSum(t *testing.T, protocol string, f *fakeCore) (json.RawMessage, *lockedBuffer) {
	t.Helper()
	r, _, logs := setup(t, f)
	q := requestFixture(t)
	q.Arguments.Limits.Steps = 20
	q.Arguments.Limits.ToolCalls = 100
	_, out := invoke(t, r, context.Background(), q, editFor(protocol))
	return out, logs
}

func TestToolResultSumLimitAtAdapter(t *testing.T) {
	const limitSentence = "Der Agenten-Lauf hat die Grenze für Eingabe-Tokens erreicht und ist beendet."
	for _, protocol := range []string{"anthropic", "openai"} {
		for _, tc := range []struct {
			name      string
			perStep   int                      // Aufrufe je Modellantwort
			answers   int                      // Modellantworten mit Werkzeugaufrufen, danach das Ende
			textLens  func(t *testing.T) []int // Textlänge je Werkzeugaufruf, die letzte gilt weiter
			wantEnd   string
			wantSteps int
			wantCalls int // CallTool-Aufrufe am Kern
		}{
			{"zehn große Ergebnisse in einer Antwort", 10, 1, func(*testing.T) []int { return []int{nearLimitText} }, "limit", 1, 2},
			{"große Ergebnisse über mehrere Schritte", 1, 2, func(*testing.T) []int { return []int{nearLimitText} }, "limit", 2, 2},
			// Ein einzelnes Ergebnis kann die Antwortgrenze von 4 MiB nicht ausschöpfen; die Summe aus zwei Aufrufen schon.
			{"Summe genau 4 MiB bleibt erlaubt", 2, 1, func(t *testing.T) []int { return splitSum(t, protocol, 0) }, "ok", 2, 2},
			{"Summe ein Byte mehr beendet den Lauf", 2, 1, func(t *testing.T) []int { return splitSum(t, protocol, 1) }, "limit", 1, 2},
		} {
			t.Run(protocol+"/"+tc.name, func(t *testing.T) {
				lens := tc.textLens(t)
				payloads := make([]json.RawMessage, len(lens))
				for i, n := range lens {
					payloads[i] = textResult(n)
				}
				f := &fakeCore{toolFor: func(n int) json.RawMessage { return payloads[min(n, len(payloads))-1] }}
				f.model = func(w http.ResponseWriter, _ *http.Request, n int) {
					if n > tc.answers {
						replyDone(w, protocol)
						return
					}
					replyWithUses(w, protocol, idsFor((n-1)*tc.perStep+1, tc.perStep))
				}
				out, logs := runToolSum(t, protocol, f)
				end(t, out, tc.wantEnd, tc.wantSteps)
				if len(f.requests) != tc.wantSteps || f.calls != tc.wantCalls {
					t.Fatalf("Modellaufrufe %d (erwartet %d), Werkzeugaufrufe %d (erwartet %d)", len(f.requests), tc.wantSteps, f.calls, tc.wantCalls)
				}
				if tc.wantEnd != "limit" {
					return
				}
				var result struct {
					Meta    map[string]struct{ Detail string } `json:"_meta"`
					Content []struct{ Text string }            `json:"content"`
				}
				if err := json.Unmarshal(out, &result); err != nil || result.Meta["januaport.ai/run"].Detail != "tokens_in" ||
					len(result.Content) != 1 || result.Content[0].Text != limitSentence {
					t.Fatalf("festes Ende limit/tokens_in fehlt: %s (%v)", out, err)
				}
				// AG8: Im Protokoll steht nur der feste Code, kein Inhalt.
				line := logs.String()
				if !strings.Contains(line, `"detail":"tokens_in"`) || strings.Contains(line, "xxxx") || strings.Contains(line, secret) {
					t.Fatalf("Protokollzeile: %.300s", line)
				}
			})
		}
	}
}

// Eine Antwort mit vielen kleinen Ergebnissen unter der Summe läuft weiter.
func TestToolResultSumBelowLimitContinuesAtAdapter(t *testing.T) {
	for _, protocol := range []string{"anthropic", "openai"} {
		t.Run(protocol, func(t *testing.T) {
			f := &fakeCore{tool: textResult(100 * 1024)}
			f.model = func(w http.ResponseWriter, _ *http.Request, n int) {
				if n > 1 {
					replyDone(w, protocol)
					return
				}
				replyWithUses(w, protocol, idsFor(1, 30))
			}
			out, _ := runToolSum(t, protocol, f)
			end(t, out, "ok", 2)
			if f.calls != 30 {
				t.Fatal(f.calls)
			}
		})
	}
}

// Messtest: Die Heap-Spitze bleibt auch bei vielen großen Ergebnissen klein.
// Zuvor (ohne Summengrenze) gemessen: 10 Aufrufe 295 MiB, 40 Aufrufe 1164 MiB;
// der Container hatte damals mem_limit 256m. Mit dem Prozess des Fake-Kerns und knappem GC gemessen: ohne Grenze
// 234 bis 210 MiB bei 10 und 932 bis 839 MiB bei 40 Aufrufen.
func TestToolResultSumPeakHeapAtAdapter(t *testing.T) {
	const heapCap = 64 << 20
	for _, protocol := range []string{"anthropic", "openai"} {
		for _, calls := range []int{10, 40} {
			t.Run(fmt.Sprintf("%s/%d Aufrufe", protocol, calls), func(t *testing.T) {
				f := &fakeCore{tool: textResult(nearLimitText)}
				f.model = func(w http.ResponseWriter, _ *http.Request, n int) {
					if n > 1 {
						replyDone(w, protocol)
						return
					}
					replyWithUses(w, protocol, idsFor(1, calls))
				}
				var out json.RawMessage
				peak := measurePeakHeap(func() { out, _ = runToolSum(t, protocol, f) })
				t.Logf("Spitzen-Heap-Zuwachs: %.1f MiB, Werkzeugaufrufe am Kern: %d, Modellaufrufe: %d", float64(peak)/(1<<20), f.calls, len(f.requests))
				end(t, out, "limit", 1)
				if peak > heapCap {
					t.Fatalf("Spitzen-Heap +%d MiB, Obergrenze %d MiB", peak>>20, heapCap>>20)
				}
			})
		}
	}
}

// measurePeakHeap führt fn aus und liefert den größten beobachteten Zuwachs
// des belegten Heaps gegenüber dem Stand davor (wie im script-runner).
func measurePeakHeap(fn func()) uint64 {
	// Ein knapper GC-Prozentsatz hält HeapInuse nahe am lebenden Heap, nicht am Müll.
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var (
		mu   sync.Mutex
		peak uint64
		stop = make(chan struct{})
		done = make(chan struct{})
	)
	go func() {
		defer close(done)
		tick := time.NewTicker(500 * time.Microsecond)
		defer tick.Stop()
		for {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			mu.Lock()
			if m.HeapInuse > base.HeapInuse && m.HeapInuse-base.HeapInuse > peak {
				peak = m.HeapInuse - base.HeapInuse
			}
			mu.Unlock()
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()
	fn()
	close(stop)
	<-done
	mu.Lock()
	defer mu.Unlock()
	return peak
}
