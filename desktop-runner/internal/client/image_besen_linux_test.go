package client

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func besenID(c string) string { return "sha256:" + strings.Repeat(c, 64) }

func TestImageBesen(t *testing.T) {
	for _, runtime := range []string{"docker", "podman"} {
		t.Run(runtime, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, runtime)
			t.Setenv("JNPT_TEST_IMAGE_LS_EXTRA", "")
			info := `{"SecurityOptions":[],"DockerRootDir":"/images"}`
			prefix := "sha256:"
			if runtime == "podman" {
				info = `{"host":{"security":{"rootless":true}},"store":{"graphRoot":"/images"}}`
				prefix = ""
			}
			// Lokale IDs und Registry-Digests sind absichtlich verschieden.
			var cases, ids strings.Builder
			for i, c := range []string{"a", "b", "c", "d", "e", "f"} {
				id := prefix + strings.Repeat(c, 64)
				fmt.Fprintln(&ids, id)
				fmt.Fprintf(&cases, `%s) echo '[{"Id":"%s","RepoDigests":["%s@%s","%s-extra@%s"],"RepoTags":["%s:kunde%d","%s-extra:x","%s/sub:y","%s:bad/tag","%s:<none>"]}]' ;;
`, id, id, sandboxRepository, besenID(fmt.Sprint(i)), sandboxRepository, besenID("9"), sandboxRepository, i, sandboxRepository, sandboxRepository, sandboxRepository, sandboxRepository)
			}
			script := `#!/bin/sh
echo "$@" >> "$0.log"
case "$*" in
"info --format {{json .}}") echo '` + info + `' ;;
"ps --all --quiet --filter label=ai.januaport.run") echo 111111111111; echo 222222222222 ;;
"container inspect --format {{.Image}} 111111111111") echo ` + prefix + besenID("d")[7:] + ` ;;
"container inspect --format {{.Image}} 222222222222") [ "$BROKEN" != yes ] || exit 1; echo ` + prefix + besenID("e")[7:] + ` ;;
"image ls --quiet --no-trunc") printf '%s%s\n' '` + ids.String() + `' "$JNPT_TEST_IMAGE_LS_EXTRA" ;;
"image inspect "*) case "$3" in
` + cases.String() + `*) exit 1 ;;
esac ;;
*) echo "$@" >> "$0.changes" ;;
esac
`
			if err := os.WriteFile(path, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			d := &DockerExecutor{CLI: ExecDocker{Path: path}}
			e := &Engine{Container: d, API: &API{}}
			m := Manifest{Contract: 7, Pins: []Pin{{Sandbox: &Sandbox{Image: besenID("1")}}, {Container: &Container{Image: "registry.example/other@" + besenID("2")}}}}
			addPin := func(version int, config string) Pin {
				t.Helper()
				b := sandboxTestImage{version: version, index: besenID("8"), config: config}.manifest(t)
				parsed, err := ParseManifest(b)
				if err != nil {
					t.Fatal(err)
				}
				return parsed.Pins[0]
			}
			m.Pins = append(m.Pins, addPin(7, besenID("a")))
			now := time.Unix(100000, 0)
			free, total := uint64(1<<30), uint64(20<<30)
			measured := false
			d.imageSpace = func(root string) (uint64, uint64, error) {
				// Gegenrichtung: Beide Startwege müssen schon vor der Pin-Prüfung
				// am belegten Laufplatz scheitern.
				if r := e.executeSandbox(t.Context(), Result{}, Pin{}, nil, 0, 0, time.Time{}); r.End != "interrupted" {
					t.Fatal("Sandbox während Besen", r.End)
				}
				if r := e.executeContainer(t.Context(), Result{}, Pin{}, nil, nil, time.Time{}, 0); r.End != "interrupted" {
					t.Fatal("Container während Besen", r.End)
				}
				if root != "/images" {
					t.Fatal(root)
				}
				measured = true
				return free, total, nil
			}
			sweep := func(want bool) {
				t.Helper()
				e.sweepImages(t.Context(), m, now)
				got, err := os.ReadFile(path + ".changes")
				if !want && os.IsNotExist(err) {
					return
				}
				expected := "image rm " + sandboxRepository + "@" + besenID("5") + "\nimage rm " + sandboxRepository + ":kunde5\n"
				if !want || string(got) != expected {
					log, _ := os.ReadFile(path + ".log")
					t.Fatalf("Löschen=%v, Änderungen %q, CLI %s", want, got, log)
				}
				if err := os.Remove(path + ".changes"); err != nil {
					t.Fatal(err)
				}
			}
			e.runMu.Lock()
			sweep(false)
			e.runMu.Unlock()
			if _, err := os.Stat(path + ".log"); !os.IsNotExist(err) {
				t.Fatal("Besen trotz Laufplatz")
			}
			sweep(false)
			if !measured {
				t.Fatal("Image-Bereich nicht gemessen")
			}
			now = now.Add(23 * time.Hour)
			e.noteImageUse(besenID("f"), now)
			now = now.Add(24*time.Hour - time.Second)
			sweep(false)
			now = now.Add(time.Second)
			sweep(true)
			e.noteImageUse(besenID("f"), now)
			free--
			total = 10 << 30
			t.Setenv("BROKEN", "yes")
			sweep(false)
			t.Setenv("BROKEN", "no")
			sweep(true)
			free, total = 2<<30, 41<<30
			sweep(true)
			// Ohne wirksame Config schützt der Index allein die lokale ID.
			m.Contract = 6
			m.Pins[2] = addPin(6, besenID("f"))
			m.Pins[2].Sandbox.Image = besenID("a")
			sweep(true)
			t.Run("UngueltigeInventarzeile", func(t *testing.T) {
				// D1: Die Kurz-ID folgt dem eben noch löschbaren Image. Auch
				// bei Plattennot müssen beide vorgemerkten Referenzen bleiben.
				t.Setenv("JNPT_TEST_IMAGE_LS_EXTRA", "0123456789ab")
				e.sweepImages(t.Context(), m, now)
				if got, err := os.ReadFile(path + ".changes"); !os.IsNotExist(err) {
					t.Fatalf("Änderungen trotz ungültiger image-ls-Zeile: %q (Lesefehler: %v)", got, err)
				}
			})
		})
	}
}
