package apphost

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// blockingBody zählt, wie viele Pakete gerade gelesen werden, und hält jedes bis release fest.
type blockingBody struct {
	io.Reader
	p       *packageGateway
	started bool
}

func (b *blockingBody) Read(p []byte) (int, error) {
	if !b.started {
		b.started = true
		n := b.p.reading.Add(1)
		for m := b.p.most.Load(); n > m && !b.p.most.CompareAndSwap(m, n); m = b.p.most.Load() {
		}
		b.p.entered <- struct{}{}
		<-b.p.release
	}
	n, err := b.Reader.Read(p)
	if err == io.EOF {
		b.p.reading.Add(-1)
	}
	return n, err
}
func (b *blockingBody) Close() error { return nil }

type packageGateway struct {
	t             *testing.T
	reading, most atomic.Int32
	entered       chan struct{}
	release       chan struct{}
}

func (p *packageGateway) RoundTrip(r *http.Request) (*http.Response, error) {
	app := r.URL.Query().Get("app")
	data, commit := bundle(p.t, app, []fileSpec{{"index.html", "<h1>" + app + "</h1>", ""}})
	return &http.Response{StatusCode: 200, Header: http.Header{"Etag": {`"` + commit + `"`}}, Body: &blockingBody{Reader: strings.NewReader(string(data)), p: p}, Request: r}, nil
}

// Lesen und Prüfen brauchen ein Mehrfaches der Paketgröße; der Behälter trägt zwei zugleich
// (JanuaPort/januaport#2245).
func TestAtMostTwoPackagesLoadAtOnce(t *testing.T) {
	const apps = 6
	f := setup(t)
	gw := &packageGateway{t: t, entered: make(chan struct{}, apps), release: make(chan struct{})}
	f.h.client.Transport = gw
	key, _ := f.h.key()
	results := make(chan error, apps)
	for i := range apps {
		app := fmt.Sprintf("app%d", i)
		go func() {
			files, status := f.h.packageFor(context.Background(), app, key)
			if want := "<h1>" + app + "</h1>"; status != 200 || string(files["index.html"].data) != want {
				results <- fmt.Errorf("%s: %d %q", app, status, files["index.html"].data)
				return
			}
			results <- nil
		}()
	}
	for range 2 {
		select {
		case <-gw.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("keine zwei Abrufe gleichzeitig")
		}
	}
	time.Sleep(200 * time.Millisecond) // Zeit für einen dritten, der nicht kommen darf
	if n := gw.reading.Load(); n != 2 {
		t.Errorf("%d Pakete werden gleichzeitig gelesen, erwartet 2", n)
	}
	close(gw.release)
	for range apps {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if m := gw.most.Load(); m != 2 {
		t.Errorf("höchstens %d gleichzeitig, erwartet 2", m)
	}
}

// Das Warten auf einen Platz endet mit der Frist des Abrufs, wie jeder andere Abruffehler:
// 503, auch wenn eine alte Version da ist.
func TestWaitingForLoadSlotEndsWithDeadline(t *testing.T) {
	f := setup(t)
	gw := &packageGateway{t: t, entered: make(chan struct{}, 1), release: make(chan struct{})}
	close(gw.release)
	f.h.client.Transport = gw
	for range maxLoads {
		f.h.loads <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	old := cached{files: map[string]asset{"index.html": {}}, status: 200, commit: strings.Repeat("a", 64)}
	if got := f.h.fetchPackage(ctx, "b", f.key, old); got.status != 503 || got.files != nil {
		t.Fatalf("Status %d, erwartet 503 ohne Inhalt", got.status)
	}
	if gw.most.Load() != 0 {
		t.Fatal("ohne Platz gelesen")
	}
	<-f.h.loads
	if got := f.h.fetchPackage(context.Background(), "b", f.key, old); got.status != 200 {
		t.Fatalf("Status %d nach frei gewordenem Platz", got.status)
	}
	if n := len(f.h.loads); n != maxLoads-1 {
		t.Fatalf("%d Plätze belegt, erwartet %d", n, maxLoads-1)
	}
}

type slotLog struct {
	slog.Handler
	h    *Host
	held int
}

func (l *slotLog) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == "app_package_rejected" {
		l.held = len(l.h.loads)
	}
	return l.Handler.Handle(ctx, r)
}

// Der Platz bleibt auch während der Prüfung belegt, dort liegt der Speicherbedarf.
func TestLoadSlotCoversVerification(t *testing.T) {
	f := setup(t)
	f.publish(t, fileSpec{"index.html", "x=" + openaiValue(), ""})
	l := &slotLog{Handler: slog.NewTextHandler(io.Discard, nil), h: f.h}
	f.h.c.Logger = slog.New(l)
	gw := httptest.NewServer(http.HandlerFunc(f.gateway))
	defer gw.Close()
	f.h.c.GatewayURL = gw.URL
	f.h.fetchPackage(context.Background(), "a", f.key, cached{})
	if l.held != 1 {
		t.Fatalf("%d Plätze während der Prüfung belegt, erwartet 1", l.held)
	}
}
