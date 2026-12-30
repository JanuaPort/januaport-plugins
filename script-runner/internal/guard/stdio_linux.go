package guard

import (
	"errors"
	"io"
	"os"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitref"
	"github.com/januaport/januaport-plugins/script-runner/internal/store"
)

type pipes struct {
	io.ReadCloser
	io.Writer
}

// runStdio kennt weder Wiederverbindung noch Mindestlebenszeit. stdout
// gehört bis zum Prozessende allein dem Rahmenschreiber.
func (r *runState) runStdio(cfg Config, hello frame.Hello, in, out *os.File) {
	r.conn = &pipes{in, out}
	r.aborted = true
	if r.send(hello) != nil {
		return
	}
	p, err := frame.Read(in, MaxJobFrame)
	if err != nil {
		return
	}
	v, err := frame.DecodeToGuard(p, store.MaxFiles)
	job, ok := v.(*frame.Job)
	if err != nil || !ok {
		return
	}
	r.aborted = false
	r.run(cfg, *job)
}

func writeStdioTree(dir string, job frame.Job) error {
	if !gitref.ValidPinPath(job.Entry) {
		return frame.ErrInvalid
	}
	return writeTree(dir, job.Files, store.MaxTreeBytes)
}

// Der Bootstrap kann beim Schreiben blockieren, wenn das Kind nicht liest.
// Deshalb liest der Wächter unabhängig weiter bis EOF. Die Warteschlange
// bleibt begrenzt, auch wenn die Gegenstelle ungefragt Antworten sendet.
func (r *runState) pumpStdio(ch io.Writer) {
	replies := make(chan []byte, 1)
	defer close(replies)

	go func() {
		for p := range replies {
			if writeRaw(ch, p) != nil {
				_ = r.conn.Close() // blockierendes Lesen wecken
				return
			}
		}
	}()
	for {
		p, err := frame.Read(r.conn, MaxJobFrame)
		if err != nil {
			return
		}
		v, err := frame.DecodeToGuard(p, 0)
		if err != nil {
			return
		}
		switch v.(type) {
		case *frame.ToolResult, *frame.ETLChunk, *frame.ETLEnd,
			*frame.ObjektBereit, *frame.ObjektChunk, *frame.ObjektEnd:
		default:
			return
		}
		select {
		case replies <- p:
		default:
			return
		}
	}
}

// Beide Ausgabedeskriptoren und januaport.log teilen dieselbe Grenze.
func (r *runState) sendLog(s string) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if data := r.log.Append(s); data != "" {
		return frame.Write(r.conn, frame.Log{Type: frame.TypeLog, Data: data})
	}
	return nil
}

// true: bis EOF gelesen und alles bis zur Log-Grenze gesendet.
func (r *runState) pumpLog(src io.Reader) bool {
	buf := make([]byte, 64<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 && r.sendLog(string(buf[:n])) != nil {
			return false
		}
		if err != nil {
			return errors.Is(err, io.EOF)
		}
	}
}
