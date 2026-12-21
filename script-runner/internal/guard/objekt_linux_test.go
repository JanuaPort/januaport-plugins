package guard

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"testing"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

func TestObjektPumpen(t *testing.T) {
	var hin, zurueck, falsch bytes.Buffer
	for _, v := range []any{frame.ObjektOpen{Type: "objekt_open", ID: 1, Ablage: "box", Schluessel: "a", Richtung: "lesen"}, frame.ObjektNext{Type: "objekt_next", ID: 1}, frame.ObjektClose{Type: "objekt_close", ID: 1}} {
		if err := frame.Write(&hin, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []any{frame.ObjektBereit{Type: "objekt_bereit", ID: 1, Laenge: 1}, frame.ObjektChunk{Type: "objekt_chunk", ID: 1, DataB64: "YQ=="}, frame.ObjektEnd{Type: "objekt_end", ID: 1, Status: "abgebrochen"}} {
		if err := frame.Write(&zurueck, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{
		`{"type":"objekt_close","id":0}`, `{"type":"objekt_end","id":1,"status":"https://privat","bytes":0,"sha256":""}`, `{"type":"objekt_bereit","id":1,"laenge":0,"url":"https://privat"}`, `{"type":"objekt_open","id":1,"ablage":"box","schluessel":"a","richtung":"schreiben"}`} {
		if err := frame.Write(&falsch, json.RawMessage(s)); err != nil {
			t.Fatal(err)
		}
	}
	input := func() io.ReadCloser {
		return io.NopCloser(bytes.NewReader(bytes.Join([][]byte{hin.Bytes(), zurueck.Bytes(), falsch.Bytes()}, nil)))
	}
	var a, b bytes.Buffer
	r := runState{conn: &pipes{input(), &a}}
	r.pumpBootstrap(input())
	r.pumpMediator(&b)
	if !bytes.Equal(a.Bytes(), hin.Bytes()) {
		t.Errorf("zum Läufer: %v", typesOf(t, a.Bytes()))
	}
	if !bytes.Equal(b.Bytes(), zurueck.Bytes()) {
		t.Errorf("zum Job: %v", typesOf(t, b.Bytes()))
	}
}

func TestObjektStdio(t *testing.T) {
	p := startStdio(t)
	p.send(t, jobFrame(t, `import januaport
send=januaport.call.__globals__["_send"]
recv=januaport.call.__globals__["_recv"]
send(dict(type="objekt_open",id=1,ablage="box",schluessel="a",richtung="lesen"))
for typ in ["objekt_bereit","objekt_chunk","objekt_end"]:
    assert recv()["type"]==typ
    if typ!="objekt_end":
        send(dict(type="objekt_next",id=1))
`, "{}"))
	_ = p.read(t).(*frame.ObjektOpen)
	p.send(t, frame.ObjektBereit{Type: "objekt_bereit", ID: 1, Laenge: 1})
	_ = p.read(t).(*frame.ObjektNext)
	p.send(t, frame.ObjektChunk{Type: "objekt_chunk", ID: 1, DataB64: "YQ=="})
	_ = p.read(t).(*frame.ObjektNext)
	p.send(t, frame.ObjektEnd{Type: "objekt_end", ID: 1, Status: "abgebrochen"})
	if e := p.read(t).(*frame.Exited); e.Code != 0 {
		t.Fatal(e)
	}
	p.end(t, false, false)
}

func TestObjektSDKStdio(t *testing.T) {
	p := startStdio(t)
	p.send(t, jobFrame(t, `import januaport, os
# Das Testverzeichnis des Wächters übernimmt die Rolle von /work.
januaport.objekt_lesen.__globals__["_WORK"] = os.path.dirname(os.getcwd())
januaport.objekt_lesen("box","a/b","ziel")
assert open("../ziel","rb").read() == b"x" * (256 << 10)
`, "{}"))
	data := bytes.Repeat([]byte("x"), 256<<10)
	if o, ok := p.read(t).(*frame.ObjektOpen); !ok || o.ID != 1 || o.Schluessel != "a/b" {
		t.Fatal(o)
	}
	p.send(t, frame.ObjektBereit{Type: "objekt_bereit", ID: 1, Laenge: int64(len(data))})
	_ = p.read(t).(*frame.ObjektNext)
	p.send(t, frame.ObjektChunk{Type: "objekt_chunk", ID: 1, DataB64: base64.StdEncoding.EncodeToString(data)})
	_ = p.read(t).(*frame.ObjektNext)
	p.send(t, frame.ObjektEnd{Type: "objekt_end", ID: 1, Status: "ok", Bytes: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))})
	if e := p.read(t).(*frame.Exited); e.Code != 0 {
		t.Fatal(e)
	}
	p.end(t, false, false)
}
