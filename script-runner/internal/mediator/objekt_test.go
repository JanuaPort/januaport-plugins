package mediator

import (
	"net/http"
	"testing"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

func TestObjektVermittler(t *testing.T) {
	e := newETLEnv(t, etlCoreVersion, func(http.ResponseWriter, *http.Request) { t.Error("unerwarteter ETL-Zugriff") })
	res, wait := e.runScript(func(g *fakeGuard) {
		g.send(frame.ObjektOpen{Type: "objekt_open", ID: 17, Ablage: "box", Schluessel: "a/b", Richtung: "lesen"})
		_, p, err := g.read()
		if err != nil || string(p) != `{"type":"objekt_end","id":17,"status":"nicht_verfuegbar","bytes":0,"sha256":""}` {
			t.Errorf("%s %v", p, err)
		}
	})
	wait()
	assertEnd(t, res, contract.EndOK, "")
}
