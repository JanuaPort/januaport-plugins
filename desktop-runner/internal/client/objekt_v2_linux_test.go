package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

func TestObjektForm(t *testing.T) {
	cases := map[string]any{
		"negativ": int64(-1), "null": nil, "zuGross": frame.MaxObjektBytes + 1, "leerMitFeldern": 0, "falscheLaenge": 6,
	}
	check := func(name string, edit func(map[string]any)) {
		t.Run(name, func(t *testing.T) {
			var v map[string]any
			if err := json.Unmarshal([]byte(leseURL(signiert)), &v); err != nil {
				t.Fatal(err)
			}
			edit(v)
			a := objektKern(t, func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(v) })
			d := &objektDienst{api: a, token: "RUN_SECRET", bucket: func(string) *http.Client { t.Fatal("Speicher erreicht"); return nil }}
			s := sandboxSession{dienst: d}
			defer func() {
				if s.stop != nil {
					s.stop()
				}
			}()
			if _, _, status := s.Objekt(t.Context(), leseAuftrag); status != "vertrag" {
				t.Error(status)
			}
		})
	}
	for name, value := range cases {
		check(name, func(v map[string]any) { v["laenge"] = value })
	}
	check("obergrenze", func(v map[string]any) {
		v["laenge"] = frame.MaxObjektBytes + 1
		v["kopf"].(map[string]any)["Range"] = "bytes=0-5368709120"
	})
	for name, value := range map[string]any{"positiv": 1, "negativ": -1, "null": nil, "falscheID": 0} {
		check("kurz-"+name, func(v map[string]any) {
			id := v["transfer_id"]
			clear(v)
			v["transfer_id"] = id
			if name == "falscheID" {
				v["transfer_id"] = "ABCD"
			}
			v["laenge"] = value
		})
	}
	for _, k := range []string{"transfer_id", "laenge", "methode", "url", "kopf", "gueltig_bis"} {
		check("fehlt-"+k, func(v map[string]any) { delete(v, k) })
	}
	for _, k := range []string{"url", "methode", "kopf", "gueltig_bis", "extra"} {
		check("leer-"+k, func(v map[string]any) {
			id := v["transfer_id"]
			clear(v)
			v["transfer_id"] = id
			v["laenge"] = 0
			v[k] = ""
		})
	}
	for name, tag := range map[string]string{"schwach": `W/"etag"`, "offen": "*", "ohneQuotes": "etag", "liste": `"a","b"`, "steuer": "\"x\r\ny\"", "unicode": `"ä"`, "leer": ""} {
		check(name, func(v map[string]any) { v["kopf"].(map[string]any)["If-Match"] = tag })
	}
	for _, k := range []string{"Range", "If-Match"} {
		check("kopf-"+k, func(v map[string]any) { delete(v["kopf"].(map[string]any), k) })
	}
}

func TestObjektLeerSDK(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var posts, reports, dials atomic.Int32
	const hash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	a := objektKern(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/device/v1/objekt-url":
			posts.Add(1)
			io.WriteString(w, `{"transfer_id":"00112233445566778899aabbccddeeff","laenge":0}`)
		case "/api/device/v1/objekt-url/ergebnis":
			reports.Add(1)
			var e objektErgebnis
			if json.NewDecoder(r.Body).Decode(&e) != nil || e != (objektErgebnis{"00112233445566778899aabbccddeeff", "ok", 0, hash}) {
				t.Error("Leerbeleg")
			}
			w.WriteHeader(204)
		default:
			t.Error("Route")
		}
	})
	tools := &sandboxTools{declared: []string{"etl_objekt_url"}, objekt: &objektDienst{api: a, token: "RUN_SECRET", bucket: func(string) *http.Client { dials.Add(1); return bucketClient("gesperrt") }}}
	work := t.TempDir()
	// Nur den Wächterkanal auf stdin/stdout legen. Das SDK übernimmt Ziel,
	// Pull-Schleife, Länge, Hash und atomaren Austausch selbst.
	cmd := exec.CommandContext(ctx, "python3", "-I", "-B", "-c", `
import runpy,sys
sdk=runpy.run_path(sys.argv[1])
class Kanal:
    def sendall(self,b):
        sys.stdout.buffer.write(b)
        sys.stdout.buffer.flush()
    def recv(self,n):
        return sys.stdin.buffer.read(n)
sdk["_send"].__globals__.update(_chan=Kanal(),_WORK=sys.argv[2])
send=sdk["_send"]
send(dict(type="hello",instance="probe",isolation="standard",profile="jnpt",seccomp=2))
sdk["_recv"]()
sdk["_make_module"]("{}").objekt_lesen("lager","eingang/a.csv","leer.csv")
send(dict(type="exited",code=0,signal=0,error_type="",error_at=""))
`, "../../../script-runner/sandbox/bootstrap.py", work)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	res := stdioRun(ctx, out, in, frame.Job{}, laufkern.Spec{}, tools)
	in.Close()
	if err = cmd.Wait(); err != nil || res.End != "ok" {
		t.Fatalf("SDK %v, Lauf %s/%s", err, res.End, res.Detail)
	}
	if b, err := os.ReadFile(filepath.Join(work, "leer.csv")); err != nil || len(b) != 0 {
		t.Fatal("leere Datei fehlt", err)
	}
	if posts.Load() != 1 || reports.Load() != 1 || dials.Load() != 0 {
		t.Fatal(posts.Load(), reports.Load(), dials.Load())
	}
}
