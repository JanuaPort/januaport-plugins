package laufkern_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	lk "github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/kanal"
	"io"
	"strings"
	"testing"
)

type altETL struct{}

func (altETL) ETL(context.Context, string, []byte) error { return nil }
func (altETL) Done() <-chan error                        { return nil }
func (altETL) Completed()                                {}

type fakeObjekt struct {
	altETL
	data          string
	size          int64
	status        string
	opens, closed int
	out           bytes.Buffer
}
type quelle struct {
	*strings.Reader
	f *fakeObjekt
}

func (q quelle) Close() error { q.f.closed++; return nil }
func (f *fakeObjekt) Objekt(ctx context.Context, o frame.ObjektOpen) (io.ReadCloser, int64, string) {
	f.opens++
	return quelle{strings.NewReader(f.data), f}, f.size, f.status
}
func (f *fakeObjekt) ObjektAntwort(v any) error { return frame.Write(&f.out, v) }
func (f *fakeObjekt) lese(t *testing.T) any {
	t.Helper()
	p, err := frame.Read(&f.out, frame.MaxJobFrame)
	if err != nil {
		t.Fatal(err)
	}
	v, err := frame.DecodeToGuard(p, 0)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func oeffne(id int64) frame.ObjektOpen {
	return frame.ObjektOpen{Type: "objekt_open", ID: id, Ablage: "box", Schluessel: "a/b", Richtung: "lesen"}
}
func weiter(id int64) frame.ObjektNext { return frame.ObjektNext{Type: "objekt_next", ID: id} }
func objektLauf(t *testing.T, e lk.Erweiterung, msgs ...any) lk.Ergebnis {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	return lk.Run(ctx, kanal.New(ctx, wire(t, append(msgs, ok)...), io.Discard), lk.Spec{}, nil, e)
}
func TestObjektOptional(t *testing.T) {
	for _, e := range []lk.Erweiterung{nil, altETL{}} {
		if r := objektLauf(t, e, oeffne(1)); r.Detail != "frame" {
			t.Fatal(r)
		}
	}
}
func TestObjektPull(t *testing.T) {
	data := strings.Repeat("x", 256<<10) + "z"
	f := &fakeObjekt{data: data, size: int64(len(data)), status: "ok"}
	r := objektLauf(t, f, oeffne(1), oeffne(2), weiter(2), weiter(1), weiter(1), weiter(1), oeffne(3))
	if r.End != "ok" || f.opens != 2 || f.closed != 2 {
		t.Fatal(r, f.opens, f.closed)
	}
	if b := f.lese(t).(*frame.ObjektBereit); b.ID != 1 || b.Laenge != f.size {
		t.Fatal(b)
	}
	for _, s := range []string{"abgewiesen", "vertrag"} {
		if e := f.lese(t).(*frame.ObjektEnd); e.ID != 2 || e.Status != s {
			t.Fatal(e)
		}
	}
	for _, part := range []string{data[:256<<10], "z"} {
		if c := f.lese(t).(*frame.ObjektChunk); c.ID != 1 || c.DataB64 != base64.StdEncoding.EncodeToString([]byte(part)) {
			t.Fatal("Stück")
		}
	}
	if e := f.lese(t).(*frame.ObjektEnd); e.ID != 1 || e.Status != "ok" || e.Bytes != f.size || e.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(data))) {
		t.Fatal(e)
	}
	if b := f.lese(t).(*frame.ObjektBereit); b.ID != 3 || f.out.Len() != 0 {
		t.Fatal(b)
	}
}
func TestObjektGrenzen(t *testing.T) {
	for _, c := range []struct {
		name, data, status, want string
		size                     int64
	}{
		{"Überlänge", "xy", "ok", "vertrag", 1}, {"Unterlänge", "", "ok", "vertrag", 1},
		{"SpätesMehr", "x", "ok", "vertrag", 0}, {"Leer", "", "ok", "ok", 0},
		{"Grenze", "", "ok", "zu_gross", 5<<30 + 1}, {"Fehler", "", "https://privat", "fehler", 0},
		{"Abbruch", "", "abgebrochen", "abgebrochen", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeObjekt{data: c.data, size: c.size, status: c.status}
			msgs := []any{oeffne(1)}
			if c.status == "ok" && c.size <= 5<<30 {
				msgs = append(msgs, weiter(1))
			}
			r := objektLauf(t, f, msgs...)
			raw, _ := json.Marshal(r)
			if r.End != "ok" || strings.Contains(string(raw), "https:") || strings.Contains(f.out.String(), "https:") {
				t.Fatal(r)
			}
			if len(msgs) == 2 {
				_ = f.lese(t).(*frame.ObjektBereit)
			}
			if e := f.lese(t).(*frame.ObjektEnd); e.Status != c.want || e.Bytes != 0 || f.closed != 1 {
				t.Fatal(e, f.closed)
			}
		})
	}
}

func TestObjektClose(t *testing.T) {
	close1 := json.RawMessage(`{"type":"objekt_close","id":1}`)
	close2 := json.RawMessage(`{"type":"objekt_close","id":2}`)
	f := &fakeObjekt{data: "x", size: 1, status: "ok"}
	r := objektLauf(t, f, close1, oeffne(1), close2, weiter(1), close1, close1, oeffne(2), weiter(2), weiter(2), close2)
	if r.End != "ok" || f.opens != 2 || f.closed != 2 {
		t.Fatal(r, f.opens, f.closed)
	}
	for i, status := range []string{"abgebrochen", "ok"} {
		id := int64(i + 1)
		if f.lese(t).(*frame.ObjektBereit).ID != id || f.lese(t).(*frame.ObjektChunk).ID != id {
			t.Fatal("falsche ID")
		}
		e := f.lese(t).(*frame.ObjektEnd)
		if e.ID != id || e.Bytes != 1 || e.Status != status {
			t.Fatal(e)
		}
	}
	if f.out.Len() != 0 {
		t.Fatal("zweites Ende")
	}
}
