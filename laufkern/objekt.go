package laufkern

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"io"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

// ObjektErweiterung ist zusätzlich zu Erweiterung optional. Der Adapter
// liefert bei ok eine Quelle und die angekündigte Länge. Run übernimmt Close.
// Aufrufe einschließlich Lesen und Schreiben müssen zeitlich begrenzt sein.
type ObjektErweiterung interface {
	Objekt(context.Context, frame.ObjektOpen) (io.ReadCloser, int64, string)
	ObjektAntwort(any) error
}

type uebertragung struct {
	id, laenge, gesendet int64
	quelle               io.ReadCloser
	summe                hash.Hash
}

func (u *uebertragung) schliessen() {
	if u.quelle != nil {
		_ = u.quelle.Close()
		u.quelle = nil
	}
}

func objektEnde(id int64, status string) frame.ObjektEnd {
	return frame.ObjektEnd{Type: frame.TypeObjektEnd, ID: id, Status: status}
}

func (u *uebertragung) start(ctx context.Context, e ObjektErweiterung, o frame.ObjektOpen) any {
	if u.quelle != nil {
		return objektEnde(o.ID, frame.ObjektAbgewiesen)
	}
	q, n, status := e.Objekt(ctx, o)
	switch status {
	case frame.ObjektOK:
		switch {
		case n > frame.MaxObjektBytes:
			status = frame.ObjektZuGross
		case n < 0 || q == nil:
			status = frame.ObjektVertrag
		default:
			*u = uebertragung{id: o.ID, quelle: q, laenge: n, summe: sha256.New()}
			return frame.ObjektBereit{Type: frame.TypeObjektBereit, ID: o.ID, Laenge: n}
		}
	case frame.ObjektAbgewiesen, frame.ObjektZuGross, frame.ObjektAbgebrochen, frame.ObjektVertrag, frame.ObjektNichtVerfuegbar:
	default:
		status = frame.ObjektFehler
	}
	if q != nil {
		_ = q.Close()
	}
	return objektEnde(o.ID, status)
}

func (u *uebertragung) next(id int64) any {
	if u.quelle == nil || u.id != id {
		return objektEnde(id, frame.ObjektVertrag)
	}
	// Ein zusätzliches Byte erkennt Überlänge auch nach einem vollen Stück.
	rest := u.laenge - u.gesendet
	buf := make([]byte, min(rest+1, frame.MaxObjektChunk))
	n, err := u.quelle.Read(buf)
	end := objektEnde(id, frame.ObjektVertrag)
	end.Bytes = u.gesendet
	switch {
	case int64(n) > rest:
	case err != nil && err != io.EOF:
		end.Status = frame.ObjektAbgebrochen
	case n > 0:
		u.gesendet += int64(n)
		_, _ = u.summe.Write(buf[:n])
		return frame.ObjektChunk{Type: frame.TypeObjektChunk, ID: id, DataB64: base64.StdEncoding.EncodeToString(buf[:n])}
	case err == io.EOF && rest == 0:
		end.Status = frame.ObjektOK
		end.SHA256 = hex.EncodeToString(u.summe.Sum(nil))
	}
	u.schliessen()
	return end
}

func (r *runner) objekt(ctx context.Context, m any) (string, string) {
	e, ok := r.erw.(ObjektErweiterung)
	if !ok {
		return "limit", "frame"
	}
	var antwort any
	switch v := m.(type) {
	case *frame.ObjektOpen:
		antwort = r.transfer.start(ctx, e, *v)
	case *frame.ObjektClose:
		// Ein Ende kann bereits unterwegs sein. Nur die aktive ID erhält eines.
		u := &r.transfer
		if u.quelle == nil || u.id != v.ID {
			return "", ""
		}
		u.schliessen()
		end := objektEnde(v.ID, frame.ObjektAbgebrochen)
		end.Bytes = u.gesendet
		antwort = end
	case *frame.ObjektNext:
		antwort = r.transfer.next(v.ID)
	}
	if e.ObjektAntwort(antwort) != nil {
		return "limit", "sandbox_lost"
	}
	return "", ""
}
