package guard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"testing"
	"testing/iotest"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/kanal"
)

// Nur die Quelle ist nachgestellt. Der Mitschnitt liegt vor der zweiten
// Prüfung im Wächter, damit auch dort verworfene Lecks auffallen.
type defekteQuelle struct {
	beimOeffnen bool
	antwort     io.Writer
}

func (*defekteQuelle) ETL(context.Context, string, []byte) error { return frame.ErrInvalid }
func (*defekteQuelle) Done() <-chan error                        { return nil }
func (*defekteQuelle) Completed()                                {}

func (q *defekteQuelle) Objekt(context.Context, frame.ObjektOpen) (io.ReadCloser, int64, string) {
	err := fmt.Errorf("Quelle: %w", &url.Error{
		Op: "Get", URL: "https://objekt.invalid/privat?signatur=URLKANARIE",
		Err: errors.New("Lauf-Token TOKENKANARIE"),
	})
	if q.beimOeffnen {
		// Ein fehlerhafter Adapter reicht den Fehlertext als Status ein.
		return nil, 0, err.Error()
	}
	return io.NopCloser(iotest.ErrReader(err)), 1, frame.ObjektOK
}

func (q *defekteQuelle) ObjektAntwort(v any) error { return frame.Write(q.antwort, v) }

func TestObjektQuellfehlerBleibtIntern(t *testing.T) {
	for _, tc := range []struct {
		phase, status string
		beimOeffnen   bool
	}{{"Öffnen", "fehler", true}, {"Lesen", "abgebrochen", false}} {
		t.Run(tc.phase, func(t *testing.T) {
			p := startStdio(t)
			p.send(t, jobFrame(t, `import januaport, os
januaport.objekt_lesen.__globals__["_WORK"] = os.path.dirname(os.getcwd())
try:
    januaport.objekt_lesen("box", "a/b", "ziel")
except januaport.ObjektFehler as exc:
    assert exc.args == (exc.status,) and vars(exc) == {"status": exc.status}
    januaport.log(exc.status, str(exc), repr(exc))
else:
    raise AssertionError
`, "{}"))
			var draht bytes.Buffer
			q := &defekteQuelle{tc.beimOeffnen, io.MultiWriter(&draht, p.in)}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			res := laufkern.Run(ctx, kanal.New(ctx, p.out, p.in), laufkern.Spec{}, nil, q)

			// Vollständiger Vergleich schließt auch zusätzliche Fehlerfelder aus.
			if !tc.beimOeffnen {
				bereit, err := frame.Read(&draht, frame.MaxJobFrame)
				if err != nil || string(bereit) != `{"type":"objekt_bereit","id":1,"laenge":1}` {
					t.Fatal("unerwartete Eröffnungsantwort")
				}
			}
			end, err := frame.Read(&draht, frame.MaxJobFrame)
			want := fmt.Sprintf(`{"type":"objekt_end","id":1,"status":"%s","bytes":0,"sha256":""}`, tc.status)
			if err != nil || string(end) != want || draht.Len() != 0 {
				t.Error("Unerwarteter Inhalt oder zusätzlicher Rahmen bei objekt_end")
			}
			if res.End != "ok" || res.Log != fmt.Sprintf("%[1]s %[1]s ObjektFehler('%[1]s')\n", tc.status) {
				t.Error("SDK-Fehler oder Laufprotokoll weicht von der festen Klasse ab")
			}
		})
	}
}
