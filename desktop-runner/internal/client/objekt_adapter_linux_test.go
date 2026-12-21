package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

func leseURL(u string) string {
	return fmt.Sprintf(`{"transfer_id":"00112233445566778899aabbccddeeff","laenge":5,"methode":"GET","url":%q,"kopf":{"If-Match":"\"5d41402abc4b2a76b9719d911017c592\"","Range":"bytes=0-4"},"gueltig_bis":%q}`, u, time.Now().UTC().Add(time.Minute).Format(time.RFC3339))
}

func ohneSignatur(t *testing.T, b []byte) {
	t.Helper()
	for _, s := range []string{"x-amz-", "geheim", "run_secret", "jnpt_synthetic", "5d41402abc4b2a76b9719d911017c592"} {
		if bytes.Contains(bytes.ToLower(b), []byte(s)) {
			t.Error("Geheimnis im Lauf")
		}
	}
}

func TestObjektProduktiv(t *testing.T) {
	for mode, status := range map[string]string{"objekt": "abgebrochen", "objektOhne": "abgewiesen"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", mode)
			r := sandboxProbe(t, ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}, dir, mode, probeDigest, []byte("pass"))
			b, _ := os.ReadFile(dir + "/stdin")
			ohneSignatur(t, b)
			ohneSignatur(t, encode(r))
			ohneSignatur(t, []byte(r.Log))
			if r.End != "ok" || !bytes.Contains(b, []byte(`"status":"`+status+`"`)) {
				t.Error(r.End, r.Detail, status)
			}
		})
	}
}

func TestObjektVollePipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	var reports atomic.Int32
	a := objektKern(t, func(w http.ResponseWriter, r *http.Request) {
		var e objektErgebnis
		if r.URL.Path != "/api/device/v1/objekt-url/ergebnis" || json.NewDecoder(r.Body).Decode(&e) != nil || e.Status != "abgebrochen" || e.Bytes != 0 || e.SHA256 != "" {
			t.Error("falscher Abschluss")
		}
		reports.Add(1)
		w.WriteHeader(204)
	})
	s := sandboxSession{ctx: ctx, writer: w, dienst: &objektDienst{api: a, token: "RUN_SECRET"}, ergebnis: objektErgebnis{ID: "00112233445566778899aabbccddeeff", Status: "abgebrochen"}}
	start := time.Now()
	err = s.ObjektAntwort(frame.ObjektChunk{Type: "objekt_chunk", ID: 1, DataB64: strings.Repeat("a", 320<<10)})
	s.abschluss()
	if err == nil || time.Since(start) > time.Second || reports.Load() != 1 {
		t.Error("Schreibfrist oder Abbruchmeldung")
	}
}

func TestObjektStdio(t *testing.T) {
	for _, mode := range []string{"ok", "beide", "close", "teil", "ende", "entzug", "still", "langsam", "kopf", "timeout", "fehler", "meldung", "gross", "kopfFremd", "widerruf", "412", "kurz", "kurzFest", "lang", "kleiner"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var urls, gets, reports atomic.Int32
			reported := make(chan objektErgebnis, 2)
			stopped := make(chan struct{}, 1)
			a := objektKern(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/device/v1/objekt-url":
					urls.Add(1)
					if mode == "widerruf" {
						w.WriteHeader(401)
						io.WriteString(w, `{"error":{"class":"revoked","message":"fest"}}`)
						return
					}
					s := leseURL(signiert)
					if mode == "kopfFremd" {
						s = strings.Replace(s, `"Range"`, `"Authorization":"x","Range"`, 1)
					}
					io.WriteString(w, s)
				case "/api/device/v1/objekt-url/ergebnis":
					reports.Add(1)
					var e objektErgebnis
					if json.NewDecoder(r.Body).Decode(&e) != nil {
						t.Error("Meldung")
					}
					reported <- e
					if mode == "meldung" {
						select {
						case <-r.Context().Done():
						case <-time.After(3 * time.Second):
							t.Error("Meldung hängt")
						}
						return
					}
					w.WriteHeader(409)
				default:
					t.Error("Route")
				}
			})
			f := testBucket(t, func(w http.ResponseWriter, r *http.Request) {
				gets.Add(1)
				if r.Header.Get("Range") != "bytes=0-4" || r.Header.Get("Accept-Encoding") != "identity" || r.Header.Get("If-Match") != `"5d41402abc4b2a76b9719d911017c592"` || len(r.Header.Values("If-Match")) != 1 {
					t.Error("Bereich")
				}
				for k := range r.Header {
					if strings.HasPrefix(k, "X-Jnpt-") || k == "Authorization" || k == "Cookie" {
						t.Error("Gerätekopf")
					}
				}
				h := r.Header.Clone()
				h.Del("If-Match")
				ohneSignatur(t, encode(h))
				switch mode {
				case "412":
					w.WriteHeader(412)
					return
				case "kleiner":
					w.Header().Set("Content-Range", "bytes 0-3/4")
					w.WriteHeader(206)
					io.WriteString(w, "hell")
					return
				case "timeout":
					w.WriteHeader(400)
					io.WriteString(w, "<Error><Code>RequestTimeout</Code></Error>")
					return
				case "fehler":
					panic(http.ErrAbortHandler)
				case "gross":
					w.Header().Set("Content-Range", "bytes 0-1073741823/1073741825")
					w.WriteHeader(206)
					return
				}
				if mode == "kurzFest" {
					w.Header().Set("Content-Length", "5")
				}
				if mode != "kopf" {
					w.Header().Set("Content-Range", "bytes 0-4/5")
					w.WriteHeader(206)
					w.(http.Flusher).Flush()
				}
				switch mode {
				case "kurz", "kurzFest":
					io.WriteString(w, "hell")
				case "lang":
					io.WriteString(w, "hello!")
				case "close", "ende", "entzug", "still", "langsam", "kopf":
					select {
					case <-r.Context().Done():
						stopped <- struct{}{}
					case <-time.After(3 * time.Second):
						t.Error("Verbindung offen")
					}
				default:
					io.WriteString(w, "hello")
				}
			})
			tools := &sandboxTools{declared: []string{"etl_objekt_url"}, token: "RUN_SECRET"}
			if mode == "beide" {
				tools.declared = append(tools.declared, "etl_stream")
			}
			tools.objekt = &objektDienst{api: a, token: tools.token, bucket: f, cancel: cancel, idle: 2 * time.Second}
			if mode == "still" || mode == "langsam" {
				tools.objekt.idle = 100 * time.Millisecond
			}
			stdout, jobOut, _ := os.Pipe()
			jobIn, stdin, _ := os.Pipe()
			for _, p := range []*os.File{stdout, stdin, jobIn, jobOut} {
				defer p.Close()
				p.SetDeadline(time.Now().Add(5 * time.Second))
			}
			done := make(chan laufkern.Ergebnis, 1)
			go func() { done <- stdioRun(ctx, stdout, stdin, frame.Job{}, laufkern.Spec{}, tools) }()
			send := func(v any) {
				t.Helper()
				if err := frame.Write(jobOut, v); err != nil {
					t.Fatal(err)
				}
			}
			read := func() string {
				t.Helper()
				b, err := frame.Read(jobIn, frame.MaxJobFrame)
				if err != nil {
					t.Fatal(err)
				}
				ohneSignatur(t, b)
				return string(b)
			}
			send(frame.Hello{Type: "hello", Profile: "jnpt", Seccomp: 2})
			read()
			send(leseAuftrag)
			next := frame.ObjektNext{Type: "objekt_next", ID: 1}
			closeFrame := frame.ObjektClose{Type: "objekt_close", ID: 1}
			want := "abgebrochen"
			hash := ""
			var n int64
			if mode == "kopf" {
				for gets.Load() == 0 && ctx.Err() == nil {
					time.Sleep(time.Millisecond)
				}
				send(closeFrame)
			}
			switch mode {
			case "timeout", "fehler", "kopf", "gross", "412", "kleiner":
			case "kopfFremd":
				want = "vertrag"
			case "widerruf":
				want = "abgewiesen"
			default:
				if !strings.Contains(read(), `"laenge":5`) {
					t.Fatal("Länge")
				}
				switch mode {
				case "lang":
					send(next)
				case "kurz", "kurzFest":
					send(next)
					if !strings.Contains(read(), "aGVsbA==") {
						t.Fatal("Teilstück")
					}
					n = 4
					want = "vertrag"
					send(next)
				case "ende":
				case "entzug":
					cancel()
				case "close":
					send(next)
					send(closeFrame)
				case "teil":
					send(frame.ObjektClose{Type: "objekt_close", ID: 2})
					send(next)
					if !strings.Contains(read(), "aGVsbG8=") {
						t.Fatal("fremder Close")
					}
					n = 5
					send(closeFrame)
				case "langsam":
					time.Sleep(200 * time.Millisecond)
					send(next)
				case "still":
					send(next)
				default:
					send(leseAuftrag)
					if !strings.Contains(read(), "abgewiesen") {
						t.Fatal("zweite Übertragung")
					}
					send(next)
					if !strings.Contains(read(), "aGVsbG8=") {
						t.Fatal("Stück")
					}
					send(next)
					want = "ok"
					n = 5
					hash = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
				}
			}
			if mode != "ende" && mode != "entzug" && mode != "widerruf" {
				var end frame.ObjektEnd
				if json.Unmarshal([]byte(read()), &end) != nil || end.Status != want || end.Bytes != n || end.SHA256 != hash {
					t.Fatal("Ende", end)
				}
				send(closeFrame)
			}
			if mode == "ok" {
				send(leseAuftrag)
				if !strings.Contains(read(), `"status":"vertrag"`) {
					t.Fatal("transfer_id erneut verwendet")
				}
			}
			if mode != "entzug" && mode != "widerruf" {
				send(frame.Exited{Type: "exited"})
			}
			var result laufkern.Ergebnis
			select {
			case result = <-done:
			case <-time.After(1800 * time.Millisecond):
				t.Fatal("Lauf hängt")
			}
			ohneSignatur(t, encode(result))
			if mode == "widerruf" {
				if !a.revoked.Load() || !tools.objekt.widerrufen || gets.Load() != 0 || reports.Load() != 0 {
					t.Error("Widerruf")
				}
				return
			}
			if mode != "entzug" && result.End != "ok" {
				t.Error(result.End, result.Detail)
			}
			auftraege := int32(1)
			if mode == "ok" {
				auftraege++
			}
			if urls.Load() != auftraege || reports.Load() != 1 || gets.Load() != 1 && mode != "kopfFremd" || mode == "kopfFremd" && gets.Load() != 0 {
				t.Fatal(urls.Load(), reports.Load(), gets.Load())
			}
			if e := <-reported; e != (objektErgebnis{"00112233445566778899aabbccddeeff", want, n, hash}) {
				t.Error(e)
			}
			switch mode {
			case "close", "ende", "entzug", "still", "langsam", "kopf":
				select {
				case <-stopped:
				case <-time.After(time.Second):
					t.Error("Bucket offen")
				}
			}
		})
	}
}
