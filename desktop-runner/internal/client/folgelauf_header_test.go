package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
)

// TestFolgelaufHeaderAufJedemGeraeteRequest: Der Kern meldet die Fähigkeit nur, wenn der Läufer sie mit dem Header
// anfragt (#1649, Regression 0.113.0: alte 0.5.x verwarfen das unbekannte Config-Feld). Der Windows-Läufer sendet den
// Header deshalb auf jedem Request, genau einmal; der Server-Läufer (Verträge 6 und 7) nie.
func TestFolgelaufHeaderAufJedemGeraeteRequest(t *testing.T) {
	for _, server := range []bool{false, true} {
		t.Run(fmt.Sprint("server=", server), func(t *testing.T) {
			gesehen := map[string][]string{}
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
				gesehen[r.URL.Path] = r.Header.Values(FolgelaufHeader)
				switch r.URL.Path {
				case "/api/device/v1/jobs/claim":
					w.WriteHeader(204)
				default:
					io.WriteString(w, `{}`)
				}
			})
			if server {
				if err := a.Server("rootless"); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			a.Config(ctx)
			a.Claim(ctx)
			if !server {
				a.ClaimFolgelauf(ctx, ClaimFolgelauf{App: "demo", Pin: "demo", Seit: "2026-12-04T00:00:00Z"})
			}
			a.Manifest(ctx)
			for _, pfad := range []string{"/api/device/v1/config", "/api/device/v1/jobs/claim", "/api/device/v1/manifest"} {
				werte, ok := gesehen[pfad]
				if !ok {
					t.Fatal("kein Request auf", pfad)
				}
				if server && len(werte) != 0 {
					t.Error("Server-Läufer sendet den Folgelauf-Header", pfad, werte)
				}
				if !server && (len(werte) != 1 || werte[0] != "1") {
					t.Error("Windows-Läufer ohne genau einen Folgelauf-Header", pfad, werte)
				}
			}
		})
	}
}

func TestFolgelaufHeaderName(t *testing.T) {
	if FolgelaufHeader != "X-Jnpt-Desktop-Folgelauf" {
		t.Fatal("Headername ist Vertrag mit dem Kern 0.113.1:", FolgelaufHeader)
	}
}
