package etl

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

type openFunc func(context.Context, []byte) (*http.Response, error)

func (f openFunc) Open(ctx context.Context, b []byte) (*http.Response, error) { return f(ctx, b) }

type output struct{ bytes.Buffer }

func (*output) SetWriteDeadline(time.Time) error { return nil }

func session(t *testing.T, f openFunc) (*Session, *output) {
	t.Helper()
	w := new(output)
	s := New(f, w, true, []string{"etl_stream"})
	t.Cleanup(s.Shutdown)
	return s, w
}
func response(r io.ReadCloser) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/x-ndjson"}}, Body: r}
}

const open = `{"type":"etl_open","id":1,"integration":"i","query_id":"q"}`
const next = `{"type":"etl_next","id":1}`

func send(t *testing.T, s *Session, typ, p string) {
	t.Helper()
	if err := s.ETL(t.Context(), typ, []byte(p)); err != nil {
		t.Fatal(err)
	}
}
func complete(t *testing.T, s *Session) {
	t.Helper()
	select {
	case err := <-s.Done():
		if err != nil {
			t.Fatal(err)
		}
		s.Completed()
	case <-time.After(3 * time.Second):
		t.Fatal("Schreibabschluss fehlt")
	}
}
func TestOpenerFehlerBleibtPrivat(t *testing.T) {
	const secret = "TOKENCANARY"
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	s, w := session(t, func(_ context.Context, b []byte) (*http.Response, error) {
		if string(b) != `{"integration":"i","query_id":"q"}` {
			t.Errorf("Anfrage %s", b)
		}
		return nil, errors.New(secret)
	})
	send(t, s, "etl_open", open)
	send(t, s, "etl_next", next)
	complete(t, s)
	rep, err := json.Marshal(s.Report(true))
	if err != nil || strings.Contains(logs.String()+w.String()+string(rep), secret) {
		t.Fatal("undichter Fehlerpfad", err)
	}
	if string(rep) != `{"status":"abgebrochen","bytes":0,"zeilen":0}` {
		t.Fatal(string(rep))
	}
	checkEnd(t, w, 1, "abgebrochen")
}
func checkEnd(t *testing.T, w *output, id int64, status string) {
	t.Helper()
	b, err := frame.Read(w, frame.MaxETLChunkFrame)
	var e frame.ETLEnd
	if err != nil || json.Unmarshal(b, &e) != nil || e != (frame.ETLEnd{Type: "etl_end", ID: id, Status: status}) || w.Len() != 0 {
		t.Fatalf("Ende %s (%v), erwartet %d %s", b, err, id, status)
	}
}

func TestAchtAbweisungen(t *testing.T) {
	s, w := session(t, func(context.Context, []byte) (*http.Response, error) {
		t.Error("unerlaubte Anfrage")
		return nil, io.EOF
	})
	send(t, s, "etl_open", open)
	for id := int64(2); id <= 10; id++ {
		send(t, s, "etl_open", strings.Replace(open, `"id":1`, fmt.Sprintf(`"id":%d`, id), 1))
		send(t, s, "etl_next", fmt.Sprintf(`{"type":"etl_next","id":%d}`, id))
		want := "abgewiesen"
		if id == 10 {
			want = "vertrag"
		}
		checkEnd(t, w, id, want)
	}
	if len(s.refused) != 8 {
		t.Fatal(len(s.refused))
	}
}

func TestPullEinStueck(t *testing.T) {
	const size = 256 << 10
	r := strings.NewReader(strings.Repeat("x", 3*size))
	calls := 0
	s, w := session(t, func(context.Context, []byte) (*http.Response, error) {
		calls++
		return response(io.NopCloser(r)), nil
	})
	send(t, s, "etl_open", open)
	if calls != 0 || w.Len() != 0 {
		t.Fatal("Anfrage ohne Pull")
	}
	for i := 1; i <= 2; i++ {
		send(t, s, "etl_next", next)
		complete(t, s)
		b, err := frame.Read(w, frame.MaxETLChunkFrame)
		var c frame.ETLChunk
		if err != nil || json.Unmarshal(b, &c) != nil || c.Type != "etl_chunk" || c.ID != 1 || w.Len() != 0 || calls != 1 || r.Len() != (3-i)*size || s.Report(false).Bytes != int64(i*size) {
			t.Fatalf("Pull %d, Rest %d, Fehler %v", i, r.Len(), err)
		}
	}
}

func TestPullGrenzen(t *testing.T) {
	const size = 256 << 10
	for _, tc := range []struct {
		name    string
		enabled bool
		tools   []string
		pulls   int
		opens   int
		status  string
	}{
		{"vor_Abholung", true, []string{"etl_stream"}, 2, 1, "vertrag"},
		{"ohne_Scope", true, []string{"anderes_werkzeug"}, 1, 0, "abgewiesen"},
		{"ohne_Vertrag", false, []string{"etl_stream"}, 1, 0, "vertrag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				body := strings.NewReader(strings.Repeat("x", 2*size))
				calls := 0
				opener := openFunc(func(context.Context, []byte) (*http.Response, error) {
					calls++
					return response(io.NopCloser(body)), nil
				})
				w := new(output)
				s := New(opener, w, tc.enabled, tc.tools)
				defer s.Shutdown()
				send(t, s, "etl_open", open)
				for range tc.pulls {
					send(t, s, "etl_next", next)
					// Schreiben lassen, aber weder Rahmen noch Abschluss abholen.
					synctest.Wait()
				}
				complete(t, s)
				synctest.Wait()

				wantBytes := tc.opens * size
				if got := 2*size - body.Len(); calls != tc.opens || got != wantBytes {
					t.Fatalf("Open %d, gelesen %d Byte, erwartet %d und %d", calls, got, tc.opens, wantBytes)
				}
				if tc.pulls == 2 {
					b, err := frame.Read(w, frame.MaxETLChunkFrame)
					var chunk frame.ETLChunk
					if err != nil || json.Unmarshal(b, &chunk) != nil || chunk.Type != "etl_chunk" || chunk.ID != 1 ||
						chunk.DataB64 != base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("x"), size)) {
						t.Fatal("erstes Stück fehlt oder ist verändert")
					}
				}
				checkEnd(t, w, 1, tc.status)
				want := laufkern.StreamReport{Status: tc.status, Bytes: int64(wantBytes)}
				if got := s.Report(true); got == nil || *got != want {
					t.Fatalf("Bericht %+v, erwartet %+v", got, want)
				}
			})
		})
	}
}

type channel struct {
	frames chan frame.Input
	lost   chan struct{}
}

func (c channel) Frames() <-chan frame.Input { return c.frames }
func (c channel) Lost() <-chan struct{}      { return c.lost }
func (channel) Write(frame.ToolResult) error { return io.ErrClosedPipe }

type partial struct {
	ctx          context.Context
	lost, closed chan struct{}
	started      bool
}

func (p *partial) Read(b []byte) (int, error) {
	if !p.started {
		p.started = true
		return copy(b, "halbes Stück"), nil
	}
	close(p.lost)
	<-p.ctx.Done()
	return 0, p.ctx.Err()
}
func (p *partial) Close() error { close(p.closed); return nil }

func TestKanalverlustMittenImStueck(t *testing.T) {
	c := channel{make(chan frame.Input, 2), make(chan struct{})}
	c.frames <- frame.Input{Payload: []byte(open)}
	c.frames <- frame.Input{Payload: []byte(next)}
	closed := make(chan struct{})
	s, w := session(t, func(ctx context.Context, _ []byte) (*http.Response, error) {
		return response(&partial{ctx: ctx, lost: c.lost, closed: closed}), nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	res := laufkern.Run(ctx, c, laufkern.Spec{}, nil, s)
	s.Shutdown()
	complete(t, s)
	select {
	case <-closed:
	default:
		t.Fatal("Körper offen")
	}
	if res.End != "limit" || res.Detail != "sandbox_lost" || w.Len() != 0 || *s.Report(false) != (laufkern.StreamReport{Status: "abgebrochen"}) {
		t.Fatalf("%+v %+v", res, s.Report(false))
	}
}

func FuzzCheckOpen(f *testing.F) {
	for _, p := range []string{open, "", open + strings.Repeat(" ", 65536), strings.Replace(open, "}", `,"params":[]}`, 1), strings.Replace(open, `"q"`, `""`, 1)} {
		f.Add([]byte(p))
	}
	f.Fuzz(func(t *testing.T, p []byte) {
		s := New(nil, nil, true, []string{"etl_stream"})
		status, wire, b := s.checkOpen(p)
		var o frame.ETLOpen
		valid := len(p) <= 65536 && json.Unmarshal(p, &o) == nil && len(o.Integration) > 0 && len(o.Integration) <= 256 && len(o.QueryID) > 0 && len(o.QueryID) <= 256
		var params map[string]json.RawMessage
		valid = valid && (len(o.Params) == 0 || json.Unmarshal(o.Params, &params) == nil)
		if !valid {
			if status == "" || wire == "" || b != nil {
				t.Fatal("ungültige Anfrage zugelassen")
			}
			return
		}
		var fields map[string]json.RawMessage
		if status != "" || wire != "" || json.Unmarshal(b, &fields) != nil || fields["integration"] == nil || fields["query_id"] == nil {
			t.Fatal("gültige Anfrage abgewiesen")
		}
		for k := range fields {
			if k != "integration" && k != "query_id" && k != "params" {
				t.Fatal(k)
			}
		}
	})
}

func ndjsonRows(n int, grund string) []byte {
	var b bytes.Buffer
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, `{"t":"row","d":{"nr":%d,"name":"zeile %d"}}`+"\n", i, i)
	}
	if grund != "" {
		fmt.Fprintf(&b, `{"t":"end","grund":%q,"zeilen":%d,"bytes":%d}`+"\n", grund, n, b.Len())
	}
	return b.Bytes()
}

// Der Endsatz des Gateways entscheidet, nicht das Ende der Daten (Tabelle).
func TestETLEndLineClassification(t *testing.T) {
	forged := []byte(`{"t":"row","d":{"t":"end","grund":"fertig"}}` + "\n")
	rows := ndjsonRows(3, "")
	tests := []struct {
		name   string
		body   []byte
		status string
		zeilen int64
	}{
		{"fertig", ndjsonRows(3, "fertig"), laufkern.StreamFertig, 3},
		{"deckel", ndjsonRows(3, "deckel"), laufkern.StreamGrenze, 3},
		{"wandzeit", ndjsonRows(3, "wandzeit"), laufkern.StreamGrenze, 3},
		{"widerruf", ndjsonRows(3, "widerruf"), laufkern.StreamAbgebrochen, 3},
		{"laufende", ndjsonRows(3, "laufende"), laufkern.StreamAbgebrochen, 3},
		{"freigabe", ndjsonRows(3, "freigabe"), laufkern.StreamAbgebrochen, 3},
		{"integration", ndjsonRows(3, "integration"), laufkern.StreamAbgebrochen, 3},
		{"shutdown", ndjsonRows(3, "shutdown"), laufkern.StreamAbgebrochen, 3},
		{"fehler", ndjsonRows(3, "fehler"), laufkern.StreamAbgebrochen, 3},
		{"unbekannter Grund", ndjsonRows(3, "gut"), laufkern.StreamAbgebrochen, 3},
		{"ohne Endsatz", rows, laufkern.StreamAbgebrochen, 3},
		{"leerer Strom ohne Endsatz", nil, laufkern.StreamAbgebrochen, 0},
		{"leerer Strom mit Endsatz", ndjsonRows(0, "fertig"), laufkern.StreamFertig, 0},
		{"Endsatz nicht letzte Zeile", append(ndjsonRows(3, "fertig"), rows...), laufkern.StreamAbgebrochen, 7},
		{"Endsatz, danach eine angefangene Zeile", append(ndjsonRows(3, "fertig"), []byte(`{"t":"row"`)...), laufkern.StreamAbgebrochen, 4},
		{"Endsatz ohne Zeilenumbruch", bytes.TrimSuffix(ndjsonRows(3, "fertig"), []byte("\n")), laufkern.StreamAbgebrochen, 3},
		{"gefälschter Endsatz in einer Zeile", append(append([]byte{}, rows...), forged...), laufkern.StreamAbgebrochen, 4},
		{"Endsatz mit falschem Typ", append(append([]byte{}, rows...), []byte(`{"t":"endx","grund":"fertig"}`+"\n")...), laufkern.StreamAbgebrochen, 4},
		{"Endsatz ohne Grund", append(append([]byte{}, rows...), []byte(`{"t":"end"}`+"\n")...), laufkern.StreamAbgebrochen, 4},
		{"Endsatz mit Zahl als Grund", append(append([]byte{}, rows...), []byte(`{"t":"end","grund":1}`+"\n")...), laufkern.StreamAbgebrochen, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, w := session(t, func(context.Context, []byte) (*http.Response, error) {
				return response(io.NopCloser(bytes.NewReader(tt.body))), nil
			})
			send(t, s, "etl_open", open)
			send(t, s, "etl_next", next)
			complete(t, s)
			if len(tt.body) > 0 {
				b, err := frame.Read(w, frame.MaxETLChunkFrame)
				var chunk frame.ETLChunk
				if err != nil || json.Unmarshal(b, &chunk) != nil || chunk.DataB64 != base64.StdEncoding.EncodeToString(tt.body) {
					t.Fatal("Strom verändert")
				}
				send(t, s, "etl_next", next)
				complete(t, s)
			}
			checkEnd(t, w, 1, "eof")
			want := laufkern.StreamReport{Status: tt.status, Bytes: int64(len(tt.body)), Zeilen: tt.zeilen}
			if got := s.Report(true); *got != want {
				t.Fatalf("Strom %+v, erwartet %+v", got, want)
			}
		})
	}
}
