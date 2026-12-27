package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// JanuaPort/januaport#2130 P6: Der Prozess endet mit Engine.Run. Ein Widerruf, den der Heartbeat bemerkt, muss den
// Zustandsordner deshalb gelöscht haben, bevor Run zurückkehrt.

type langsamerSchutz struct{ frist time.Duration }

func (langsamerSchutz) Setzen(string) error     { return nil }
func (l langsamerSchutz) Aufheben(string) error { time.Sleep(l.frist); return nil }

func TestWiderrufIstFertigBevorRunEndet(t *testing.T) {
	for name, syncAuch401 := range map[string]bool{"Abgleich hängt": false, "Abgleich zugleich abgewiesen": true} {
		t.Run(name, func(t *testing.T) {
			b := newSyncBed(t)
			heartbeat := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/heartbeat") {
					if !syncAuch401 {
						<-r.Context().Done()
						return
					}
					<-heartbeat
					time.Sleep(50 * time.Millisecond) // der Widerruf des Heartbeats läuft schon
				} else {
					defer close(heartbeat)
				}
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(401)
				_, _ = io.WriteString(w, `{"error":{"class":"revoked"}}`)
			}))
			t.Cleanup(srv.Close)
			api, err := NewAPI(Trust{URL: srv.URL}, "token", b.e.Revoke)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(api.Close)
			b.e.API, b.e.Log = api, &Logger{Root: b.st.Root}
			b.st.Envs = langsamerSchutz{400 * time.Millisecond}
			if err = b.st.Save("credential", b.e.Credential); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			if err = b.e.Run(ctx); !errors.Is(err, context.Canceled) && !errors.Is(err, ErrRevoked) {
				t.Fatal("Ende:", err)
			}
			if _, err = os.Lstat(b.st.Root); !errors.Is(err, os.ErrNotExist) {
				rest, _ := os.ReadDir(b.st.Root)
				t.Fatalf("Zustandsordner blieb nach dem Widerruf: %v", rest)
			}
		})
	}
}

// Der Läufer oder ein Virenscanner hält beim Widerruf kurz eine Datei offen; Windows verweigert dann das Löschen.
func TestWiderrufWartetAufKurzGehalteneDatei(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("nur Windows verweigert das Löschen offener Dateien")
	}
	st, err := OpenState(filepath.Join(t.TempDir(), "zustand"), testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Save("credential", Credential{DeviceID: "own"}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(st.Root, "runner.log"))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, func() { _ = f.Close() })
	if err = st.Revoke(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(st.Root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Zustandsordner blieb:", err)
	}
}
