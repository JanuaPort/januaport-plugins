package client

import (
	"context"
	"encoding/base64"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/etl"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

// Der Laufkern besitzt die Quelle und entscheidet über Länge, Hash und Ende.
// Nur der Rahmenleser darf parallel dazu einen blockierenden Abruf abbrechen.
type sandboxSession struct {
	*etl.Session
	dienst    *objektDienst
	writer    etl.Writer
	ctx       context.Context
	ergebnis  objektErgebnis
	verwendet map[string]bool

	mu      sync.Mutex
	id      int64
	stop    context.CancelFunc
	closeID int64
	beendet bool
}

func (s *sandboxSession) beobachte(typ string, f frame.Input) {
	if s.dienst == nil {
		return
	}
	var id int64
	if typ == frame.TypeObjektClose {
		if v, e := frame.Decode(f.Payload); e == nil {
			id = v.(*frame.ObjektClose).ID
		}
	}
	// Auch ein schon vor Eintritt in Objekt gelesener Close zählt. Der
	// ungepufferte Kanal lässt genau einen Rahmen Vorlauf zu.
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeID = id
	s.beendet = f.Err != nil || typ == frame.TypeExited
	if s.stop != nil && (s.beendet || id == s.id) {
		s.stop()
	}
}

func (s *sandboxSession) Objekt(ctx context.Context, o frame.ObjektOpen) (io.ReadCloser, int64, string) {
	d := s.dienst
	if d == nil {
		return nil, 0, frame.ObjektAbgewiesen
	}
	ctx, stop := context.WithCancel(ctx)
	s.mu.Lock()
	s.id, s.stop = o.ID, stop
	if s.beendet || s.closeID == o.ID {
		stop()
	}
	s.mu.Unlock()
	v, status := d.anfordern(ctx, o)
	if transferID.MatchString(v.ID) {
		if s.verwendet[v.ID] {
			return nil, 0, frame.ObjektVertrag
		}
		if s.verwendet == nil {
			s.verwendet = make(map[string]bool)
		}
		s.verwendet[v.ID] = true
		s.ergebnis = objektErgebnis{ID: v.ID, Status: frame.ObjektAbgebrochen}
	}
	if ctx.Err() != nil {
		return nil, 0, frame.ObjektAbgebrochen
	}
	if status != frame.ObjektOK {
		return nil, 0, status
	}
	if v.Laenge == 0 {
		return io.NopCloser(strings.NewReader("")), 0, frame.ObjektOK
	}
	gateway, _ := url.Parse(d.api.base)
	return d.bucket.get(ctx, gateway.Hostname(), v, d.idle)
}

func (s *sandboxSession) ObjektAntwort(v any) error {
	deadline := time.Now().Add(10 * time.Second)
	if wall, ok := s.ctx.Deadline(); ok && wall.Before(deadline) {
		deadline = wall
	}
	if err := s.writer.SetWriteDeadline(deadline); err != nil {
		return err
	}
	err := frame.Write(s.writer, v)
	_ = s.writer.SetWriteDeadline(time.Time{})
	if err != nil {
		return err
	}
	switch m := v.(type) {
	case frame.ObjektChunk:
		s.ergebnis.Bytes += int64(base64.RawStdEncoding.DecodedLen(len(strings.TrimRight(m.DataB64, "="))))
	case frame.ObjektEnd:
		// Ein zweites open (auch mit derselben ID) gehört nicht zum Transfer.
		if m.ID == s.id && (m.Status != frame.ObjektAbgewiesen || s.ergebnis.ID == "") {
			s.ergebnis.Status = m.Status
			s.ergebnis.Bytes = m.Bytes
			s.ergebnis.SHA256 = m.SHA256
			s.abschluss()
		}
	}
	return nil
}

// Nach objekt_end oder ersatzweise beim Verlassen von stdioRun.
func (s *sandboxSession) abschluss() {
	s.mu.Lock()
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	s.id = 0
	s.mu.Unlock()
	if s.ergebnis.ID != "" {
		e := s.ergebnis
		s.ergebnis = objektErgebnis{}
		s.dienst.melden(e)
	}
}
