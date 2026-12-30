package mediator

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// #2321: Kopie, structuredContent und Kodierung eines großen Ergebnisses kosten
// ein Vielfaches seiner Länge. Acht zugleich sprengen den Speicher des
// vermittlers und reißen alle Läufe mit. Die Schleuse lässt höchstens
// contract.MaxOutputBytes zugleich durch, in der Reihenfolge des Eintreffens,
// bis die HTTP-Antwort geschrieben oder die Anfrage beendet ist.

const einMiB = 1 << 20

// wartet meldet, dass ch innerhalb von 150 ms nichts liefert.
func wartet(t *testing.T, ch <-chan error, was string) {
	t.Helper()
	select {
	case err := <-ch:
		t.Fatalf("%s: nicht gewartet (%v)", was, err)
	case <-time.After(150 * time.Millisecond):
	}
}

func kommt(t *testing.T, ch <-chan error, was string) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: kommt nicht", was)
		return nil
	}
}

func belegen(s *ausgabeSchleuse, ctx context.Context, n int) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- s.belegen(ctx, n) }()
	return ch
}

// frei prüft, dass die ganze Kapazität wieder verfügbar ist.
func frei(t *testing.T, s *ausgabeSchleuse) {
	t.Helper()
	ctx, fertig := s.anfrage(context.Background())
	defer fertig()
	if err := kommt(t, belegen(s, ctx, contract.MaxOutputBytes), "ganze Kapazität"); err != nil {
		t.Fatal(err)
	}
}

func TestSchleuseGewichtetNachAusgabeLaenge(t *testing.T) {
	for _, tc := range []struct {
		name          string
		erste, zweite int
		zweiteWartet  bool
	}{
		{"zwei Hälften passen", 8 * einMiB, 8 * einMiB, false},
		{"ein Byte zu viel", 8 * einMiB, 8*einMiB + 1, true},
		{"größtes Ergebnis hält alles", contract.MaxOutputBytes, 1, true},
		{"über der Kapazität zählt als Kapazität", contract.MaxOutputBytes + einMiB, 1, true},
		{"leere Ausgabe wartet nie", contract.MaxOutputBytes, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newAusgabeSchleuse(time.Minute)
			a, fertigA := s.anfrage(context.Background())
			defer fertigA()
			b, fertigB := s.anfrage(context.Background())
			defer fertigB()
			if err := kommt(t, belegen(s, a, tc.erste), "erste"); err != nil {
				t.Fatal(err)
			}
			zweite := belegen(s, b, tc.zweite)
			if tc.zweiteWartet {
				wartet(t, zweite, "zweite")
				fertigA()
			}
			if err := kommt(t, zweite, "zweite"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSchleuseBedientInReihenfolge(t *testing.T) {
	s := newAusgabeSchleuse(time.Minute)
	ctx := func() (context.Context, func()) {
		return s.anfrage(context.Background())
	}
	halter, halterFertig := ctx()
	if err := s.belegen(halter, contract.MaxOutputBytes); err != nil {
		t.Fatal(err)
	}
	gross, grossFertig := ctx()
	klein, kleinFertig := ctx()
	defer kleinFertig()
	g := belegen(s, gross, contract.MaxOutputBytes)
	wartet(t, g, "große hinter dem Halter")
	k := belegen(s, klein, 1)
	wartet(t, k, "kleine hinter der großen")
	halterFertig()
	if err := kommt(t, g, "große zuerst"); err != nil {
		t.Fatal(err)
	}
	wartet(t, k, "kleine überholt nicht")
	grossFertig()
	if err := kommt(t, k, "kleine danach"); err != nil {
		t.Fatal(err)
	}
}

// Altes Protokoll: der Handler-Kontext endet beim Abbruch der Anfrage nicht.
// Die Schleuse hört deshalb auf beide Kontexte.
func TestSchleuseWartenEndet(t *testing.T) {
	for _, tc := range []struct {
		name string
		// handlerEndet: der Handler-Kontext selbst wird abgebrochen
		handlerEndet bool
	}{
		{"Anfrage bricht ab", false},
		{"Handler-Kontext endet", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newAusgabeSchleuse(time.Minute)
			halter, halterFertig := s.anfrage(context.Background())
			if err := s.belegen(halter, contract.MaxOutputBytes); err != nil {
				t.Fatal(err)
			}
			anfrage, abbrechen := context.WithCancel(context.Background())
			defer abbrechen()
			ctx, fertig := s.anfrage(anfrage)
			defer fertig()
			handler := context.WithoutCancel(ctx)
			if tc.handlerEndet {
				var cancel context.CancelFunc
				handler, cancel = context.WithCancel(handler)
				abbrechen = cancel
			}
			warten := belegen(s, handler, 1)
			wartet(t, warten, "Warten")
			abbrechen()
			if err := kommt(t, warten, "Abbruch"); err == nil {
				t.Fatal("Abbruch im Warten ohne Fehler")
			}
			halterFertig()
			fertig()
			frei(t, s)
		})
	}
}

func TestSchleuseGibtGenauEinmalFrei(t *testing.T) {
	s := newAusgabeSchleuse(time.Minute)
	ctx, fertig := s.anfrage(context.Background())
	if err := s.belegen(ctx, einMiB); err != nil {
		t.Fatal(err)
	}
	fertig()
	fertig() // ein zweites Release ließe semaphore.Weighted abbrechen
	// Nach dem Ende der Anfrage hält eine Nachzüglerin nichts mehr.
	if err := s.belegen(ctx, einMiB); err == nil {
		t.Fatal("Belegung nach Ende der Anfrage")
	}
	frei(t, s)
}

func TestSchleuseOhneTraegerIstEinFehler(t *testing.T) {
	if err := newAusgabeSchleuse(time.Minute).belegen(context.Background(), 1); err == nil {
		t.Fatal("Belegung ohne HTTP-Anfrage")
	}
}

// Die Hülle gibt frei, wenn der Handler zurückkehrt — auch per Panik.
func TestSchleuseHuelleGibtFrei(t *testing.T) {
	for _, tc := range []struct {
		name string
		ende func()
	}{
		{"Rückkehr", func() {}},
		{"Panik", func() { panic(http.ErrAbortHandler) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newAusgabeSchleuse(time.Minute)
			h := s.huelle(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				if err := s.belegen(r.Context(), contract.MaxOutputBytes); err != nil {
					t.Error(err)
				}
				tc.ende()
			}))
			func() {
				defer func() { _ = recover() }()
				h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}")))
			}()
			frei(t, s)
		})
	}
}

// Was an der Anfrage hängt (die Platzzählung eines Laufs, R1), läuft genau
// einmal: am Ende der Anfrage, auch per Panik, und sofort, wenn keine offen ist.
func TestSchleuseBeiEnde(t *testing.T) {
	s := newAusgabeSchleuse(time.Minute)
	zaehler := 0
	f := func() { zaehler++ }
	for _, tc := range []struct {
		name string
		ende func()
	}{
		{"Rückkehr", func() {}},
		{"Panik", func() { panic(http.ErrAbortHandler) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			zaehler = 0
			var ctx context.Context
			h := s.huelle(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				ctx = r.Context()
				s.beiEnde(ctx, f)
				if zaehler != 0 {
					t.Error("schon vor dem Ende der Anfrage gelaufen")
				}
				tc.ende()
			}))
			func() {
				defer func() { _ = recover() }()
				h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}")))
			}()
			if zaehler != 1 {
				t.Fatalf("am Ende %d-mal gelaufen", zaehler)
			}
			s.beiEnde(ctx, f) // Nachzügler nach dem Ende
			if zaehler != 2 {
				t.Fatalf("nach dem Ende nicht sofort: %d", zaehler)
			}
		})
	}
	zaehler = 0
	s.beiEnde(context.Background(), f)
	if zaehler != 1 {
		t.Fatalf("ohne Anfrage nicht sofort: %d", zaehler)
	}
	ctx, fertig := s.anfrage(context.Background())
	s.beiEnde(ctx, f)
	fertig()
	fertig()
	if zaehler != 2 {
		t.Fatalf("zweites fertig: %d", zaehler)
	}
}

// Ein Gateway, das die Antwort nicht abholt, hält die Schleuse höchstens eine
// Schreibfrist lang.
func TestSchleuseSchreibfristJeAntwort(t *testing.T) {
	s := newAusgabeSchleuse(500 * time.Millisecond)
	geschrieben := make(chan error, 1)
	srv := httptest.NewServer(s.huelle(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := s.belegen(r.Context(), contract.MaxOutputBytes); err != nil {
			t.Error(err)
		}
		_, err := w.Write(make([]byte, 64*einMiB))
		geschrieben <- err
	})))
	t.Cleanup(srv.Close)
	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := io.WriteString(conn, "POST /mcp HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\n{}"); err != nil {
		t.Fatal(err)
	}
	if err := kommt(t, geschrieben, "Schreiben ohne Abnehmer"); err == nil {
		t.Fatal("Schreiben ohne Abnehmer ohne Fehler")
	}
	frei(t, s)
}

// Die Frist läuft ab dem ersten geschriebenen Byte: Ein langsames Kodieren
// davor kostet das Ergebnis nicht.
func TestSchleuseSchreibfristBeginntMitDemSchreiben(t *testing.T) {
	s := newAusgabeSchleuse(200 * time.Millisecond)
	srv := httptest.NewServer(s.huelle(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := s.belegen(r.Context(), contract.MaxOutputBytes); err != nil {
			t.Error(err)
		}
		time.Sleep(400 * time.Millisecond)
		_, _ = io.WriteString(w, "ok\n")
	})))
	t.Cleanup(srv.Close)
	res, err := http.Post(srv.URL, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if body, err := io.ReadAll(res.Body); err != nil || string(body) != "ok\n" {
		t.Fatalf("Antwort = %q, %v", body, err)
	}
}

// Die Frist gilt je Antwort: Die nächste Anfrage auf derselben Verbindung
// erbt sie nicht.
func TestSchleuseSchreibfristBleibtNichtAnDerVerbindung(t *testing.T) {
	s := newAusgabeSchleuse(100 * time.Millisecond)
	var erste bool
	srv := httptest.NewServer(s.huelle(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !erste {
			erste = true
			if err := s.belegen(r.Context(), 1); err != nil {
				t.Error(err)
			}
		} else {
			time.Sleep(300 * time.Millisecond)
		}
		_, _ = io.WriteString(w, "ok\n")
	})))
	t.Cleanup(srv.Close)
	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	br := bufio.NewReader(conn)
	for i := range 2 {
		if _, err := io.WriteString(conn, "POST /mcp HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\n{}"); err != nil {
			t.Fatal(err)
		}
		res, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatalf("Antwort %d: %v", i+1, err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
	}
}

// rohAufruf stellt tools/call als eine POST-Anfrage im alten Protokoll, in dem
// der Abbruch der Anfrage den Handler-Kontext nicht beendet.
func rohAufruf(ctx context.Context, url, commit, body string) *http.Request {
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, url+"/mcp", strings.NewReader(body))
	r.Header = runHeaders(commit)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("MCP-Protocol-Version", "2025-06-18")
	return r
}

const rohQuick = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"quick","arguments":{}}}`

// ausgabeLauf ist ein Wächter, der text ausgibt und sauber endet.
func (e *env) ausgabeLauf(instance, text string) chan struct{} {
	return e.oneRun(instance, func(g *fakeGuard, _ frame.Job) {
		g.send(frame.Output{Type: frame.TypeOutput, Data: text})
		g.exited(0)
	})
}

// Über den ganzen Weg: Der Träger erreicht die Middleware, das Ergebnis wartet
// vor der Schleuse. Der Lauf zählt dabei weiter, bis es ausgeliefert ist: Auf
// dem einen Platz beginnt der nächste erst danach (R1, #2321).
func TestAusgabeWartetAnDerSchleuseUndDerLaufZaehltWeiter(t *testing.T) {
	e := newEnv(t, nil)
	e.writePins(e.quickPin())
	halter, halterFertig := e.m.ausgaben.anfrage(context.Background())
	defer halterFertig()
	if err := e.m.ausgaben.belegen(halter, contract.MaxOutputBytes); err != nil {
		t.Fatal(err)
	}
	done := e.ausgabeLauf("i1", `{"a":1}`)
	e.waitReady("quick")
	antwort := make(chan error, 1)
	var text string
	go func() {
		res, err := e.call("quick", map[string]any{}, e.fx.commit)
		if err == nil && len(res.Content) == 1 {
			if tc, ok := res.Content[0].(*mcp.TextContent); ok {
				text = tc.Text
			}
		}
		antwort <- err
	}()
	<-done
	wartet(t, antwort, "Ergebnis vor der Schleuse")
	e.wartePlatzFrei(1)
	// Die neue Instanz ist angemeldet, bekommt aber noch keinen Auftrag.
	h := e.halte(t, e.sock, "i2")
	e.warteRegistriert(2)
	zweiter := e.rufe(context.Background(), "quick", map[string]any{}, e.fx.commit, nil)
	select {
	case <-h.jobs:
		t.Fatal("zweiter Lauf beginnt, solange das erste Ergebnis offen ist")
	case <-time.After(200 * time.Millisecond):
	}
	halterFertig()
	if err := kommt(t, antwort, "Ergebnis"); err != nil {
		t.Fatal(err)
	}
	h.job(t)
	h.beende()
	assertEnd(t, warte(t, zweiter), contract.EndOK, "")
	if text != `{"a":1}` {
		t.Fatalf("Text = %q", text)
	}
	frei(t, e.m.ausgaben)
}

// Gibt das Gateway im Warten auf, endet die Anfrage, ohne die Schleuse zu
// halten — auch im alten Protokoll.
func TestAbbruchImWartenBeendetDieAnfrage(t *testing.T) {
	e := newEnv(t, nil)
	e.writePins(e.quickPin())
	halter, halterFertig := e.m.ausgaben.anfrage(context.Background())
	defer halterFertig()
	if err := e.m.ausgaben.belegen(halter, contract.MaxOutputBytes); err != nil {
		t.Fatal(err)
	}
	beendet := make(chan error, 1)
	inner := e.m.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(w, r)
		beendet <- nil
	}))
	t.Cleanup(srv.Close)
	done := e.ausgabeLauf("i1", "ergebnis")
	e.waitReady("quick")
	ctx, abbrechen := context.WithCancel(context.Background())
	defer abbrechen()
	go func() {
		res, err := http.DefaultClient.Do(rohAufruf(ctx, srv.URL, e.fx.commit, rohQuick))
		if err == nil {
			_ = res.Body.Close()
		}
	}()
	<-done
	wartet(t, beendet, "Anfrage vor der Schleuse")
	abbrechen()
	_ = kommt(t, beendet, "Anfrage nach Abbruch")
	halterFertig()
	frei(t, e.m.ausgaben)
}

// Ein Stapel mehrerer Aufrufe in einer Anfrage hielte die Schleuse mit dem
// ersten Ergebnis und wartete mit dem zweiten auf sich selbst. Das Gateway
// stapelt nie; MCP kennt es seit 2025-06-18 nicht mehr.
func TestStapelAnfrageWirdAbgewiesen(t *testing.T) {
	e := newEnv(t, nil)
	e.writePins(e.quickPin())
	dialGuard(t, e.sock, "i1", 2)
	e.waitReady("quick")
	for _, body := range []string{
		"[" + rohQuick + "]",
		" \r\n\t[" + rohQuick + "]",
	} {
		r := rohAufruf(context.Background(), e.srv.URL, e.fx.commit, body)
		r.Header.Del("MCP-Protocol-Version")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("Stapel %q: Status %d", body[:4], res.StatusCode)
		}
	}
}
