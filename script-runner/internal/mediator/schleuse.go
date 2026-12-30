package mediator

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// ausgabeFrist ist die Schreibfrist einer Antwort ab ihrem ersten Byte: Ein
// Gateway, das nicht abholt, hält die Schleuse nicht länger.
const ausgabeFrist = 30 * time.Second

// ausgabeSchleuse lässt Ergebnisse nur bis zusammen contract.MaxOutputBytes
// zugleich kodieren und ausliefern (JanuaPort/januaport#2321): Kopie und
// JSON-Kodierung kosten ein Vielfaches der Ausgabe, acht größte zugleich
// sprengten den Speicher und rissen alle Läufe mit. semaphore.Weighted
// bedient in der Reihenfolge des Eintreffens.
type ausgabeSchleuse struct {
	sem   *semaphore.Weighted
	frist time.Duration
}

// ausgabeTraeger hält die Belegung genau einer HTTP-Anfrage. Die Middleware
// belegt, die HTTP-Hülle gibt frei: Das SDK kodiert und schreibt erst nach der
// Rückkehr des Handlers.
type ausgabeTraeger struct {
	anfrage context.Context

	mu     sync.Mutex
	belegt int64
	ende   bool
	// danach läuft einmal am Ende der Anfrage.
	danach []func()
}

type traegerKey struct{}

var errOhneAnfrage = errors.New("mediator: Ergebnis ohne offene Anfrage")

func newAusgabeSchleuse(frist time.Duration) *ausgabeSchleuse {
	return &ausgabeSchleuse{sem: semaphore.NewWeighted(contract.MaxOutputBytes), frist: frist}
}

// anfrage legt den Träger einer HTTP-Anfrage in ihren Kontext; das SDK reicht
// dessen Werte bis in die Middleware durch. fertig gibt genau einmal frei.
func (s *ausgabeSchleuse) anfrage(ctx context.Context) (context.Context, func()) {
	t := &ausgabeTraeger{}
	ctx = context.WithValue(ctx, traegerKey{}, t)
	t.anfrage = ctx
	return ctx, func() { s.frei(t) }
}

// belegen wartet, bis n Ausgabe-Byte durchdürfen. Das Warten endet mit ctx
// und mit der Anfrage: Im alten Protokoll endet ctx beim Abbruch nicht.
func (s *ausgabeSchleuse) belegen(ctx context.Context, n int) error {
	t, ok := ctx.Value(traegerKey{}).(*ausgabeTraeger)
	if !ok {
		return errOhneAnfrage
	}
	gewicht := min(int64(n), contract.MaxOutputBytes)
	if gewicht == 0 {
		return nil
	}
	warten, abbrechen := context.WithCancel(ctx)
	defer abbrechen()
	defer context.AfterFunc(t.anfrage, abbrechen)()
	if err := s.sem.Acquire(warten, gewicht); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ende {
		s.sem.Release(gewicht)
		return errOhneAnfrage
	}
	t.belegt += gewicht
	return nil
}

// beiEnde ruft f genau einmal, wenn die Anfrage von ctx beendet ist: die
// Antwort geschrieben, abgebrochen oder an der Schreibfrist gescheitert. Ist
// sie schon zu Ende oder gibt es keine, sofort.
func (s *ausgabeSchleuse) beiEnde(ctx context.Context, f func()) {
	if t, ok := ctx.Value(traegerKey{}).(*ausgabeTraeger); ok && t.merke(f) {
		return
	}
	f()
}

// merke hebt f bis zum Ende der Anfrage auf; false, wenn sie schon zu Ende ist.
func (t *ausgabeTraeger) merke(f func()) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ende {
		t.danach = append(t.danach, f)
	}
	return !t.ende
}

func (s *ausgabeSchleuse) frei(t *ausgabeTraeger) {
	t.mu.Lock()
	t.ende = true
	belegt, danach := t.belegt, t.danach
	t.belegt, t.danach = 0, nil
	t.mu.Unlock()
	if belegt > 0 {
		s.sem.Release(belegt)
	}
	for _, f := range danach {
		f()
	}
}

// huelle umschließt den MCP-Handler und gibt frei, sobald die Antwort
// geschrieben oder die Anfrage beendet ist, auch per Panik. Eine
// Stapelanfrage weist sie ab: Ihre Antwort geht erst gesammelt hinaus, ein
// zweites großes Ergebnis wartete auf das erste derselben Anfrage.
func (s *ausgabeSchleuse) huelle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, fertig := s.anfrage(r.Context())
		defer fertig()
		r = r.WithContext(ctx)
		if stapel(r) {
			http.Error(w, "batching is not supported", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(&fristAntwort{ResponseWriter: w, frist: s.frist}, r)
	})
}

// fristAntwort setzt die Schreibfrist mit dem ersten Byte; das Kodieren davor
// zählt nicht mit. net/http nimmt sie nach der Antwort wieder von der
// Verbindung.
type fristAntwort struct {
	http.ResponseWriter
	frist  time.Duration
	laeuft bool
}

func (a *fristAntwort) Write(p []byte) (int, error) {
	if !a.laeuft {
		a.laeuft = true
		// Ohne echte Verbindung (Rekorder im Test) gibt es keine Frist.
		_ = http.NewResponseController(a.ResponseWriter).SetWriteDeadline(time.Now().Add(a.frist))
	}
	return a.ResponseWriter.Write(p)
}

// Flush und Unwrap lassen dem SDK, was die Antwort darunter kann.
func (a *fristAntwort) Flush() { _ = http.NewResponseController(a.ResponseWriter).Flush() }

func (a *fristAntwort) Unwrap() http.ResponseWriter { return a.ResponseWriter }

// stapel sieht auf das erste Zeichen des Körpers und lässt ihn lesbar.
func stapel(r *http.Request) bool {
	br := bufio.NewReader(r.Body)
	r.Body = struct {
		io.Reader
		io.Closer
	}{br, r.Body}
	for {
		b, err := br.Peek(1)
		if err != nil {
			return false
		}
		switch b[0] {
		case ' ', '\t', '\r', '\n':
			_, _ = br.Discard(1)
		default:
			return b[0] == '['
		}
	}
}
