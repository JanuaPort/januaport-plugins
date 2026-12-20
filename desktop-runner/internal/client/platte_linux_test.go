package client

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func platteExecutor(t *testing.T, podman bool, root string) *DockerExecutor {
	t.Helper()
	info := fmt.Sprintf(`{"SecurityOptions":["name=rootless"],"DockerRootDir":%q,"store":{"graphRoot":"/falsch"}}`, root)
	if podman {
		info = fmt.Sprintf(`{"host":{"security":{"rootless":true}},"store":{"graphRoot":%q},"DockerRootDir":"/falsch"}`, root)
	}
	path := filepath.Join(t.TempDir(), "runtime")
	if err := os.WriteFile(path, []byte(`#!/bin/sh
case "$*" in
"info --format {{json .}}") echo '`+info+`';;
"version --format {{json .Server}}"|"version --format {{json .Client}}") echo '{"ApiVersion":"1.41","Version":"4.9"}';;
*) exit 1;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	return &DockerExecutor{CLI: ExecDocker{Path: path}, LibsDir: "/libs-privat"}
}

const platteJa = `,"plattenstand":true`

func TestPlatteHeartbeat(t *testing.T) {
	for _, v := range []int{6, 7} {
		for _, podman := range []bool{false, true} {
			t.Run(fmt.Sprintf("v%d/Podman=%t", v, podman), func(t *testing.T) {
				a, ch := platteAPI(t, v, platteJa, "", platteJa, `,"plattenstand":false`, platteJa, `,"Plattenstand":true`, platteJa, `,"plattenstand":true,"plattenstand":false`)
				d := platteExecutor(t, podman, "/images-privat")
				d.blocked.Store(podman)
				messungen := 0
				d.imageSpace = func(path string) (uint64, uint64, error) {
					messungen++
					switch path {
					case "/images-privat":
						return 1<<53 - 1, 1<<53 - 1, nil
					case "/zustand-privat":
						return 0, 1<<53 - 1, nil
					case "/libs-privat":
						return 3, 8, nil
					default:
						t.Fatal(path)
						return 0, 0, nil
					}
				}
				a.ServerHeartbeat(DefaultLimits(), d, "/zustand-privat")
				alt := strings.Replace(platteAlt, "contract\":7", fmt.Sprintf("contract\":%d", v), 1)
				pruefePlatte(t, a, ch, "7", alt, false)
				if messungen != 0 {
					t.Fatal("Messung vor Opt-in")
				}
				sperre := "nein"
				if podman {
					sperre = "ja"
				}
				want := strings.TrimSuffix(alt, "}") + `,"plattenstand":{"platte":[{"bereich":"images","frei":9007199254740991,"gesamt":9007199254740991},{"bereich":"zustand","frei":0,"gesamt":9007199254740991},{"bereich":"libs","frei":3,"gesamt":8}],"belegt":9007199254740991,"gesperrt":"` + sperre + `"}}`
				for i := range 8 {
					_, err := a.Config(t.Context())
					if (err != nil) != (i == 5 || i == 7) {
						t.Fatalf("Config %d: %v", i, err)
					}
					if i%2 == 0 {
						pruefePlatte(t, a, ch, "7", want, true)
					} else {
						pruefePlatte(t, a, ch, "7", alt, false)
					}
				}
				if messungen != 12 {
					t.Fatal(messungen)
				}
			})
		}
	}
}

func TestPlatteGrenzen(t *testing.T) {
	a, ch := platteAPI(t, 7, platteJa)
	d := platteExecutor(t, false, "relativ")
	var frei, gesamt uint64
	d.imageSpace = func(path string) (uint64, uint64, error) {
		switch path {
		case "/libs-privat":
			return 1, 3, os.ErrPermission
		case "/zustand":
			return frei, gesamt, nil
		default:
			t.Fatal("unerlaubter Pfad", path)
			return 0, 0, nil
		}
	}
	a.ServerHeartbeat(DefaultLimits(), d, "/zustand")
	if _, err := a.Config(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, werte := range [][2]uint64{{0, 0}, {9, 8}, {1, 1 << 53}, {^uint64(0), 1}} {
		frei, gesamt = werte[0], werte[1]
		pruefePlatte(t, a, ch, "7", platteAlt, false)
	}
	frei, gesamt = 1, 3
	pruefePlatte(t, a, ch, "7", strings.TrimSuffix(platteAlt, "}")+`,"plattenstand":{"platte":[{"bereich":"zustand","frei":1,"gesamt":3}],"belegt":2,"gesperrt":"nein"}}`, true)
	version := strings.Repeat("x", 1024-len(platteAlt)+1)
	pruefePlatte(t, a, ch, version, strings.Replace(platteAlt, `"7"`, `"`+version+`"`, 1), false)
}

func TestPlatteStatfs(t *testing.T) {
	dir := t.TempDir()
	var ausgabe strings.Builder
	defer log.SetOutput(log.Writer())
	log.SetOutput(&ausgabe)
	a, ch := platteAPI(t, 7, platteJa)
	d := platteExecutor(t, true, dir)
	d.LibsDir = filepath.Join(dir, "fehlt")
	a.ServerHeartbeat(DefaultLimits(), d, dir)
	if _, err := a.Config(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Heartbeat(t.Context(), Heartbeat{7, true, "7", 42}); err != nil {
		t.Fatal(err)
	}
	got := <-ch
	if len(got.header) != 1 || !strings.Contains(got.body, `"bereich":"images"`) || strings.Count(got.body, `"bereich"`) != 2 || strings.Contains(got.body, `"bereich":"libs"`) || strings.Contains(got.body, dir) {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(dir, "runner.log")); !os.IsNotExist(err) || ausgabe.Len() != 0 {
		t.Fatal("Messung protokolliert", err, ausgabe.String())
	}
}
