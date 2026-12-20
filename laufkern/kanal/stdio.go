// Package kanal verbindet den Laufkern mit einem gerahmten Ein- und Ausgabestrom.
package kanal

import (
	"context"
	"io"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

type Stdio struct {
	frames chan frame.Input
	w      io.Writer
}

// New startet einen Leser je Lauf. Der Besitzer beendet nach Run den Kontext
// und schließt die Streams, um auch blockierendes Read/Write freizugeben.
func New(ctx context.Context, r io.Reader, w io.Writer) *Stdio {
	k := &Stdio{frames: make(chan frame.Input), w: w}
	go func() {
		defer close(k.frames)
		for {
			p, err := frame.Read(r, frame.MaxFromSandbox)
			select {
			case k.frames <- frame.Input{Payload: p, Err: err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return k
}

func (k *Stdio) Frames() <-chan frame.Input { return k.frames }

// Lesefehler kommen geordnet über Frames, es gibt keine zweite Verbindung.
func (k *Stdio) Lost() <-chan struct{}          { return nil }
func (k *Stdio) Write(v frame.ToolResult) error { return frame.Write(k.w, v) }
