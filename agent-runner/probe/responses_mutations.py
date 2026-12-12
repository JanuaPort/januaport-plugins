"""#1846 mutation evidence for the openai-responses protocol; exclusive worktree access required.

python agent-runner/probe/responses_mutations.py [running-go-container]
The container must mount the whole checkout and use agent-runner as its workdir.
Without a container argument, use local Go. Restore every file byte-for-byte.
Reports go to the system temp directory, never into the repository.
"""
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
A = "internal/openairesponses/adapter.go"
C = "internal/runner/contract.go"
G = "internal/runner/gateway.go"
H = "internal/runner/conversation.go"
L = "internal/runner/loop.go"
S = "internal/runner/server.go"

# Each mutation keeps the code compilable, so only behavioral failures count.
CASES = [
    ("Top-Level-Allowlist entfernt", "TestValidateRejects", A, '!only(m, "input", "instructions", "tools", "tool_choice", "max_output_tokens")', 'false'),
    ("store erlaubt", "TestValidateRejects", A, '"input", "instructions", "tools", "tool_choice", "max_output_tokens")', '"input", "instructions", "tools", "tool_choice", "max_output_tokens", "store")'),
    ("previous_response_id erlaubt", "TestValidateRejects", A, '"input", "instructions", "tools", "tool_choice", "max_output_tokens")', '"input", "instructions", "tools", "tool_choice", "max_output_tokens", "previous_response_id")'),
    ("store in der Anfrage", "TestRequestNeverCarriesCoreOwnedOrStateFields|TestResponsesRequestShapeAtAdapter", A, 'type Request struct {', 'type Request struct {\n\tStore bool `json:"store"`'),
    ("tool_choice auch ohne Werkzeuge", "TestRequestNeverCarriesCoreOwnedOrStateFields", A, 'if len(tools) > 0 {\n\t\tr.ToolChoice = "auto"\n\t}', 'r.ToolChoice = "auto"'),
    ("Werkzeug-Formpruefung entfernt", "TestValidateRejects", A, '!only(t, "type", "name", "description", "parameters") ||', 'false ||'),
    ("tool_choice jede Form", "TestValidateRejects", A, 'string(choice) != `"auto"`', 'string(choice) != `"auto"` && false'),
    ("Unbekannter Item-Typ erlaubt", "TestValidateRejects|TestParseResponseUnknownOrUnsafeItem", A, 'valid := false\n\tswitch typ {', 'valid := typ != "message" && typ != "function_call" && typ != "function_call_output" && typ != "reasoning"\n\tswitch typ {'),
    ("namespace erlaubt", "TestValidateRejects|TestParseResponseUnknownOrUnsafeItem", A, '"type", "id", "call_id", "name", "arguments", "status", "caller")', '"type", "id", "call_id", "name", "arguments", "status", "caller", "namespace", "async")'),
    ("Programm-caller erlaubt", "TestValidateRejects|TestParseResponseUnknownOrUnsafeItem", A, 'return ok && only(caller, "type") && string(caller["type"]) == `"direct"`', 'return ok && caller != nil'),
    ("Annotationen erlaubt", "TestValidateRejects|TestParseResponseUnknownOrUnsafeItem", A, 'emptyOrAbsent(p["annotations"])', 'true'),
    ("Ergebnis als Teile-Liste erlaubt", "TestValidateRejects", A, 'nonEmptyString(m["call_id"]) && isString(m["output"])', 'nonEmptyString(m["call_id"])'),
    ("Assistent mit Nutzerteil", "TestValidateRejects", A, 'case role == "user" && typ == "input_text":', 'case typ == "input_text":'),
    ("Reasoning-Zusatzfelder erlaubt", "TestValidateRejects|TestParseResponseUnknownOrUnsafeItem", A, '"type", "id", "status", "encrypted_content", "summary", "content")', '"type", "id", "status", "encrypted_content", "summary", "content", "foo")'),
    ("Antwort-Items ungeprueft", "TestParseResponseUnknownOrUnsafeItem|TestResponsesUnknownItemTypeRejectedAtAdapter", A, 'if validateItem(item) != nil {\n\t\t\treturn Response{}, ErrItem', 'if false {\n\t\t\treturn Response{}, ErrItem'),
    ("Item-Fehler wird gateway", "TestResponsesUnknownItemTypeRejectedAtAdapter", G, 'errors.Is(e, openairesponses.ErrItem)', 'false'),
    ("Status ungeprueft", "TestParseResponseMalformedEnvelope", A, '\t}\n\treturn Response{}, errPayload\n}\n\nfunc completed', '\t}\n\treturn completed(envelope.Output)\n}\n\nfunc completed'),
    ("incomplete wird Erfolg", "TestResponsesIncompleteAndFailedEndWithoutRetryAtAdapter", H, 'case openairesponses.StatusIncomplete:', 'case "x-incomplete":'),
    ("max_output_tokens wird Erfolg", "TestResponsesIncompleteAndFailedEndWithoutRetryAtAdapter", H, 'return turn{Stop: "max_tokens", TokensOut: response.TokensOut}, "", ""', 'return turn{Stop: "end_turn", TokensOut: response.TokensOut}, "", ""'),
    ("content_filter wird Fehler", "TestResponsesIncompleteAndFailedEndWithoutRetryAtAdapter", H, 'case openairesponses.ReasonContentFilter:\n\t\t\treturn turn{}, "limit", "content_filter"', 'case openairesponses.ReasonContentFilter:\n\t\t\treturn turn{}, "error", "gateway"'),
    ("Unbekannter incomplete-Grund wird Limit", "TestResponsesIncompleteAndFailedEndWithoutRetryAtAdapter", H, 'return turn{}, "error", "gateway"\n\t}\n\tc.request.Input', 'return turn{}, "limit", "tokens_out"\n\t}\n\tc.request.Input'),
    ("failed wird gateway", "TestResponsesIncompleteAndFailedEndWithoutRetryAtAdapter", H, 'case openairesponses.StatusFailed:\n\t\treturn turn{}, "error", "provider"', 'case openairesponses.StatusFailed:\n\t\treturn turn{}, "error", "gateway"'),
    ("Mindestwert entfernt", "TestResponsesRemainingBudgetBelowMinimumSendsNothingAtAdapter", H, 'return openairesponses.MinOutputTokens }', 'return 0 }'),
    ("Restbudget ignoriert", "TestResponsesUsageComesFromCoreEnvelopeAtAdapter|TestResponsesRequestShapeAtAdapter", H, 'c.request.MaxOutputTokens = maxTokens', 'c.request.MaxOutputTokens = MaxTokensPerAnswer'),
    ("Modell-Items nicht angehaengt", "TestResponsesLoopReasoningReturnsUnchangedAtAdapter", H, 'c.request.Input = append(c.request.Input, response.Output...)', '_ = response.Output'),
    ("Reasoning verworfen", "TestResponsesLoopReasoningReturnsUnchangedAtAdapter", H, 'c.request.Input = append(c.request.Input, response.Output...)', 'c.request.Input = append(c.request.Input, response.Output[len(response.Output)-1:]...)'),
    ("Historien-Deckel ohne Modell-Antworten", "TestResponsesHistoryCapCountsReasoningItemsAtAdapter", H, 'return c.outputBytes }', 'return 0 }'),
    ("Historien-Deckel vor der Ausfuehrung entfernt", "TestResponsesHistoryCapCountsReasoningItemsAtAdapter", L, 'SEC S5).\n\t\tif toolResultBytes+history.modelBytes() > MaxToolResultBytes {', 'SEC S5).\n\t\tif false {'),
    ("Historien-Deckel nach den Ergebnissen entfernt", "TestResponsesHistoryCapAfterToolResultsAtAdapter", L, 'if toolResultBytes+history.modelBytes() > MaxToolResultBytes {\n\t\t\treturn finish("limit", "tokens_in", "")\n\t\t}\n\t\tlastStepFailed', 'if false {\n\t\t\treturn finish("limit", "tokens_in", "")\n\t\t}\n\t\tlastStepFailed'),
    ("Aufruf-ID statt call_id", "TestResponsesLoopReasoningReturnsUnchangedAtAdapter|TestResponsesMultipleCallsInOneAnswerAtAdapter", A, 'out.Calls = append(out.Calls, Call{ID: typed.CallID,', 'out.Calls = append(out.Calls, Call{ID: typed.Name,'),
    ("protocols_ext fehlt", "TestAdvertisesResponsesOnlyInProtocolsExt", S, ', "protocols_ext": []string{protocolOpenAIResponses}', ''),
    ("Responses in protocols", "TestAdvertisesResponsesOnlyInProtocolsExt|TestServerAndHealth", S, '"protocols": []string{"anthropic", "openai"}', '"protocols": []string{"anthropic", "openai", protocolOpenAIResponses}'),
    ("Contract lehnt Responses ab", "TestResponsesProtocolAcceptedAndOthersStillRejected", C, ' && value != protocolOpenAIResponses)', ')'),
    ("Unbekanntes Protokoll still erlaubt", "TestResponsesProtocolAcceptedAndOthersStillRejected", C, '(value != "anthropic" && value != "openai" && value != protocolOpenAIResponses)', 'false'),
    ("Default Responses statt Anthropic", "TestProtocolDefaultAndUnknownAtAdapter|TestLegacyAnthropicRequestBytes", H, 'a.Model.Protocol == protocolOpenAIResponses', 'a.Model.Protocol == "" || a.Model.Protocol == protocolOpenAIResponses'),
]


def main():
    command = ["go"] if len(sys.argv) == 1 else ["docker", "exec", sys.argv[1], "go"]
    report = []
    failed = False
    for label, test, name, old, new in CASES:
        path = ROOT / name
        original = path.read_bytes()
        try:
            body = original.decode("utf-8")
            if body.count(old) != 1:
                raise RuntimeError(f"mutation anchor not unique: {label}")
            path.write_text(body.replace(old, new, 1), encoding="utf-8", newline="\n")
            proc = subprocess.run(command + ["test", "./internal/...", "-run", test, "-count=1", "-timeout=30s"],
                                  cwd=ROOT, text=True, encoding="utf-8", errors="replace", capture_output=True, timeout=120)
            output = proc.stdout + proc.stderr
            killed = proc.returncode != 0 and "--- FAIL:" in output and "build failed" not in output and "test timed out" not in output
            line = f"{'ROT' if killed else 'UNBELEGT'} | {label} | {test}"
            print(line, flush=True)
            report.append(line + "\n" + output)
            failed |= not killed
        finally:
            path.write_bytes(original)
    out = Path(tempfile.gettempdir()) / "agent-runner-mutations"
    out.mkdir(parents=True, exist_ok=True)
    (out / "responses.txt").write_text("\n".join(report), encoding="utf-8", newline="\n")
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
