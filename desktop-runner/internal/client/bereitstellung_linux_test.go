package client

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestBereitstellungImageID(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		ok       bool
	}{
		{"voll", probeImageID, true}, {"kalt", probeImageID, true}, {"fehlt", "", false}, {"Tag", "repo:latest", false}, {"Referenz", containerPin().Container.Image, false},
		{"Praefix", probeImageID[:19], false}, {"63", probeImageID[:70], false}, {"65", probeImageID + "a", false},
		{"Gross", strings.ToUpper(probeImageID), false}, {"keinHex", probeImageID[:70] + "x", false}, {"ohneAlgorithmus", probeImageID[7:], false},
		{"Zusatz", probeImageID + " tag", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "cli")
			p := containerPin()
			script := `#!/bin/sh
case "$1" in
info) echo '{"SecurityOptions":[]}' ;;
version) echo '{"ApiVersion":"1.41"}' ;;
image)
  echo "$@" >> "$0.inspect"
  if [ "$COLD" = yes ] && [ ! -f "$0.pull" ]; then exit 1; fi
  echo '` + tc.id + " [" + p.Container.Image + `]' ;;
pull) echo "$@" >> "$0.pull" ;;
run) cat >/dev/null; echo "$@" > "$0.run" ;;
esac
`
			t.Setenv("COLD", "no")
			if tc.name == "kalt" {
				t.Setenv("COLD", "yes")
			}
			if err := os.WriteFile(path, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			d := DockerExecutor{CLI: ExecDocker{Path: path}}
			_, err := d.Run(t.Context(), "probe", p, nil, nil, "")
			run, runErr := os.ReadFile(path + ".run")
			if (err == nil) != tc.ok || tc.ok && !strings.Contains(string(run), " /bin/sh "+probeImageID+" -c ") || !tc.ok && !os.IsNotExist(runErr) {
				t.Fatalf("ID %q: %v, run %s", tc.id, err, run)
			}
			want := "image inspect --format {{.Id}} {{.RepoDigests}} " + p.Container.Image + "\n"
			pull, pullErr := os.ReadFile(path + ".pull")
			if tc.name == "kalt" {
				want += want
				if string(pull) != "pull "+p.Container.Image+"\n" {
					t.Fatal(string(pull))
				}
			} else if !os.IsNotExist(pullErr) {
				t.Fatal("Pull trotz lokalem Image")
			}
			inspect, _ := os.ReadFile(path + ".inspect")
			if string(inspect) != want {
				t.Fatal(string(inspect))
			}
		})
	}
}

type bereitTransport func(*http.Request) (*http.Response, error)

func (f bereitTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBereitstellungVorStart(t *testing.T) {
	for _, mode := range []string{"lokal", "kalt", "Frist", "Entzug", "Aenderung", "Storno", "Signatur", "Kernfehler", "StartBy", "Pullfehler", "Digest", "Sequenz", "Planentzug", "Planeingabe", "Planoffline", "KurzID"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pub, key, _ := ed25519.GenerateKey(nil)
				p := containerPin()
				plan := Schedule{Name: "minute", Cron: "* * * * *", TZ: "UTC", Input: []byte("{}")}
				if strings.HasPrefix(mode, "Plan") {
					p.Schedules = []Schedule{plan}
				}
				m := Manifest{Contract: 7, DeviceID: "aaaaaaaaaaaaaaaa", Seq: 42, IssuedAt: time.Now().UTC().Format(time.RFC3339), GraceHours: 24, Pins: []Pin{p}}
				sign := func() SignedManifest {
					raw, _ := canonical(encode(m))
					return SignedManifest{raw, base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw))}
				}
				j := Job{JobID: probeID, Pin: p.Pin, Commit: p.Commit, Algo: p.Algo, ManifestSeq: 42, Input: []byte("{}"), StartBy: time.Now().Add(time.Minute).UTC().Format(time.RFC3339)}
				j.Limits.WallS = 1
				state, err := OpenState(t.TempDir(), testCipher{})
				if err != nil {
					t.Fatal(err)
				}
				api, err := NewAPI(Trust{URL: "http://127.0.0.1"}, "jnpt_synthetic", nil)
				if err != nil {
					t.Fatal(err)
				}
				if err = api.Server("rootless"); err != nil {
					t.Fatal(err)
				}
				d, f := fakeExecutor()
				e := Engine{State: state, API: api, Credential: Credential{DeviceID: m.DeviceID, Pubkey: pub}, Container: d}
				e.bundle.Manifest.Envelope = sign()
				var trace []string
				api.http.Transport = bereitTransport(func(r *http.Request) (*http.Response, error) {
					op := filepath.Base(r.URL.Path)
					trace = append(trace, op)
					w := httptest.NewRecorder()
					w.Header().Set("Cache-Control", "no-store")
					w.Header().Set("Content-Type", "application/json")
					switch op {
					case "heartbeat":
						if mode == "Kernfehler" || mode == "Planoffline" {
							w.WriteHeader(503)
							break
						}
						h := HeartbeatReply{Cancel: []string{}, ManifestSeqCurrent: 42}
						if mode == "Sequenz" {
							h.ManifestSeqCurrent = 43
						}
						if mode == "Storno" {
							h.Cancel = []string{probeID}
						}
						_, _ = w.Write(encode(h))
					case "manifest":
						env := sign()
						if mode == "Signatur" {
							env.Sig = "kaputt"
						}
						_, _ = w.Write(encode(env))
					case "start":
						_, _ = w.Write(encode(StartReply{"RUN_SECRET", "2099-01-01T00:00:00Z", "/api/device/v1/mcp"}))
					default:
						t.Error(op)
					}
					return w.Result(), nil
				})
				d.CLI = cliFunction(func(ctx context.Context, in io.Reader, a ...string) ([]byte, error) {
					if (a[0] == "image" || a[0] == "run") && e.runMu.TryLock() {
						e.runMu.Unlock()
						t.Fatal("Laufplatz frei bei", a[0])
					}
					switch a[0] {
					case "image":
						trace = append(trace, "image")
						if mode == "kalt" || mode == "Frist" || mode == "Pullfehler" {
							if !slices.Contains(trace, "pull") {
								return nil, ErrRuntime
							}
						}
						if mode == "KurzID" {
							return []byte(probeImageID[:19] + " [" + p.Container.Image + "]"), nil
						}
						if mode == "Entzug" || mode == "Planentzug" {
							m.Pins = []Pin{}
							m.Seq++
						}
						if mode == "Aenderung" {
							m.Pins[0].Container.Command = []string{"andere"}
							m.Seq++
						}
						if mode == "Digest" {
							f.digest = "falsch"
						}
						if mode == "StartBy" {
							<-time.After(time.Minute)
						}
					case "pull":
						trace = append(trace, "pull")
						if mode == "Pullfehler" {
							return nil, ErrRuntime
						}
						if mode == "Frist" {
							select {
							case <-ctx.Done():
							case <-time.After(901 * time.Second):
								t.Fatal("Frist fehlt")
							}
							return nil, ctx.Err()
						}
						<-time.After(3 * time.Second)
					case "run":
						trace = append(trace, "run")
					}
					return f.Call(ctx, in, a...)
				})
				if line := map[string]string{"Signatur": "Startprüfung Signatur oder Inhalt", "Sequenz": "Startprüfung Sequenz", "Entzug": "Startprüfung Pin", "Planentzug": "Startprüfung Pin", "Aenderung": "Startprüfung Pin", "Planeingabe": "Zeitplan Pin"}[mode]; line != "" {
					defer pruefeJournal(t, "Manifest: "+line)()
				}
				before := time.Now()
				if strings.HasPrefix(mode, "Plan") {
					if mode == "Planeingabe" {
						plan.Input = []byte(`{"falsch":true}`)
					}
					err = e.scheduled(t.Context(), p, plan, before.UTC().Truncate(time.Minute))
				} else {
					err = e.adhoc(t.Context(), j)
				}
				if err != nil {
					t.Fatal(err)
				}
				r := state.Journal().Results[0]
				if mode == "lokal" || mode == "kalt" {
					if e.imageUse[probeImageID] != time.Now() {
						t.Fatal("Container-Nutzung fehlt")
					}
					want := []string{"image", "heartbeat", "manifest", "start", "run"}
					if mode == "kalt" {
						want = append([]string{"image", "pull"}, want...)
					}
					if r.End != "ok" || !slices.Equal(trace, want) {
						t.Fatal(trace, r)
					}
				} else if slices.Contains(trace, "start") || slices.Contains(trace, "run") || r.End == "ok" {
					t.Fatal(trace, r)
				}
				if mode == "Frist" && (time.Since(before) != 900*time.Second || r.End != "refused" || !strings.Contains(r.Log, "900")) {
					t.Fatal(trace, r, time.Since(before))
				}
				if mode == "Planentzug" && !slices.Contains(trace, "manifest") {
					t.Fatal(trace, r)
				}
				if mode == "Digest" && slices.Contains(trace, "pull") {
					t.Fatal(trace)
				}
			})
		})
	}
}
