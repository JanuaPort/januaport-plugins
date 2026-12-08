package runner

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

// logLine liest die genau eine JSON-Zeile des Lauf-Protokolls.
func logLine(t *testing.T, logs *lockedBuffer) map[string]any {
	t.Helper()
	var line map[string]any
	if e := json.Unmarshal([]byte(strings.TrimSpace(logs.String())), &line); e != nil {
		t.Fatalf("Lauf-Protokoll ist keine einzelne JSON-Zeile: %q", logs.String())
	}
	return line
}

// JanuaPort/januaport#1650: Eine leere erste Nutzernachricht beantwortet Anthropic mit 400.
// Der Läufer schickt sie nie los: kein Modellaufruf, nicht einmal eine MCP-Sitzung.
func TestEmptyInputNeverReachesProvider(t *testing.T) {
	for _, protocol := range []string{"anthropic", "openai"} {
		for name, input := range map[string]string{"leer": "", "leerzeichen": "   ", "zeilenumbruch_tab": "\n\t \r\n"} {
			t.Run(protocol+"_"+name, func(t *testing.T) {
				var requests atomic.Int32
				core := &fakeCore{before: func(http.ResponseWriter, *http.Request) bool { requests.Add(1); return false }}
				r, _, logs := setup(t, core)
				q := requestFixture(t)
				q.Arguments.Input = input
				_, out := invoke(t, r, context.Background(), q, protocolEdit(protocol))
				end(t, out, "error", 0)
				if !strings.Contains(string(out), `"detail":"eingabe_leer"`) || !strings.Contains(string(out), `"isError":true`) || !strings.Contains(string(out), emptyInputSentence) {
					t.Fatalf("fester Fehler fehlt: %s", out)
				}
				if got := requests.Load(); got != 0 {
					t.Fatalf("%d Anfragen an den Kern, erwartet 0", got)
				}
				line := logLine(t, logs)
				if line["end"] != "error" || line["detail"] != "eingabe_leer" || line["reason"] != "eingabe_leer" || line["steps"] != float64(0) {
					t.Fatalf("Lauf-Protokoll: %v", line)
				}
			})
		}
	}
}

// Gegenprobe: Eine Eingabe mit Inhalt läuft weiter, auch mit Rand-Leerraum.
func TestNonEmptyInputStillRuns(t *testing.T) {
	for _, protocol := range []string{"anthropic", "openai"} {
		t.Run(protocol, func(t *testing.T) {
			core := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
				if protocol == "openai" {
					openAIReply(w, `{"role":"assistant","content":"fertig"}`, "stop")
					return
				}
				modelReply(w, `[{"type":"text","text":"fertig"}]`, "end_turn")
			}}
			r, _, logs := setup(t, core)
			q := requestFixture(t)
			q.Arguments.Input = "  x \n"
			_, out := invoke(t, r, context.Background(), q, protocolEdit(protocol))
			end(t, out, "ok", 1)
			if len(core.requests) != 1 {
				t.Fatalf("%d Modellaufrufe, erwartet 1", len(core.requests))
			}
			if _, has := logLine(t, logs)["reason"]; has {
				t.Fatal("reason ohne Grund")
			}
		})
	}
}

// Der Läufer sieht den Text des Anbieters nie: Der Kern gibt ihn nicht weiter (AG8). Im
// Container-Protokoll steht deshalb nur der Zahlenstatus, den der Kern mitschickt.
func TestProviderStatusInLogLineOnly(t *testing.T) {
	for _, protocol := range []string{"anthropic", "openai"} {
		for _, tc := range []struct {
			name, body string
			want       any
		}{
			{"400", `{"error":{"class":"provider","message":"` + secret + `","provider_status":400}}`, float64(400)},
			{"529", `{"error":{"class":"provider","message":"` + secret + `","provider_status":529}}`, float64(529)},
			{"ohne_status", `{"error":{"class":"provider","message":"` + secret + `"}}`, nil},
			{"unter_100", `{"error":{"class":"provider","message":"` + secret + `","provider_status":99}}`, nil},
			{"ueber_599", `{"error":{"class":"provider","message":"` + secret + `","provider_status":600}}`, nil},
			{"negativ", `{"error":{"class":"provider","message":"` + secret + `","provider_status":-400}}`, nil},
			{"als_text", `{"error":{"class":"provider","message":"` + secret + `","provider_status":"400"}}`, nil},
			{"andere_klasse", `{"error":{"class":"rejected","message":"` + secret + `","provider_status":400}}`, nil},
		} {
			t.Run(protocol+"_"+tc.name, func(t *testing.T) {
				core := &fakeCore{model: func(w http.ResponseWriter, r *http.Request, n int) {
					w.WriteHeader(http.StatusBadGateway)
					_, _ = io.WriteString(w, tc.body)
				}}
				r, _, logs := setup(t, core)
				_, out := invoke(t, r, context.Background(), requestFixture(t), protocolEdit(protocol))
				end(t, out, "error", 1)
				if strings.Contains(string(out)+logs.String(), secret) {
					t.Fatal("Anbietertext durchgereicht")
				}
				if strings.Contains(string(out), "provider_status") {
					t.Fatalf("Zahlenstatus im Ergebnis an den Kern: %s", out)
				}
				if got := logLine(t, logs)["provider_status"]; got != tc.want {
					t.Fatalf("provider_status im Protokoll = %v, erwartet %v", got, tc.want)
				}
			})
		}
	}
}
