package guard

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/kanal"
)

type testAblage struct {
	defekteQuelle
	geoeffnet int
}

func (a *testAblage) Objekt(context.Context, frame.ObjektOpen) (io.ReadCloser, int64, string) {
	a.geoeffnet++
	return io.NopCloser(strings.NewReader("abc")), 3, frame.ObjektOK
}

func (*testAblage) Call(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"ok":true}`), nil
}

func TestObjektCloseNachENOSPC(t *testing.T) {
	p := startStdio(t)
	p.send(t, jobFrame(t, `import errno, januaport, os
work = os.path.dirname(os.getcwd())
januaport.objekt_lesen.__globals__["_WORK"] = work
fdopen = os.fdopen
class Voll:
    def __init__(self, *args):
        self.file = fdopen(*args)
    def __enter__(self):
        return self
    def __exit__(self, *args):
        self.file.close()
    def write(self, data):
        self.file.write(data[:1])
        raise OSError(errno.ENOSPC, "voll")
os.fdopen = Voll
try:
    januaport.objekt_lesen("box", "a", "ziel")
except januaport.ObjektFehler as exc:
    assert exc.status == "fehler"
else:
    raise AssertionError
finally:
    os.fdopen = fdopen
assert os.listdir(work) == ["pin"]
assert januaport.call("probe") == {"ok": True}
januaport.objekt_lesen("box", "a:b", "ziel")
assert open("../ziel", "rb").read() == b"abc"
`, "{}"))
	a := &testAblage{defekteQuelle: defekteQuelle{antwort: p.in}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	res := laufkern.Run(ctx, kanal.New(ctx, p.out, p.in), laufkern.Spec{Tools: []string{"probe"}, ToolCalls: 1}, a, a)
	if res.End != "ok" || res.ToolCalls != 1 || a.geoeffnet != 2 {
		t.Fatal(res, a.geoeffnet)
	}
}
