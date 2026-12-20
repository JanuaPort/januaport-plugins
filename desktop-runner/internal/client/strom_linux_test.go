package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

func stromKind(mode string, f *os.File, must func(error)) {
	ziel, err := os.Readlink("/proc/self/fd/2")
	must(err)
	_, _ = fmt.Fprint(os.Stderr, "KIND_CANARY")
	must(os.WriteFile(f.Name()+".stderr", []byte(ziel), 0600))
	if mode == "stromTool" {
		must(frame.Write(os.Stdout, frame.ToolCall{Type: "tool_call", ID: 1, Name: "etl_stream", Arguments: json.RawMessage(`{}`)}))
		b, e := frame.Read(io.TeeReader(os.Stdin, f), frame.MaxJobFrame)
		must(e)
		if !bytes.Contains(b, []byte(`"isError":true`)) {
			os.Exit(1)
		}
		return
	}
	must(frame.Write(os.Stdout, frame.ETLOpen{Type: "etl_open", ID: 1, Integration: "erp", QueryID: "q"}))
	must(frame.Write(os.Stdout, frame.ETLNext{Type: "etl_next", ID: 1}))
	if mode == "stromKanal" {
		_, e := io.CopyN(f, os.Stdin, 32)
		must(e)
		os.Exit(1)
	}
	b, e := frame.Read(io.TeeReader(os.Stdin, f), frame.MaxJobFrame)
	must(e)
	must(os.WriteFile(f.Name()+".antwort", b, 0600))
}

func stromKern(t *testing.T, mode string, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	b, _ := io.ReadAll(r.Body)
	if r.Method != "POST" || r.URL.RequestURI() != "/api/device/v1/etl/stream" || !slices.Equal(r.Header.Values("Authorization"), []string{"Bearer jnpt_synthetic"}) || !slices.Equal(r.Header.Values("X-Jnpt-Run-Token"), []string{"RUN_SECRET"}) || !slices.Equal(r.Header.Values("X-Jnpt-Desktop-Contract"), []string{"7"}) || r.Header.Get("Content-Type") != "application/json" || r.Header.Get(appTokenHeader) != "" || !l1JSONEqual(b, []byte(`{"integration":"erp","query_id":"q"}`)) {
		t.Error("Stromauftrag")
	}
	w.Header().Set("X-Privat", "RUN_SECRET")
	if code, err := strconv.Atoi(strings.TrimPrefix(mode, "strom")); err == nil && code >= 400 {
		w.Header().Set("Retry-After", "23")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, "jnpt_synthetic RUN_SECRET")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	switch mode {
	case "stromUmlenkung":
		http.Redirect(w, r, "/fremd?RUN_SECRET", 307)
	case "strom", "stromWiderruf":
		grund := "fertig"
		if mode == "stromWiderruf" {
			grund = "widerrufen"
		}
		_, _ = fmt.Fprintf(w, "{\"a\":1}\n{\"t\":\"end\",\"grund\":%q}\n", grund)
	case "stromWall", "stromKanal":
		data := "x"
		if mode == "stromKanal" {
			data = strings.Repeat("x", frame.MaxETLChunkRaw)
		}
		_, _ = io.WriteString(w, data)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("HTTP-Strom blieb offen")
		}
	default:
		t.Error("Strom trotz Sperre")
	}
}

func pruefeStromErgebnis(t *testing.T, mode string, b []byte) {
	t.Helper()
	var obj map[string]json.RawMessage
	if json.Unmarshal(b, &obj) != nil || bytes.Contains(b, []byte("RUN_SECRET")) || bytes.Contains(b, []byte("jnpt_synthetic")) || bytes.Contains(b, []byte("KIND_CANARY")) {
		t.Error("Berichtsgrenze")
	}
	want := map[string]string{"strom": "fertig", "stromWiderruf": "abgebrochen", "stromWall": "abgebrochen", "stromKanal": "abgebrochen", "stromUmlenkung": "vertrag"}[mode]
	if strings.HasPrefix(mode, "strom4") {
		want = "abgewiesen"
	}
	var report struct{ Status string }
	if want == "" {
		if obj["stream"] != nil {
			t.Error("unerlaubter Strombericht")
		}
		return
	}
	if json.Unmarshal(obj["stream"], &report) != nil || report.Status != want {
		t.Errorf("Stromstatus %q statt %q", report.Status, want)
	}
	if mode == "strom" {
		golden, err := os.ReadFile("../../contract/golden-v7/result.json")
		obj["finished_at"] = encode("2026-12-20T12:00:00Z")
		obj["commit"] = encode(strings.Repeat("a", 64))
		if err != nil || !l1JSONEqual(encode(obj), golden) {
			t.Error("Ergebnis weicht vom Golden ab", err)
		}
	}
}

func TestStromAdapter(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	for _, mode := range []string{"strom", "strom401", "strom403", "strom409", "strom429", "stromWiderruf", "stromWall", "stromKanal", "stromUmlenkung", "stromOhne", "stromPaket", "strom6", "stromTool"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", mode)
			r := sandboxProbe(t, ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}, dir, mode, probeDigest, []byte("pass"))
			end, detail := "ok", ""
			switch mode {
			case "stromOhne":
				end, detail = "limit", "frame"
			case "stromPaket":
				end, detail = "refused", "state"
			case "stromWall":
				end, detail = "limit", "wall"
			case "stromKanal":
				end, detail = "limit", "sandbox_lost"
			}
			if r.End != end || r.Detail != detail {
				t.Errorf("%s/%s statt %s/%s", r.End, r.Detail, end, detail)
			}
			if mode == "stromPaket" {
				return
			}
			stderr, _ := os.ReadFile(dir + "/stdin.stderr")
			b, err := os.ReadFile(dir + "/stdin")
			if string(stderr) != "/dev/null" || err != nil || len(b) == 0 || bytes.Contains(b, []byte("RUN_SECRET")) || bytes.Contains(b, []byte("jnpt_synthetic")) {
				t.Error("stdin/stderr")
			}
			if mode == "stromKanal" && !bytes.Contains(b, []byte("etl_chunk")) {
				t.Error("kein Teilstück")
			}
			if mode == "strom6" || mode == "stromUmlenkung" || strings.HasPrefix(mode, "strom4") {
				want := frame.ETLEnd{Type: "etl_end", ID: 1, Status: "vertrag"}
				if strings.HasPrefix(mode, "strom4") {
					want.Status = "abgewiesen"
					want.Code, _ = strconv.Atoi(mode[5:])
					want.RetryAfterS = 23
				}
				raw, _ := os.ReadFile(dir + "/stdin.antwort")
				if !l1JSONEqual(raw, encode(want)) {
					t.Error("falscher etl_end")
				}
			}
		})
	}
}

func TestStromKeinFremddial(t *testing.T) {
	a := l1API(t, func(http.ResponseWriter, *http.Request) { t.Error("fremder Zugriff") })
	b := l1API(t, func(http.ResponseWriter, *http.Request) {})
	tr := a.http.Transport.(*http.Transport)
	if tr.Proxy != nil || a.http.Timeout != 0 || tr.ResponseHeaderTimeout != 0 {
		t.Fatal("Proxy oder Frist")
	}
	c, err := tr.DialContext(t.Context(), "tcp", strings.Split(strings.TrimPrefix(b.base, "http://"), "/")[0])
	if c != nil {
		_ = c.Close()
	}
	if err != ErrProtocol {
		t.Fatal("fremdes Ziel zugelassen")
	}
}

func TestStromKeinRueckfallBeiAnderemFehler(t *testing.T) {
	for _, code := range []int{400, 401, 503} {
		calls := 0
		a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"error":{"class":"invalid","message":"Fehler"}}`)
		})
		if err := a.Server("rootless"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Heartbeat(t.Context(), Heartbeat{Contract: 7}); err == nil || calls != 1 || a.Contract() != 7 {
			t.Fatal("Heartbeat", code)
		}
		if _, err := a.Pair(t.Context(), "aaaaaaaaaaaaaaaa.ABCD-EFGH-JKMN", "test"); err == nil || calls != 2 || a.Contract() != 7 {
			t.Fatal("Pair", code)
		}
	}
}
