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

// ausgabeFrist ist die Schreibfrist einer Antwort ab dem Durchlass, Kodieren
// eingeschlossen. Ein Gateway, das nicht abholt, hält die Schleuse nicht länger.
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
	antwort *http.ResponseController

	mu     sync.Mutex
	belegt int64
	ende   bool
}

type traegerKey struct{}

var errOhneAnfrage = errors.New("mediator: Ergebnis ohne offene Anfrage")

func newAusgabeSchleuse(frist time.Duration) *ausgabeSchleuse {
	return &ausgabeSchleuse{sem: semaphore.NewWeighted(contract.MaxOutputBytes), frist: frist}
}

// anfrage legt den Träger einer HTTP-Anfrage in ihren Kontext; das SDK reicht
// dessen Werte bis in die Middleware durch. fertig gibt genau einmal frei.
func (s *ausgabeSchleuse) anfrage(ctx context.Context, w http.ResponseWriter) (context.Context, func()) {
	t := &ausgabeTraeger{antwort: http.NewResponseController(w)}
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
	// Ohne echte Verbindung (Rekorder im Test) gibt es keine Frist zu setzen.
	// net/http nimmt sie nach der Antwort wieder von der Verbindung.
	_ = t.antwort.SetWriteDeadline(time.Now().Add(s.frist))
	return nil
}

func (s *ausgabeSchleuse) frei(t *ausgabeTraeger) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ende = true
	if t.belegt > 0 {
		s.sem.Release(t.belegt)
		t.belegt = 0
	}
}

// huelle umschließt den MCP-Handler und gibt frei, sobald die Antwort
// geschrieben oder die Anfrage beendet ist, auch per Panik. Eine
// Stapelanfrage weist sie ab: Ihre Antwort geht erst gesammelt hinaus, ein
// zweites großes Ergebnis wartete auf das erste derselben Anfrage.
func (s *ausgabeSchleuse) huelle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, fertig := s.anfrage(r.Context(), w)
		defer fertig()
		r = r.WithContext(ctx)
		if stapel(r) {
			http.Error(w, "batching is not supported", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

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
