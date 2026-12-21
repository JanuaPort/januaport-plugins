// Package laufkern führt die gemeinsame Schleife nach der Jobübergabe aus.
package laufkern

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/runlog"
)

type Kanal interface {
	Frames() <-chan frame.Input
	Lost() <-chan struct{}
	Write(frame.ToolResult) error
}

type Werkzeuge interface {
	Call(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error)
}

// Erweiterung verarbeitet ausschließlich geprüfte ETL-Rahmen. Die Rohgröße
// einschließlich Leerraum ist für die strengere etl_open-Grenze relevant.
type Erweiterung interface {
	ETL(ctx context.Context, typ string, payload []byte) error
	Done() <-chan error
	Completed()
}

type Spec struct {
	Wall                   <-chan time.Time
	Tools                  []string
	OutputBytes, ToolCalls int
}

// ErrorType und ErrorAt sind untrusted und vor der Anzeige zu filtern.
type Ergebnis struct {
	End, Detail             string
	Output                  []byte
	ToolCalls               int
	Log, ErrorType, ErrorAt string
}

type runner struct {
	Kanal
	Spec
	tools    Werkzeuge
	erw      Erweiterung
	result   Ergebnis
	log      runlog.Buffer
	pending  *frame.Input
	transfer uebertragung
}

// Run misst Grenzen selbst. Der Aufrufer verwaltet Timer und Kanal.
func Run(ctx context.Context, kanal Kanal, spec Spec, werkzeuge Werkzeuge, erw Erweiterung) Ergebnis {
	r := runner{Kanal: kanal, Spec: spec, tools: werkzeuge, erw: erw}
	defer r.transfer.schliessen()
	var done <-chan error
	if erw != nil {
		done = erw.Done()
	}
	for {
		var f frame.Input
		if r.pending != nil {
			f = *r.pending
			r.pending = nil
		} else {
			select {
			case f = <-kanal.Frames():
			case err := <-done:
				erw.Completed()
				if err != nil {
					return r.end("limit", "sandbox_lost")
				}
				continue
			case <-spec.Wall:
				return r.end("timeout", "")
			case <-kanal.Lost():
				return r.end("limit", "sandbox_lost")
			case <-ctx.Done():
				return r.end("internal", "")
			}
		}
		if end, detail := r.handle(ctx, f); end != "" {
			return r.end(end, detail)
		}
	}
}

func (r *runner) end(end, detail string) Ergebnis {
	r.result.End, r.result.Detail = end, detail
	r.result.Log = r.log.String()
	if end != "ok" {
		r.result.Output = nil
	}
	return r.result
}

func readError(f frame.Input) (string, string) {
	if errors.Is(f.Err, frame.ErrTooLarge) || errors.Is(f.Err, frame.ErrEmpty) {
		return "limit", "frame"
	}
	return "limit", "sandbox_lost"
}

func (r *runner) handle(ctx context.Context, f frame.Input) (string, string) {
	if f.Err != nil || f.Payload == nil {
		return readError(f)
	}
	msg, err := frame.Decode(f.Payload)
	if err != nil {
		return "limit", "frame"
	}
	switch m := msg.(type) {
	case *frame.Log:
		r.log.Collect(m.Data)
	case *frame.Output:
		if len(m.Data) > r.OutputBytes-len(r.result.Output) {
			return "limit", "output"
		}
		r.result.Output = append(r.result.Output, m.Data...)
	case *frame.ToolCall:
		if r.result.ToolCalls >= r.ToolCalls {
			return "limit", "tool_calls"
		}
		r.result.ToolCalls++
		return r.toolCall(ctx, m)
	case *frame.ETLOpen:
		return r.etl(ctx, m.Type, f.Payload)
	case *frame.ETLNext:
		return r.etl(ctx, m.Type, f.Payload)
	case *frame.ObjektOpen, *frame.ObjektNext, *frame.ObjektClose:
		return r.objekt(ctx, m)
	case *frame.Exited:
		switch {
		case m.Signal == 9:
			return "limit", "memory"
		case m.Signal == 0 && m.Code == 0:
			return "ok", ""
		case m.ErrorType != "":
			r.result.ErrorType, r.result.ErrorAt = m.ErrorType, m.ErrorAt
			return "error", "exception"
		}
		return "error", "exit"
	default:
		return "limit", "frame"
	}
	return "", ""
}

func (r *runner) etl(ctx context.Context, typ string, p []byte) (string, string) {
	if r.erw == nil {
		return "limit", "frame"
	}
	if r.erw.ETL(ctx, typ, p) != nil {
		return "limit", "sandbox_lost"
	}
	return "", ""
}

var toolRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,127}$`)

func ValidToolName(s string) bool {
	return strings.ReplaceAll(s, "-", "_") != "etl_objekt_url" && toolRe.MatchString(s) && !strings.HasPrefix(s, "script_") && !strings.HasPrefix(s, "admin_")
}

const ETLScope = "etl_stream"

// MaxToolResultBytes reserviert 4 KiB für den Umschlag.
const MaxToolResultBytes = frame.MaxJobFrame - 4<<10

func ToolResultFits(result json.RawMessage) bool { return len(result) <= MaxToolResultBytes }

func errorResult(text string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": text}}})
	return b
}

func (r *runner) toolCall(ctx context.Context, tc *frame.ToolCall) (string, string) {
	var result json.RawMessage
	switch {
	case tc.Name == ETLScope:
		result = errorResult("etl_stream ist ein Strom, kein Werkzeug.")
	case !ValidToolName(tc.Name) || !slices.Contains(r.Tools, tc.Name):
		result = errorResult("Werkzeug nicht im Manifest deklariert.")
	default:
		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan json.RawMessage, 1)
		go func() {
			b, err := r.tools.Call(callCtx, tc.Name, tc.Arguments)
			if err != nil {
				b = errorResult("Werkzeugaufruf gescheitert.")
			}
			done <- b
		}()
		// Auch während des Aufrufs EOF erkennen. Höchstens einen Folgerahmen
		// vorziehen, dann greift wieder der Rückstau des Kanals.
		frames := r.Frames()
	wait:
		for {
			select {
			case result = <-done:
				break wait
			case f := <-frames:
				if f.Err != nil || f.Payload == nil {
					return readError(f)
				}
				r.pending = &f
				frames = nil
			case <-r.Wall:
				return "timeout", ""
			case <-r.Lost():
				return "limit", "sandbox_lost"
			case <-ctx.Done():
				return "internal", ""
			}
		}
	}
	if !ToolResultFits(result) {
		result = errorResult("Werkzeugergebnis zu groß (Grenze 8 MiB).")
	}
	if err := r.Write(frame.ToolResult{Type: frame.TypeToolResult, ID: tc.ID, Result: result}); err != nil {
		return "limit", "sandbox_lost"
	}
	return "", ""
}
