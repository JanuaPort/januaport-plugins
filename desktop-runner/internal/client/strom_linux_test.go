package client

import (
	"bytes"
	"context"
	"encoding/base64"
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

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/etl"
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

func stromDaten(grund string) string {
	return fmt.Sprintf("{\"t\":\"row\",\"d\":{\"a\":1}}\n{\"t\":\"end\",\"grund\":%q}\n", grund)
}

func stromKern(t *testing.T, mode string, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	b, _ := io.ReadAll(r.Body)
	if r.Method != "POST" ||
		r.URL.RequestURI() != "/api/device/v1/etl/stream" ||
		!slices.Equal(r.Header.Values("Authorization"), []string{"Bearer jnpt_synthetic"}) ||
		!slices.Equal(r.Header.Values("X-Jnpt-Run-Token"), []string{"RUN_SECRET"}) ||
		!slices.Equal(r.Header.Values("X-Jnpt-Desktop-Contract"), []string{"7"}) ||
		r.Header.Get("Accept") != "application/x-ndjson" ||
		r.Header.Get("Accept-Encoding") != "identity" ||
		r.Header.Get("Content-Type") != "application/json" ||
		r.Header.Get(appTokenHeader) != "" ||
		!l1JSONEqual(b, []byte(`{"integration":"erp","query_id":"q"}`)) {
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
		http.Redirect(w, r, "/fremd?RUN_SECRET", http.StatusTemporaryRedirect)
	case "strom", "stromPlan", "stromWiderruf":
		grund := "fertig"
		if mode == "stromWiderruf" {
			grund = "widerruf"
		}
		_, _ = io.WriteString(w, stromDaten(grund))
	case "stromWall", "stromLesen", "stromKanal":
		// Vor dem Header, beim Lesen oder beim Übertragen des Stücks blockieren.
		if mode == "stromLesen" {
			_, _ = io.WriteString(w, "{")
			w.(http.Flusher).Flush()
		}
		if mode == "stromKanal" {
			_, _ = io.WriteString(w, strings.Repeat("x", frame.MaxETLChunkRaw))
			w.(http.Flusher).Flush()
		}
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
	want := map[string]string{"strom": "fertig", "stromPlan": "fertig", "stromWiderruf": "abgebrochen", "stromWall": "abgebrochen", "stromLesen": "abgebrochen", "stromKanal": "abgebrochen", "stromUmlenkung": "vertrag"}[mode]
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
		if !l1JSONEqual(obj["stream"], encode(laufkern.StreamReport{Status: "fertig", Bytes: int64(len(stromDaten("fertig"))), Zeilen: 1})) {
			t.Error("Stromzähler")
		}
	}
}

func TestStromAdapter(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	for _, mode := range []string{"strom", "stromPlan", "strom401", "strom403", "strom409", "strom429", "stromWiderruf", "stromWall", "stromLesen", "stromKanal", "stromUmlenkung", "stromOhne", "stromPaket", "strom6", "stromTool"} {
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
			case "stromWall", "stromLesen":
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
			if mode == "strom" || mode == "stromPlan" || mode == "stromWiderruf" {
				grund := "fertig"
				if mode == "stromWiderruf" {
					grund = "widerruf"
				}
				raw, _ := os.ReadFile(dir + "/stdin.antwort")
				want := frame.ETLChunk{Type: "etl_chunk", ID: 1, DataB64: base64.StdEncoding.EncodeToString([]byte(stromDaten(grund)))}
				if !l1JSONEqual(raw, encode(want)) {
					t.Error("falsche Nutzdaten")
				}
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
	if err := a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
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
			class := "invalid"
			if code != 400 {
				class = "contract"
			}
			_, _ = fmt.Fprintf(w, `{"error":{"class":%q,"message":"Fehler"}}`, class)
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

func TestStromOpener(t *testing.T) {
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Privat", "RUN_SECRET")
		w.Header().Set("Location", "/jnpt_synthetic")
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(429)
	})
	if err := a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	o := streamOpener{a, "RUN_SECRET"}
	res, err := o.Open(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.Request != nil || res.TLS != nil || len(res.Header) != 2 || res.Header.Get("Retry-After") != "3" || res.Header.Get("Content-Type") != "application/json" {
		t.Fatal("HTTP-Metadaten an Laufkern")
	}
	for _, mode := range []string{"alt", "windows", "widerruf", "leer", "geraet", "transport", "umleitung"} {
		t.Run(mode, func(t *testing.T) {
			b := l1API(t, func(w http.ResponseWriter, r *http.Request) {
				if mode == "umleitung" && r.URL.Path == "/api/device/v1/etl/stream" {
					http.Redirect(w, r, "/RUN_SECRET", http.StatusTemporaryRedirect)
					return
				}
				t.Error("unerlaubter HTTP-Aufruf")
			})
			b.contract = 7
			op := streamOpener{b, "RUN_SECRET"}
			want := ErrProtocol
			switch mode {
			case "alt":
				b.contract = 6
			case "windows":
				b.contract = 5
			case "widerruf":
				b.revoked.Store(true)
			case "leer":
				op.token = ""
			case "geraet":
				b.token = ""
			case "transport":
				op.token = "RUN_SECRET\n"
			case "umleitung":
				want = etl.ErrRedirect
			}
			if res, err := op.Open(t.Context(), nil); res != nil || err != want {
				t.Error("Antwort oder fremder Fehlertext")
			}
		})
	}
}

func TestStromBerichtNurSandboxV7(t *testing.T) {
	a := l1API(t, func(http.ResponseWriter, *http.Request) { t.Error("unerlaubter Bericht") })
	for _, version := range []int{5, 6, 7} {
		a.contract = version
		r := Result{JobID: probeID, Stream: &laufkern.StreamReport{Status: "fertig"}}
		if version == 7 {
			r.MountedSecretNames = &[]string{}
		}
		if a.Report(t.Context(), r) != ErrProtocol {
			t.Fatal(version)
		}
	}
}

func TestStromGolden(t *testing.T) {
	golden, err := os.ReadFile("../../contract/golden-v7/desktop_result_v7.json")
	if err != nil {
		t.Fatal(err)
	}
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/api/device/v1/runs/result" || r.Header.Get("X-Jnpt-Desktop-Contract") != "7" || !l1JSONEqual(b, golden) {
			t.Error("Ergebnis weicht vom Golden ab")
		}
		w.WriteHeader(204)
	})
	if err = a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	var result Result
	if strict(golden, &result) != nil || result.Stream == nil || a.Report(t.Context(), result) != nil {
		t.Fatal("Ergebnis v7")
	}
}

func TestStromStartMitAltemCache(t *testing.T) {
	for _, version := range []string{"6", "7"} {
		t.Run(version, func(t *testing.T) {
			signed, c := l1Sign(t, golden6(t), "aaaaaaaaaaaaaaaa")
			state, err := OpenState(t.TempDir(), testCipher{})
			if err != nil {
				t.Fatal(err)
			}
			if err = state.Save("manifest", Bundle{Manifest: ManifestState{Envelope: signed}, Config: Config{Contract: 6}, Environments: map[string]Environment{}}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var headers []string
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
				header := r.Header.Get("X-Jnpt-Desktop-Contract")
				switch r.URL.Path {
				case "/api/device/v1/heartbeat":
					headers = append(headers, header)
					if header != version {
						w.WriteHeader(400)
						_, _ = io.WriteString(w, `{"error":{"class":"contract","message":"alt"}}`)
						return
					}
					_, _ = io.WriteString(w, `{"cancel":[],"manifest_seq_current":42}`)
				case "/api/device/v1/config":
					want := []string{"7"}
					if version == "6" {
						want = append(want, "6")
					}
					if header != version || !slices.Equal(headers, want) {
						t.Error("Config vor Aushandlung", headers)
					}
					cancel()
				default:
					t.Error("unerwartete Route")
				}
			})
			if err = a.Server("rootless"); err != nil {
				t.Fatal(err)
			}
			d, _ := fakeExecutor()
			e := Engine{State: state, Container: d, API: a, Credential: c}
			if err = e.Run(ctx); err != context.Canceled {
				t.Fatal(err)
			}
		})
	}
}
