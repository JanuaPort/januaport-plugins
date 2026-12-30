package apphost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func logoutRequest(ctx context.Context) *http.Request {
	r := httptest.NewRequest("POST", "http://a.apps.example.test/_jnpt/logout", nil).WithContext(ctx)
	r.Header = proxyHeaders()
	return r
}

// JanuaPort/januaport#2307: Wer den Tab gleich nach dem Klick schließt, ist trotzdem am Kern abgemeldet.
func TestLogoutRevokeSurvivesBrowserDisconnectAtHTTP(t *testing.T) {
	f := setup(t)
	entered, release := make(chan string, 1), make(chan struct{})
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		entered <- body["revoke"]
		select {
		case <-release:
			w.WriteHeader(204)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(gw.Close)
	f.h.c.GatewayURL = gw.URL
	gone, result := make(chan struct{}), make(chan int, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		go func() {
			<-r.Context().Done()
			close(gone)
		}()
		w := httptest.NewRecorder()
		f.h.Handler().ServeHTTP(w, r)
		result <- w.Code
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	browserCtx, closeTab := context.WithCancel(ctx)
	defer closeTab()
	go func() {
		r, err := http.NewRequestWithContext(browserCtx, "POST", srv.URL+"/_jnpt/logout", nil)
		if err != nil {
			return
		}
		r.Host = "a.apps.example.test"
		r.Header = proxyHeaders()
		if resp, err := http.DefaultClient.Do(r); err == nil {
			_ = resp.Body.Close()
		}
	}()
	select {
	case token := <-entered:
		if token != credential("app") {
			t.Fatal("revoke contract")
		}
	case <-ctx.Done():
		t.Fatal("revoke never reached the core")
	}
	closeTab()
	select {
	case <-gone:
	case <-ctx.Done():
		t.Fatal("disconnect not observed")
	}
	// Ein am Browser hängender Widerruf endet hier mit 502, bevor der Kern antwortet.
	select {
	case code := <-result:
		t.Fatalf("revoke aborted with the browser: status=%d", code)
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	select {
	case code := <-result:
		if code != 204 {
			t.Fatalf("revoke not completed: status=%d", code)
		}
	case <-ctx.Done():
		t.Fatal("logout did not finish")
	}
}

func TestLogoutRevokeIsSentAfterEarlyDisconnect(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	f.h.Handler().ServeHTTP(w, logoutRequest(ctx))
	if w.Code != 204 || len(f.exchanges) != 1 || f.exchanges[0]["revoke"] != credential("app") {
		t.Fatalf("revoke lost: status=%d exchanges=%d", w.Code, len(f.exchanges))
	}
}

func TestLogoutRevokeOwnDeadlineAtHTTP(t *testing.T) {
	f := setup(t)
	release := make(chan struct{})
	gw := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(gw.Close)
	defer close(release)
	f.h.c.GatewayURL = gw.URL
	// Ohne die Fristen des Clients muss der Widerruf seine eigene haben.
	f.h.client.Timeout = 0
	f.h.client.Transport.(*http.Transport).ResponseHeaderTimeout = 0
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	w := httptest.NewRecorder()
	start := time.Now()
	f.h.Handler().ServeHTTP(w, logoutRequest(ctx))
	elapsed := time.Since(start)
	if w.Code != 502 || elapsed < 9*time.Second || elapsed > 13*time.Second {
		t.Fatalf("own 10-second deadline: status=%d elapsed=%v", w.Code, elapsed)
	}
	assertDeleted(t, w.Result(), "__Host-jnpt_app")
}
