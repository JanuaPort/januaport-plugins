package mediator

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

func TestObjektVermittler(t *testing.T) {
	e := newETLEnv(t, etlCoreVersion, func(http.ResponseWriter, *http.Request) { t.Error("unerwarteter ETL-Zugriff") })
	res, wait := e.runScript(func(g *fakeGuard) {
		for _, id := range []int64{17, 18} {
			g.send(frame.ObjektOpen{Type: "objekt_open", ID: id, Ablage: "box", Schluessel: "a/b", Richtung: "lesen"})
			_, p, err := g.read()
			if err != nil || string(p) != fmt.Sprintf(`{"type":"objekt_end","id":%d,"status":"nicht_verfuegbar","bytes":0,"sha256":""}`, id) {
				t.Errorf("%s %v", p, err)
			}
			// Nach der Abweisung ist kein Platz belegt. Kein zweites Ende vor der nächsten Antwort.
			g.send(frame.ObjektClose{Type: "objekt_close", ID: id})
		}
	})
	wait()
	assertEnd(t, res, contract.EndOK, "")
}

func TestRustLeerrahmenBeendetLauf(t *testing.T) {
	e := newETLEnv(t, etlCoreVersion, func(http.ResponseWriter, *http.Request) { t.Error("unerwarteter ETL-Zugriff") })
	res, wait := e.runScript(func(g *fakeGuard) {
		if _, err := g.conn.Write([]byte{0, 0, 0, 0}); err != nil {
			t.Error(err)
		}
	})
	wait()
	assertEnd(t, res, contract.EndLimit, contract.DetailFrame)
}
