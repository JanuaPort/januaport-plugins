package laufkern_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	lk "github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/kanal"
)

type call func(context.Context, string, json.RawMessage) (json.RawMessage, error)

func (f call) Call(ctx context.Context, n string, a json.RawMessage) (json.RawMessage, error) {
	return f(ctx, n, a)
}

func wire(t *testing.T, messages ...any) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	for _, m := range messages {
		if err := frame.Write(&b, m); err != nil {
			t.Fatal(err)
		}
	}
	return &b
}

var ok = frame.Exited{Type: "exited"}
var tool = frame.ToolCall{Type: "tool_call", Name: "lesen", ID: 7}

func run(t *testing.T, in io.Reader, tools lk.Werkzeuge, names ...string) (lk.Ergebnis, *bytes.Buffer) {
	t.Helper()
	out := new(bytes.Buffer)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	k := kanal.New(ctx, in, out)
	return lk.Run(ctx, k, lk.Spec{OutputBytes: 3, ToolCalls: 1, Tools: names}, tools, nil), out
}

func TestGrenzen(t *testing.T) {
	for _, c := range []struct {
		name, detail string
		in           *bytes.Buffer
	}{
		{"Ausgabe", "output", wire(t, frame.Output{Type: "output", Data: "abc"}, frame.Output{Type: "output", Data: "d"}, ok)},
		{"Aufrufe", "tool_calls", wire(t, tool, tool, ok)},
		{"SIGKILL", "memory", wire(t, frame.Exited{Type: "exited", Signal: 9})},
		{"EOF", "sandbox_lost", wire(t, frame.Log{Type: "log", Data: "x"})},
		{"Art", "frame", wire(t, map[string]string{"type": "fremd"}, ok)},
		{"Richtung", "frame", wire(t, frame.Job{Type: "job"}, ok)},
		{"ETLOpen", "frame", wire(t, frame.ETLOpen{Type: "etl_open"}, ok)},
		{"ETLNext", "frame", wire(t, frame.ETLNext{Type: "etl_next"}, ok)},
		{"Leer", "frame", bytes.NewBuffer(make([]byte, 4))},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, _ := run(t, c.in, nil)
			if r.End != "limit" || r.Detail != c.detail || len(r.Output) != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestPraefix(t *testing.T) {
	b := bytes.NewBuffer(binary.BigEndian.AppendUint32(nil, frame.MaxFromSandbox+1))
	b.WriteString("Körper")
	r, _ := run(t, b, nil)
	if r.End != "limit" || r.Detail != "frame" || b.String() != "Körper" {
		t.Fatal(r, b.Len())
	}
}

func TestSchreibverlust(t *testing.T) {
	rd, w := io.Pipe()
	_ = rd.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	k := kanal.New(ctx, wire(t, tool, ok), w)
	r := lk.Run(ctx, k, lk.Spec{ToolCalls: 1}, nil, nil)
	if r.Detail != "sandbox_lost" {
		t.Fatal(r)
	}
}

func TestDoppelterSchluessel(t *testing.T) {
	r, _ := run(t, wire(t, json.RawMessage(`{"type":"log","type":"exited","code":0}`)), nil)
	if r.Detail != "frame" {
		t.Fatal(r)
	}
}

func TestFremdfeld(t *testing.T) {
	for _, field := range []string{"job_id", "token", "run_token", "NAME", "extra"} {
		in := wire(t, map[string]any{"type": "tool_call", "name": "lesen", field: "lesen"}, ok)
		r, b := run(t, in, call(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{}`), nil
		}), "lesen")
		if r.Detail != "frame" || b.Len() != 0 {
			t.Fatal(field, r)
		}
	}
}

func TestWerkzeug(t *testing.T) {
	for _, name := range []string{"fehlt", "../x", "--privileged", "script_x", "admin_x", "etl_stream", "lesen"} {
		t.Run(name, func(t *testing.T) {
			tc := tool
			tc.Name = name
			called := false
			f := call(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
				called = true
				return json.RawMessage(`"` + strings.Repeat("x", 8<<20) + `"`), nil
			})
			r, b := run(t, wire(t, tc, ok), f, "lesen", "../x", "--privileged", "script_x", "admin_x", "etl_stream")
			body, err := frame.Read(b, 8<<20)
			var reply struct {
				ID     int64
				Result struct{ IsError bool }
			}
			if err != nil || json.Unmarshal(body, &reply) != nil || reply.ID != 7 || !reply.Result.IsError || called != (name == "lesen") || r.End != "ok" || r.ToolCalls != 1 {
				t.Fatal(err, r, called)
			}
		})
	}
}

func TestAbbruchImAufruf(t *testing.T) {
	for _, eof := range []bool{false, true} {
		rd, w := io.Pipe()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		wall := make(chan time.Time, 1)
		stopped := make(chan struct{})
		f := call(func(ctx context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
			if eof {
				_ = w.Close()
			} else {
				wall <- time.Now()
			}
			<-ctx.Done()
			close(stopped)
			return nil, ctx.Err()
		})
		k := kanal.New(ctx, rd, io.Discard)
		if err := frame.Write(w, tool); err != nil {
			t.Fatal(err)
		}
		r := lk.Run(ctx, k, lk.Spec{Wall: wall, Tools: []string{"lesen"}, ToolCalls: 1}, f, nil)
		cancel()
		_ = w.Close()
		if eof && r.Detail != "sandbox_lost" || !eof && r.End != "timeout" {
			t.Fatal(r)
		}
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Fatal("Aufruf läuft weiter")
		}
	}
}
