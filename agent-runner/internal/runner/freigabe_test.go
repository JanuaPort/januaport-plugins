package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// JanuaPort/januaport#2394: Wartet im letzten Werkzeug-Schritt nur eine Freigabe, endet der Lauf `freigabe`. Das Merkmal
// zählt nur zusammen mit isError und genau dem festen Wert (SEC F3); ein echter Fehler im selben Schritt geht vor.

const freigabeSentence = "Der Agenten-Lauf ist beendet und wartet auf eine Freigabe durch einen Menschen."

func TestWaitingForApprovalEnd(t *testing.T) {
	antworten := map[string]string{
		"wartet":    `{"isError":true,"_meta":{"januaport.ai/freigabe":{"wartet":true}},"content":[{"type":"text","text":"Freigabe wartet"}]}`,
		"falsch":    `{"isError":true,"_meta":{"januaport.ai/freigabe":{"wartet":false}},"content":[]}`,
		"text":      `{"isError":true,"_meta":{"januaport.ai/freigabe":{"wartet":"true"}},"content":[]}`,
		"zusatz":    `{"isError":true,"_meta":{"januaport.ai/freigabe":{"wartet":true,"x":1}},"content":[]}`,
		"kaputt":    `{"isError":true,"_meta":{"januaport.ai/freigabe":"ja"},"content":[]}`,
		"kein_err":  `{"_meta":{"januaport.ai/freigabe":{"wartet":true}},"content":[{"type":"text","text":"gut"}]}`,
		callErr:     configErrorResult,
		callOK:      `{"content":[{"type":"text","text":"gut"}]}`,
		callBadJSON: "",
	}
	for _, tc := range []struct {
		name   string
		script [][]string
		end    string
		openAI bool
	}{
		{"nur wartend", [][]string{{"wartet"}}, "freigabe", false},
		{"wartend neben Erfolg", [][]string{{callOK, "wartet"}}, "freigabe", false},
		{"zwei wartende", [][]string{{"wartet", "wartet"}}, "freigabe", false},
		{"Fehler, dann wartend", [][]string{{callErr}, {"wartet"}}, "freigabe", false},
		{"wartend und Fehler im selben Schritt", [][]string{{"wartet", callErr}}, "error", false},
		{"Fehler und wartend im selben Schritt", [][]string{{callErr, "wartet"}}, "error", false},
		{"wartend, dann Fehler", [][]string{{"wartet"}, {callErr}}, "error", false},
		{"wartend, dann Erfolg", [][]string{{"wartet"}, {callOK}}, "ok", false},
		{"ungültiges JSON neben wartend", [][]string{{callBadJSON, "wartet"}}, "error", true},
		{"Wert false", [][]string{{"falsch"}}, "error", false},
		{"Wert als Text", [][]string{{"text"}}, "error", false},
		{"Zusatz im Wert", [][]string{{"zusatz"}}, "error", false},
		{"kaputter Wert", [][]string{{"kaputt"}}, "error", false},
		{"Merkmal ohne isError", [][]string{{"kein_err"}}, "ok", false},
	} {
		for _, protocol := range []string{"anthropic", "openai"} {
			if tc.openAI && protocol != "openai" {
				continue
			}
			t.Run(protocol+"/"+tc.name, func(t *testing.T) {
				results := reached(tc.script)
				f := &fakeCore{model: toolFailureModel(protocol, tc.script), toolFor: func(n int) json.RawMessage {
					return json.RawMessage(antworten[results[n-1]])
				}}
				r, _, logs := setup(t, f)
				_, out := invoke(t, r, context.Background(), requestFixture(t), protocolEdit(protocol))
				end(t, out, tc.end, len(tc.script)+1)
				if !strings.Contains(logs.String(), `"end":"`+tc.end+`"`) {
					t.Fatal(logs.String())
				}
				if tc.end != "freigabe" {
					if strings.Contains(string(out), freigabeSentence) || tc.end == "error" && !strings.Contains(string(out), toolsSentence) {
						t.Fatal("falscher Satz: " + string(out))
					}
					return
				}
				var answer struct {
					IsError bool
					Content []struct{ Text string }
				}
				if json.Unmarshal(out, &answer) != nil || !answer.IsError || len(answer.Content) != 2 || answer.Content[0].Text != freigabeSentence || answer.Content[1].Text != "fertig" {
					t.Fatal("Satz oder Bericht fehlt: " + string(out))
				}
				if strings.Contains(string(out), `"detail"`) {
					t.Fatal("Ende mit Detail: " + string(out))
				}
			})
		}
	}
}
