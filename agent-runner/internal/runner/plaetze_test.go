package runner

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// JanuaPort/januaport#2370: Der Läufer meldet in `tools/list` als `plaetze`, wie viele
// Läufe sein Speicher trägt: (Limit der cgroup − 32 MiB) / 64 MiB, 1 bis 1000, ohne
// erkennbares Limit 15. Der Kern liest den Schlüssel wie beim Skript-Läufer.

const (
	testCgroupV2 = "/sys/fs/cgroup/memory.max"
	testCgroupV1 = "/sys/fs/cgroup/memory/memory.limit_in_bytes"
	mib          = 1 << 20
)

// runnerReport liefert `_meta["januaport.ai/runner"]` über den HTTP-Adapter.
func runnerReport(t *testing.T, h http.Handler) map[string]json.RawMessage {
	t.Helper()
	q := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`))
	q.Header.Set("Authorization", "Bearer test-runtime-key")
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Accept", "application/json, text/event-stream")
	q.Header.Set("MCP-Protocol-Version", "2026-07-28")
	q.Header.Set("Mcp-Method", "tools/list")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, q)
	var rpc struct {
		Result struct {
			Meta map[string]json.RawMessage `json:"_meta"`
		}
	}
	var report map[string]json.RawMessage
	if json.Unmarshal(w.Body.Bytes(), &rpc) != nil || json.Unmarshal(rpc.Result.Meta["januaport.ai/runner"], &report) != nil {
		t.Fatalf("tools/list: %d %s", w.Code, w.Body.String())
	}
	return report
}

func runnerWithFiles(t *testing.T, read func(string) ([]byte, error)) http.Handler {
	t.Helper()
	key := filepath.Join(t.TempDir(), "runtime-key")
	if e := os.WriteFile(key, []byte("test-runtime-key\n"), 0600); e != nil {
		t.Fatal(e)
	}
	r, e := New(Config{GatewayURL: "http://jnpt:8484", KeyFile: key, Log: io.Discard, ReadFile: read})
	if e != nil {
		t.Fatal(e)
	}
	return r.Handler()
}

// files spielt /sys: ein Eintrag ist der Inhalt, ein fehlender Pfad gibt es nicht.
func files(content map[string]string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		v, ok := content[path]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return []byte(v), nil
	}
}

func TestPlaetzeFromCgroupLimit(t *testing.T) {
	bytesOf := func(mibs int) string { return strconv.Itoa(mibs*mib) + "\n" }
	v2 := func(s string) map[string]string { return map[string]string{testCgroupV2: s} }
	v1 := func(s string) map[string]string { return map[string]string{testCgroupV1: s} }
	for _, tc := range []struct {
		name string
		read func(string) ([]byte, error)
		want string
	}{
		{"v2 1 GiB (Compose)", files(v2(bytesOf(1024))), "15"},
		{"v2 576 MiB", files(v2(bytesOf(576))), "8"},
		{"v2 320 MiB", files(v2(bytesOf(320))), "4"},
		{"v2 256 MiB", files(v2(bytesOf(256))), "3"},
		{"v2 genau zwei Plätze", files(v2(bytesOf(160))), "2"},
		{"v2 ein Byte unter zwei Plätzen", files(v2(strconv.Itoa(160*mib - 1))), "1"},
		{"v2 genau ein Platz", files(v2(bytesOf(96))), "1"},
		{"v2 unter einem Platz", files(v2(bytesOf(64))), "1"},
		{"v2 unter dem Grundbedarf", files(v2(bytesOf(16))), "1"},
		{"v2 null", files(v2("0\n")), "1"},
		{"v2 genau 1000", files(v2(bytesOf(32 + 64*1000))), "1000"},
		{"v2 über der Decke", files(v2(bytesOf(1 << 20))), "1000"},
		{"v2 ohne Limit", files(v2("max\n")), "15"},
		{"v2 ohne Limit geht vor v1", files(map[string]string{testCgroupV2: "max\n", testCgroupV1: bytesOf(256)}), "15"},
		{"v2 geht vor v1", files(map[string]string{testCgroupV2: bytesOf(576), testCgroupV1: bytesOf(256)}), "8"},
		{"v1 256 MiB", files(v1(bytesOf(256))), "3"},
		{"v1 ohne Limit", files(v1("9223372036854771712\n")), "15"},
		{"v2 nicht lesbar, v1 lesbar", func(path string) ([]byte, error) {
			if path == testCgroupV1 {
				return []byte(bytesOf(576)), nil
			}
			return nil, fs.ErrPermission
		}, "8"},
		{"nichts vorhanden", files(nil), "15"},
		{"nichts lesbar", func(string) ([]byte, error) { return nil, errors.New("kaputt") }, "15"},
		{"leer", files(v2("")), "15"},
		{"keine Zahl", files(v2("viel")), "15"},
		{"negativ", files(v2("-1")), "15"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := runnerReport(t, runnerWithFiles(t, tc.read))
			// Immer gemeldet, auch mit 1: Ein fehlender Schlüssel heißt für den Kern „alter Läufer“.
			if got := string(report["plaetze"]); got != tc.want {
				t.Fatalf("plaetze = %q, erwartet %s (%v)", got, tc.want, report)
			}
		})
	}
}

func TestPlaetzeReadOnceAtStart(t *testing.T) {
	reads := 0
	content := "1073741824\n"
	h := runnerWithFiles(t, func(string) ([]byte, error) { reads++; return []byte(content), nil })
	atStart := reads
	if atStart == 0 {
		t.Fatal("Limit nicht beim Start gelesen")
	}
	content = "268435456\n"
	for range 3 {
		if got := string(runnerReport(t, h)["plaetze"]); got != "15" {
			t.Fatalf("plaetze = %s", got)
		}
	}
	if reads != atStart {
		t.Fatalf("%d Lesezugriffe nach dem Start", reads-atStart)
	}
}
