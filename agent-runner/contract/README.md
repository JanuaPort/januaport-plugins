# Draht-Vertrag — agent-runner 0.2.3 (Contract 1)

Maßgeblich: `cmd/jnpt/testdata/agent-runner-contract/` des Kerns, geliefert
für JanuaPort/januaport#1099. Die sieben JSON-Dateien und SHA256SUMS wurden
byte-identisch nach `golden/` kopiert. `.gitattributes` deaktiviert für diese
Dateien die Zeilenenden-Konvertierung. Der Test pinnt auch den Hash der
erweiterten SHA256SUMS. #1193 ergänzt `model_request_openai.json`,
`model_response_openai_ok.json` und `run_agent_request_openai.json`;
die sieben ursprünglichen JSON-Dateien bleiben unverändert.

## Eingang und Meldung

MCP `tools/list`: genau ein Werkzeug `run_agent`; Ergebnis-Metadaten
`_meta["januaport.ai/runner"] = {contract: 1, max_wall_s: 86400, protocols: ["anthropic","openai"], protocols_ext: ["openai-responses"], plaetze: 15}` im Standard
(bis 1.2.0: `max_wall_s: 300`, ohne `plaetze`). `plaetze` ist eine ganze Zahl von 1 bis 1000 aus dem Speicherlimit
des Containers (README „Speicher bei parallelen Läufen“, JanuaPort/januaport#2370); er steht immer da, auch bei 1,
denn ein fehlender Schlüssel heißt „älterer Läufer“. Ein Kern, der ihn nicht liest, ignoriert ihn.
`protocols_ext` (ab 1.1.0, #1846) trägt die Protokolle, die ein älterer Kern nicht kennt: Er ignoriert den Schlüssel,
während ein unbekannter Wert in `protocols` die ganze Meldung ungültig machte.
Die gemeldete ganzzahlige Wandzeit wird selbst eingehalten, der Kern nimmt
`min(Meldung, Freigabe)`. Die Kennung 1 ist unabhängig vom script-runner 2.

MCP `tools/call`: `name: run_agent`, arguments aus `run_agent_request.json`,
`Authorization: Bearer <runtime-key>` und die beiden Golden-Lauf-Header.
Das Lauf-Token steht ausschließlich in `X-Jnpt-Run-Token`; die ID muss mit
`arguments.run.id` übereinstimmen. Header werden auf Eindeutigkeit, Länge
und druckbare ASCII-Form geprüft. Die Beispielwerte `<lauf-token>` und
`<lauf-id>` bleiben gültige Testwerte; dieser Runner verlangt nicht das
UUID-/Token-Präfix des script-runners.

Unbekannte Argumentfelder, falsche Vertragskennung/Pfade, fehlende oder
mehrfache Lauf-Header, unpassende ID und ungültige Grenzen ergeben einen
festen Protokollfehler vor dem Lauf. Werkzeugaufrufe können auf 0 begrenzt
sein, Schritte, Wandzeit und Token-Budgets sind positiv. Körpergrenze 4 MiB.

`arguments.model.protocol` ist optional. Fehlt das Feld, gilt `anthropic`;
angegeben sind genau `anthropic`, `openai` und `openai-responses` erlaubt. Unbekannte, leere,
null oder anders typisierte Werte ergeben denselben festen Protokollfehler
vor jedem Lauf und Modellaufruf, ohne Echo des Werts. `protocol` wird bei
fehlendem Feld auch beim Enkodieren ausgelassen: das alte Golden bleibt gleich.

OpenAI-Format braucht JanuaPort mit `model.protocol` (Version folgt); ein älterer Kern schickt kein Protokoll, dann gilt Anthropic.

## Modell und Werkzeuge

Die Operator-Adresse stammt aus `JNPT_GATEWAY_URL`; Anfrage-Pfade müssen
exakt `/api/plugin/agent-runner/mcp` und `/api/plugin/agent-runner/model`
sein. Beide Wege verwenden Bearer Lauf-Token. Es gibt keine Umleitung oder
Umgebungsproxy-Nutzung. Der runtime-key bleibt auf Weg A.

`model_request.json` ist eine akzeptierte Messages-Anfrage und wird im Test
verlustfrei dekodiert/enkodiert. Die produktive Anfrage ergänzt die explizit
geforderten Cache-Marken: System als Textblock mit `cache_control`, Marke
am letzten Werkzeug und je eine am letzten Block der letzten zwei
Nutzer-Nachrichten (#2393). Das Golden bleibt als gültiges Beispiel unverändert.

Anthropic — oberste zulässige Felder: `messages`, `system`, `tools`, `tool_choice`,
`max_tokens`, `temperature`, `top_p`, `top_k`, `stop_sequences`, `thinking`,
`metadata`. Der Erzeuger setzt davon messages/system/tools/max_tokens;
**kein model, stream oder tool_choice**. Nachrichten haben nur role/content.
Erlaubte Blöcke: text, image, document, tool_use, tool_result, thinking,
redacted_thinking. Bilder/Dokumente benötigen base64-Quellen. Bilder erlauben
nur `media_type` `image/png`, `image/jpeg`, `image/gif` oder `image/webp`,
auch in verschachtelten Werkzeugergebnissen und Modellantworten. Anbieter-
Werkzeuge werden abgewiesen. Signed thinking wird nicht umgeschrieben.

Werkzeugdefinitionen stammen von `tools/list`; nur deren Namen werden
aufgerufen. MCP-Text und base64-Bilder mit einem dieser vier Medientypen
(`mimeType` in MCP, `media_type` in Messages) werden in `tool_result` projiziert,
strukturierte Ergebnisse als JSON-Text angehängt. Nicht darstellbare
Blöcke einschließlich URL-Bildern und Bildern mit anderem Medientyp werden zu:

> [Werkzeug-Inhalt in diesem Modell-Durchgang nicht darstellbar.]

Modell-Antworten verwenden den Umschlag aus `model_response_ok.json`.
Der Läufer summiert das äußere `usage.tokens_out` für das Restbudget;
die übrigen Token-Budgets prüft weiterhin der Kern. Alle assistant-Blöcke werden
angehängt; Werkzeugergebnisse folgen als eine neue user-Nachricht.

### OpenAI Chat Completions

`model_request_openai.json` zeigt `messages` mit zuerst einer `system`- und
einer `user`-Nachricht, `tools` als `type: function` mit
`function.{name,description,parameters}` und historisch `max_tokens`. Dieses
Kern-Golden bleibt byte-identisch. Seit 0.2.1 (#1228) erzeugt der Läufer
`max_completion_tokens`; das aktuelle Beispiel steht in
`proposed/model_request_openai.json`. Der Läufer setzt
weder `model` noch `stream` noch `tool_choice`; der Kern besitzt model/stream.
Die Kern-Allowlist lässt beide Token-Felder zu, außerdem `temperature`,
`top_p`, `stop` sowie `tool_choice: auto|none` zu
(`internal/modelgate/request.go`, `content.go`). Rollen dort:
system/developer/user/assistant/tool; Nachrichtenfelder:
role/content/name/tool_calls/tool_call_id. Die eigene Läuferprüfung ist enger:
nur `messages`, `tools`, `max_completion_tokens`; `max_tokens` wird allein und
zusammen mit dem neuen Feld vor dem Versand abgewiesen; nur Rollen
system/user/assistant/tool, Nachrichtenfelder role/content/tool_calls/tool_call_id und Text statt Inhaltsteilen.
`developer`, Bild-/Textteile und andere zusätzliche Kern-Felder werden abgewiesen.

Je Modellaufruf gilt `min(MaxTokensPerAnswer, Restbudget tokens_out)`, auch nach
angehängten Werkzeugergebnissen. `MaxTokensPerAnswer = 8192` steht in
`internal/runner/conversation.go`: achtmal mehr Raum für längere Antworten
als zuvor, bei weiterhin begrenzter einzelner Antwort. Restbudget bedeutet
Profil-`limits.tokens_out` minus bisheriges äußeres `usage.tokens_out` aller
Modellantworten. Bei Restbudget ≤ 0 endet der Lauf vor einem weiteren
Modellaufruf als `limit/tokens_out`. Fehlende Nutzung zählt als 0; negative
Werte erhöhen das Budget nicht. OpenAI sendet dafür ausschließlich
`max_completion_tokens`, Anthropic weiterhin `max_tokens`. Alle Profilbudgets
und tatsächlichen Token-Summen prüft weiterhin der Kern.
Ein HTTP-400-Fehler wegen eines unbekannten Felds beendet den
Lauf; es gibt keinen automatischen Wiederholungsaufruf mit `max_tokens`.

Anbieterquellen (abgerufen am 2026-10-28):

- [OpenAI Chat Completions](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create):
  `max_completion_tokens` begrenzt Ausgabe einschließlich Reasoning-Tokens;
  `max_tokens` ist zugunsten dieses Felds veraltet.
- [vLLM ChatCompletionRequest](https://docs.vllm.ai/en/latest/api/vllm/entrypoints/openai/chat_completion/protocol/):
  dokumentiert `max_completion_tokens`; `max_tokens` ist veraltet.
- [Ollama OpenAI-Kompatibilität](https://docs.ollama.com/api/openai-compatibility):
  nennt bisher nur `max_tokens`. Auch der abgerufene
  [Request-Typ](https://github.com/ollama/ollama/blob/main/openai/openai.go)
  enthält nur dieses Feld. Unterstützung und wirksame Begrenzung durch
  `max_completion_tokens` sind damit für Ollama nicht belegt.

`model_response_openai_ok.json` zeigt den unveränderten Gateway-Umschlag:
`response.choices[0].message`, `finish_reason` am ersten Choice. Der Läufer
übernimmt den Text und Funktionsaufrufe, projiziert nur die erlaubten
Nachrichtenfelder und hängt die Assistant-Nachricht an. Provider-Metadaten
bleiben außerhalb der Historie, auch je Aufruf in `tool_calls` (Ollama nennt
dort zusätzlich `index`, JanuaPort/januaport#2305). Funktionsargumente sind JSON-Strings.
Werkzeugergebnisse folgen als einzelne `role: tool`-Nachrichten mit passender
`tool_call_id`. Text und `structuredContent` werden als Text übertragen;
`structuredContent` entfällt (in allen Protokollen), wenn ein Textblock denselben
JSON-Wert trägt. Andere MCP-Blöcke werden zum oben genannten festen Platzhalter.

Bei syntaktisch ungültigen oder nicht objektförmigen `arguments` erfolgt
kein MCP-Werkzeugaufruf. Die korrelierte tool-Nachricht enthält den festen
Text „Werkzeug-Eingabe ist kein gültiges JSON-Objekt.“; der Aufrufversuch
zählt lokal gegen das Werkzeugbudget und gilt als gescheiterter Aufruf
(Ende `error/tools`, siehe unten). Das entspricht der Fehlerergebnis-
Semantik von MCP, ohne ein im OpenAI-Vertrag unbekanntes `is_error`-Feld.
Im Anthropic-Pfad weist die vorhandene Inhaltsprüfung ungültiges `input`
bereits beim Lesen der Modellantwort ab.

`stop` ohne Werkzeugaufrufe beendet mit `ok` (oder `error/tools`, wenn der letzte
Werkzeug-Schritt scheiterte); `tool_calls` führt die
aufgelisteten Werkzeuge aus; `length` ergibt `limit/tokens_out`. Leere
`choices`, unbekannte Stop-Gründe und unzulässige Nachrichten ergeben
`error/gateway`. `content_filter` nutzt die bestehende Ende-Klasse `limit`
mit dem Detail `content_filter` in `_meta["januaport.ai/run"]` und im Lauf-Log;
Text und Werkzeugaufrufe einer solchen Antwort werden verworfen. Contract 1
und die Ende-Klassen bleiben unverändert. Der aktuelle Kern übernimmt nur
seine bekannten Grenzdetails; `content_filter` bleibt daher im Runner-Ergebnis
und Runner-Log unterscheidbar, wird vom Kern-Audit noch nicht übernommen.
Werkzeugfreigabe, ID-Eindeutigkeit, Grenzen, Fehlerklassen
und Lauf-Protokoll sind für beide Adapter dieselben.
Der Kern liest Nutzung aus `response.usage.prompt_tokens` und
`completion_tokens` der Anbieterantwort und gibt sie im äußeren `usage`
als `tokens_in`/`tokens_out` weiter; der Läufer summiert ausschließlich dieses
äußere `usage.tokens_out`, nicht die Anbieter-Nutzung in `response.usage`.

## Ende und neue Referenzdateien zur Übernahme

Erfolg entspricht `run_agent_response_ok.json`. Das SDK ergänzt die eigene
Server-Identität in `_meta`; der fachliche Golden-Test entfernt ausschließlich
`io.modelcontextprotocol/serverInfo` (wie der script-runner-Vertrag).
Ein zusätzlicher Test vergleicht den Ergebnis-Erzeuger ohne Transport exakt.

Das OpenAI-Anfragebeispiel unter `proposed/model_request_openai.json` zeigt
den Feldwechsel aus #1228. Alle Modell-Anfragebeispiele bleiben bei 1024 und
byte-identisch: Das Anthropic-Golden ist ein fester Roundtrip-Test, kein
erzeugter Lauf mit dem Profilbudget aus `run_agent_request.json` (20000).
Der erzeugende OpenAI-Vergleich und der Anthropic-Bytevergleich setzen ihr
Profilbudget ausdrücklich auf 1024. Der OpenAI-Adaptertest übergibt weiterhin
explizit 1024; das ältere OpenAI-Kern-Golden bleibt historische Referenz.
Ein Golden-Wechsel würde den gepinnten SHA256-Vertragsabgleich brechen.
Die Ende-Vorschläge stehen ebenfalls in `proposed/`:

| Datei | Ende / Detail |
|---|---|
| `run_agent_response_limit.json` | limit / steps (Satz nennt die Grenze Schritte) |
| `run_agent_response_provider.json` | error / provider |
| `run_agent_response_rejected.json` | error / rejected |
| `run_agent_response_cancelled.json` | cancelled |
| `run_agent_response_revoked.json` | revoked |
| `run_agent_response_error.json` | error / gateway |
| `run_agent_response_tools.json` | error / tools (letzter Werkzeug-Schritt gescheitert, JanuaPort/januaport#1338) |
| `run_agent_response_tools_bericht.json` | error / tools mit dem Bericht des Modells als zweitem Block (JanuaPort/januaport#2394) |
| `run_agent_response_freigabe.json` | freigabe, mit dem Bericht des Modells als zweitem Block (JanuaPort/januaport#2394) |
| `run_log_ok.json` | Inhaltfreies Lauf-Protokoll, Dauer für Vergleich auf 0 gesetzt |

Fehler-Ergebnisse tragen `isError: true`, `steps` und optional `detail`.
Lokale Grenzen: steps, tool_calls, wall, tokens_out (Restbudget);
Modellende max_tokens (Anthropic) bzw. length (OpenAI) → tokens_out,
auch wenn nach der gekürzten Antwort noch Restbudget vorhanden ist.
Die gekürzten Inhalte und Werkzeugaufrufe werden verworfen. Der feste Ende-Satz
unterscheidet Antwortgrenze und Laufbudget nicht. Einen zusätzlichen
Freitext-Grund wie „Antwort länger als MaxTokensPerAnswer“ gibt es in Contract 1
nicht; dafür wäre eine Vertragsänderung mit dem Kern erforderlich.
Grenzdetails des Kerns werden aus steps/tool_calls/wall/tokens_in/tokens_out
übernommen, unbekannte Details zu gateway. HTTP 401/403 auf beiden inneren
Wegen ergibt revoked; die Fehlerklassen cancelled/revoked ebenso. Unbekannte
Klassen, ungültiges JSON oder Transportfehler ergeben error/gateway.
`error.message` und provider_status werden nicht übernommen (AG8).
Für `error/rejected` gilt unabhängig vom abgewiesenen Feld der feste Satz:
„Der Modell-Durchgang hat die Anfrage des Agenten-Läufers abgewiesen.“ Das
unveränderliche Kern-Golden `model_error_rejected.json` enthält weiterhin
den alten Durchgangstext; dieser wird verworfen, nicht als Läuferantwort benutzt.

Werkzeug-Fehler (JanuaPort/januaport#1338): Ein Werkzeug-Ergebnis mit `isError: true`
und der feste Fehler bei ungültigem JSON gehen weiter als Daten an das Modell. Endet
das Modell, und im letzten Werkzeug-Schritt scheiterte mindestens ein Aufruf, endet
der Lauf `error` mit dem Detail `tools` (`proposed/run_agent_response_tools.json`).
Maßgeblich ist nur der letzte Werkzeug-Schritt: Ein Fehler, nach dem ein Schritt ohne
Fehler folgt, bleibt `ok`, ebenso ein Lauf ohne Aufruf. Die Wertung liest nur
`isError`, nie Inhalte, und kommt nie vom Modell. Bewusst hingenommen sind
Falsch-Rot (letzte Abfrage ergibt „nicht gefunden“ als Fehler, das Modell antwortet
richtig) und Rest-Grün (früher gescheiterter Schreibaufruf, danach erfolgreiches
Lesen); beides lässt sich nur mit einer Inhaltsprüfung unterscheiden. Contract 1 und
die Ende-Klassen bleiben. Ein älterer Kern kennt das Detail nicht, lässt es weg
und behält `error`, also nie Grün; ein älterer Läufer verhält sich
wie bisher.

Bericht trotz Werkzeug-Fehler (JanuaPort/januaport#2394): Nur bei `error/tools` hat das
Modell regulär geendet. Sein Text folgt dann als zweiter Textblock, der erste bleibt der
feste Satz. Ohne Text bleibt es bei einem Block. Ein Kern ohne diese Lesart ersetzt den
ganzen Inhalt durch seinen Satz, ein älterer Läufer schickt nur den ersten Block. Jedes
andere Ende außer `freigabe` trägt nie Modelltext.

Ende `freigabe` (JanuaPort/januaport#2394): Scheiterten im letzten Werkzeug-Schritt nur
Aufrufe, deren Ergebnis `isError: true` und `_meta["januaport.ai/freigabe"]` mit genau
`{"wartet": true}` trägt, wartet der Lauf auf einen Menschen. Ein anderer Fehler im selben
Schritt oder ein anderer Wert des Merkmals ergibt `error/tools`. Das Merkmal setzt nur der
Kern. Ein älterer Kern liest das unbekannte Ende als `error`, ein älterer Läufer meldet
`error/tools`. Reihenfolge der Auslieferung: erst der Kern, dann der Läufer.

Feste Sätze je Detail (JanuaPort/januaport#1335): Bei `limit` nennt der Satz die
Grenze, bei `error/tools` den Werkzeug-Fehler; das Detail selbst steht nie im Satz.

| Ende / Detail | Satz |
|---|---|
| limit / steps | Der Agenten-Lauf hat die Grenze für Schritte erreicht und ist beendet. |
| limit / tool_calls | Der Agenten-Lauf hat die Grenze für Werkzeug-Aufrufe erreicht und ist beendet. |
| limit / tokens_in | Der Agenten-Lauf hat die Grenze für Eingabe-Tokens erreicht und ist beendet. |
| limit / tokens_out | Der Agenten-Lauf hat die Grenze für Ausgabe-Tokens erreicht und ist beendet. |
| limit / wall | Der Agenten-Lauf hat die Grenze für die Laufzeit erreicht und ist beendet. |
| limit / content_filter | Der Modellanbieter hat die Antwort gefiltert; der Agenten-Lauf ist beendet. |
| limit / anderes | Der Agenten-Lauf hat eine seiner Grenzen erreicht und ist beendet. |
| error / tools | Der Agenten-Lauf ist beendet, weil im letzten Werkzeug-Schritt ein Aufruf gescheitert ist. |

Der Kern übersetzt die Sätze in eigene (Antwort und Audit des Kerns nennen dieselbe
Grenze); der Satz des Läufers erreicht den Aufrufer nie unverändert.

Beide ausgehenden HTTP-Pfade begrenzen Antwortkörper im Bearer-Transport auf
höchstens 4 MiB (genau 4 MiB werden angenommen, ein weiteres Byte nicht). Diese Sperre gilt beim Lesen und benötigt keinen Fristablauf. Vor
`session.Close()` wird der Lauf-Kontext abgebrochen, auch nach erfolgreichem
Lauf; dadurch endet das vom SDK abgekoppelte Cleanup innerhalb des Laufs.

Das Lauf-Log enthält zusätzlich optional `detail`: ausschließlich das feste,
bereits klassifizierte Ende-Detail, keine Anbietertexte oder unbekannten Werte.
Bei Erfolg fehlt das Feld; `run_log_ok.json` bleibt byte-identisch.

JanuaPort/januaport#1650: Zwei weitere optionale Felder gibt es nur im Lauf-Log, nie im
Ergebnis an den Kern. `reason` hat den einzigen Wert `eingabe_leer`: Eine leere oder nur aus
Leerraum bestehende `input` endet vor MCP-Sitzung und Modellaufruf als `error/eingabe_leer`
mit `steps: 0`. Das Detail `eingabe_leer` steht in der geschlossenen Detailmenge des Kerns
(`internal/agentende`); ein Kern ohne es verwirft das Detail und behält das Ende `error`. `provider_status` ist bei `error/provider` der Zahlenstatus
aus `error.provider_status` des Kern-Umschlags, nur im Bereich 100 bis 599. Typ und Text
der Anbieter-Fehlermeldung sieht der Läufer nicht: `model_error_provider.json` trägt nur
einen festen Satz. Dafür bräuchte der Kern im Umschlag gekürzte, geschwärzte Felder
`error.provider_type` und `error.provider_message`.

Die sieben Ende-Beispiele sind Vorschläge für den Kern, keine nachträgliche
Änderung seines gelieferten Vertrags. Eine Live-Abnahme steht aus.

### OpenAI Responses

Seit 1.1.0 (JanuaPort/januaport#1846), Protokoll `openai-responses`, Pfad beim Anbieter `/v1/responses`. **Aus den
SDK-Typen von openai-python (`types/responses`) abgeleitet, nicht live belegt**; die Beispiele unter `proposed/`
tragen das in `_quelle`: `model_request_openai_responses.json` (erste Runde),
`model_response_openai_responses_tools.json` (Reasoning und `function_call`),
`model_request_openai_responses_round2.json` (zweite Runde, Items unverändert zurück) und
`model_response_openai_responses_ok.json` (Endantwort).

- **Anfrage:** genau `input`, `instructions`, `tools`, `tool_choice` (nur `"auto"`, nur mit Werkzeugen),
  `max_output_tokens` (ganzzahlig, mindestens 1, je Modellaufruf `min(MaxTokensPerAnswer, Restbudget)`). **Nie**
  `store`, `include`, `reasoning`, `model`, `stream`, `previous_response_id`, `conversation`, `background`,
  `prompt`, `parallel_tool_calls`: `store:false` und `include` setzt der Kern fest. Werkzeuge flach:
  `{type:"function", name, description, parameters, strict:false}` (ab 1.1.1: ohne `strict` prüft die Responses-API
  streng und behandelt jedes Feld als Pflicht, JanuaPort/januaport#1846), ohne `defer_loading`, `allowed_callers`, `output_schema`.
- **Items in `input`** (Positivliste, SEC S1/S2): `message` (Nutzer: `input_text`; Assistent: `output_text` nur mit
  leeren `annotations`/`logprobs`, oder `refusal`; ab 1.1.1 optional `phase` mit `"commentary"` oder `"final_answer"`, nur
  am Assistenten, SEC C1 in JanuaPort/januaport#1846), `function_call` (`id`, `call_id`, `name`, `arguments` als String,
  `status`, `caller` nur `{type:"direct"}`; `namespace`/`async` abgewiesen), `function_call_output` (`call_id`,
  `output` als Text), `reasoning` (`id`, `status`, `encrypted_content`, `summary`, `content`). `item_reference`, jeder
  unbekannte Typ, Bilder, Dateien und `file_id` werden abgewiesen. Das Werkzeugergebnis hat dieselbe
  Text-Projektion wie bei Chat Completions (Platzhalter für Nichttext).
- **Antwort** im Umschlag des Kerns (`response`, `usage.tokens_in/tokens_out`): gelesen werden `status`,
  `incomplete_details.reason` und `output`. Nur bei `completed` werden die Items geprüft und unverändert in
  Reihenfolge angehängt. Ein unbekannter oder unzulässiger Item-Typ ergibt `error/rejected`. Eine andere
  Status-Angabe (`in_progress`, `queued`, `cancelled`, fehlend) oder ein leeres `output` ergibt `error/gateway`.
- **Ende:** `completed` ohne Aufruf `ok`, mit Aufrufen weiter; `incomplete` + `max_output_tokens` →
  `limit/tokens_out`, `incomplete` + `content_filter` → `limit/content_filter`, jeder andere oder fehlende Grund →
  `error/gateway`, nie Wiederholung, nie Ausführung gekürzter Aufrufe; `failed` → `error/provider`; Restbudget
  unter 16 (`MinOutputTokens`, vermutet) → vorab `limit/tokens_out` ohne Anfrage; Summe aus Werkzeugergebnissen und
  Modell-Antworten über 4 MiB → `limit/tokens_in`. Der Verbrauch kommt aus dem äußeren `usage.tokens_out` des Kerns.
