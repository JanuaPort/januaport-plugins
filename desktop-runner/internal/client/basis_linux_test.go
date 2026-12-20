package client

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestBasisLaden(t *testing.T) {
	const ref = "ghcr.io/januaport/script-runner:1.2.3"
	index := "sha256:" + strings.Repeat("a", 64)
	config := "sha256:" + strings.Repeat("b", 64)
	for _, name := range []string{"DockerBestand", "PodmanBestand", "DockerRuecknahme", "PodmanRuecknahme", "BestandUnklar", "BestandKurz", "Unveraendert", "Abbruch", "Index", "Config", "Podman", "Tausch", "KopieEntlinkt", "Hash", "Fremdtag", "Zweittag", "OCI", "OCIRef", "Legacy", "Doppelmanifest", "Doppeltag", "KurzIndex", "KurzConfig", "Version", "Pfad", "Link", "SymlinkImBlob", "Anhang", "Kurz", "FalscheID", "InspectFehler", "LoadFehler"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("BASIS_DIR", dir)
			t.Setenv("FALL", name)
			id := index
			switch name {
			case "Config":
				id = config
			case "Podman":
				id = config[7:]
			case "Kurz":
				id = index[:19]
			case "FalscheID":
				id = index[:70] + "c"
			}
			alt := ""
			fremd := "sha256:" + strings.Repeat("c", 64)
			if strings.HasSuffix(name, "Bestand") || strings.HasSuffix(name, "Ruecknahme") {
				alt = index
				if strings.HasPrefix(name, "Podman") {
					alt = config[7:]
				}
				if strings.HasSuffix(name, "Ruecknahme") {
					alt = strings.Repeat("d", 64)
					if strings.HasPrefix(name, "Docker") {
						alt = "sha256:" + alt
					}
				}
				id = fremd
				if strings.HasPrefix(name, "Podman") {
					id = id[7:]
				}
			}
			switch name {
			case "BestandKurz":
				alt = index[:19]
			case "Unveraendert":
				alt = fremd
				id = alt
			case "Abbruch":
				alt = fremd
			}
			t.Setenv("IMAGE_ID", id)
			write := func(file string, b []byte) {
				t.Helper()
				if err := os.WriteFile(dir+"/"+file, b, 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("tag", []byte(alt))
			t.Setenv("BASIS_ALT", alt)
			t.Setenv("BASIS_REF", sandboxRepository+"@"+index)
			write("cli", []byte(`#!/bin/sh
set -eu
cd "$BASIS_DIR"
echo "$*" >> calls
case "$1" in
 info)
   if [ "$FALL" = Tausch ]; then mv ersatz archiv; fi
   if [ "${FALL#Podman}" != "$FALL" ]; then echo '{"host":{"security":{"rootless":true}}}'; else echo '{"SecurityOptions":[]}'; fi ;;
 version) echo '{"Version":"4.9","ApiVersion":"1.45"}' ;;
 load)
   if [ "$FALL" = KopieEntlinkt ]; then ls -1A > bestand; fi
   cat > stdin
   printf %s "$IMAGE_ID" > tag
   [ "$FALL" != LoadFehler ] && [ "$FALL" != Abbruch ] ;;
 image) case "$2" in
   ls) [ "$5" = "ghcr.io/januaport/script-runner:1.2.3" ]; [ "$FALL" != BestandUnklar ]; cat tag ;;
   inspect)
     [ "$FALL" != InspectFehler ]
     if [ "$5" = "$BASIS_REF" ]; then
       if [ "$(cat tag)" = "$BASIS_ALT" ]; then
         echo "$BASIS_ALT [$BASIS_REF]"
       elif [ "$FALL" = PodmanBestand ]; then
         echo "$BASIS_ALT []"
       else
         echo "No such image" >&2
         exit 1
       fi
     else
       cat tag
     fi ;;
   rm) : > tag ;;
   *) exit 1 ;;
 esac ;;
 tag) case "$FALL" in
   Podman*) printf %s "${2#sha256:}" > tag ;;
   *) printf %s "$2" > tag ;;
 esac ;;
 *) exit 1 ;;
esac
`))
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			tw := tar.NewWriter(gz)
			add := func(path, s string) {
				t.Helper()
				if err := tw.WriteHeader(&tar.Header{Name: path, Size: int64(len(s)), Mode: 0600}); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write([]byte(s)); err != nil {
					t.Fatal(err)
				}
			}
			tags := `"` + ref + `"`
			if name == "Fremdtag" {
				tags = `"` + sandboxRepository + `-evil:1.2.3"`
			}
			if name == "Zweittag" {
				tags += `,"evil:latest"`
			}
			if name == "Version" {
				tags = `"` + sandboxRepository + `:latest"`
			}
			manifest := `[{"RepoTags":[` + tags + `]}]`
			if name == "Doppeltag" {
				manifest = `[{"RepoTags":["fremd:x"],"RepoTags":[` + tags + `]}]`
			}
			if name == "Pfad" {
				add("dir/../manifest.json", manifest)
			}
			if name == "Link" {
				if err := tw.WriteHeader(&tar.Header{Name: "repositories", Typeflag: tar.TypeSymlink, Linkname: "manifest.json"}); err != nil {
					t.Fatal(err)
				}
			}
			if name == "SymlinkImBlob" {
				// Außerhalb der Metadateien greift allein die Typprüfung.
				if err := tw.WriteHeader(&tar.Header{Name: "blobs/x", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}); err != nil {
					t.Fatal(err)
				}
			}
			add("manifest.json", manifest)
			if name == "Doppelmanifest" {
				add("manifest.json", manifest)
			}
			if name == "Legacy" {
				add("repositories", `{"evil":{"latest":"x"}}`)
			}
			oci := ref
			if name == "OCI" {
				oci = "evil:latest"
			}
			ociRef := "1.2.3"
			if name == "Version" {
				oci = sandboxRepository + ":latest"
				ociRef = "latest"
			}
			if name == "OCIRef" {
				ociRef = "evil:latest"
			}
			add("index.json", `{"manifests":[{"annotations":{"io.containerd.image.name":"`+oci+`","org.opencontainers.image.ref.name":"`+ociRef+`"}}]}`)
			if tw.Close() != nil || gz.Close() != nil {
				t.Fatal("Archiv")
			}
			if name == "Anhang" {
				buf.Write(buf.Bytes())
			}
			write("archiv", buf.Bytes())
			write("ersatz", []byte("fremd"))
			hash := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
			if name == "Hash" {
				hash = strings.Repeat("0", 64)
			}
			i, c, v := index, config, "1.2.3"
			switch name {
			case "KurzIndex":
				i = i[:19]
			case "KurzConfig":
				c = c[:19]
			case "Version":
				v = "latest"
			}
			write("basis", fmt.Appendf(nil, `{"index":%q,"config":%q,"tar_sha256":%q,"script_runner_version":%q,"erstellt":"2026-12-20T00:00:00Z"}`, i, c, hash, v))
			d := DockerExecutor{CLI: ExecDocker{Path: dir + "/cli"}}
			geladen, err := d.LoadBasis(t.Context(), dir, dir+"/archiv", dir+"/basis")
			if geladen != (err == nil && !strings.HasSuffix(name, "Bestand")) {
				t.Fatalf("geladen=%v, Fehler=%v", geladen, err)
			}
			calls, _ := os.ReadFile(dir + "/calls")
			stdin, _ := os.ReadFile(dir + "/stdin")
			want := "load\nimage inspect --format {{.Id}} " + ref + "\n"
			switch name {
			case "Hash", "Fremdtag", "Zweittag", "OCI", "OCIRef", "Legacy", "Doppelmanifest", "Doppeltag", "KurzIndex", "KurzConfig", "Version", "Pfad", "Link", "SymlinkImBlob", "Anhang":
				if err == nil || bytes.Contains(calls, []byte("load")) {
					t.Fatalf("nicht vor load abgewiesen: %v %s", err, calls)
				}
				return
			case "Abbruch", "Unveraendert":
				tag, readErr := os.ReadFile(dir + "/tag")
				if readErr != nil || string(tag) != alt || err == nil {
					t.Fatalf("Alter Tag: %q, Fehler %v, %s", tag, err, calls)
				}
				if name == "Abbruch" {
					want = "load\ntag " + alt + " " + ref + "\n"
				}
			case "BestandKurz", "BestandUnklar":
				if err != ErrRuntime || bytes.Contains(calls, []byte("load")) {
					t.Fatalf("Unklarer Bestand: %v %s", err, calls)
				}
				return
			case "DockerBestand", "PodmanBestand", "DockerRuecknahme", "PodmanRuecknahme":
				if strings.HasSuffix(name, "Bestand") {
					// Die echte Startprüfung muss die Basis weiter über den Index finden.
					image, lookupErr := d.prepareImage(t.Context(), sandboxRepository+"@"+index, name == "PodmanBestand")
					if lookupErr != nil || image.id != "sha256:"+strings.TrimPrefix(alt, "sha256:") {
						t.Fatalf("Digest nicht mehr auflösbar: %v, ID %q", lookupErr, image.id)
					}
				}
				tag, readErr := os.ReadFile(dir + "/tag")
				if readErr != nil || strings.TrimPrefix(string(tag), "sha256:") != strings.TrimPrefix(alt, "sha256:") {
					t.Fatalf("Basis nicht mehr auflösbar: %q %s", tag, calls)
				}
				if strings.HasSuffix(name, "Bestand") {
					if err != nil || bytes.Contains(calls, []byte("load")) {
						t.Fatalf("Erneut geladen: %v %s", err, calls)
					}
					return
				}
				if err != ErrHash {
					t.Fatalf("Fremde ID: %v", err)
				}
				want += "image rm " + fremd + "\ntag sha256:" + strings.TrimPrefix(alt, "sha256:") + " " + ref + "\n"
			case "Kurz", "FalscheID", "InspectFehler":
				if err == nil {
					t.Fatal("ID akzeptiert")
				}
				if name == "FalscheID" {
					want += "image rm " + id + "\n"
				}
			case "LoadFehler":
				if err == nil {
					t.Fatal("Ladefehler ignoriert")
				}
				want = "load\n"
			default:
				if err != nil {
					t.Fatal(err)
				}
			}
			if !strings.HasSuffix(string(calls), want) || !bytes.Equal(stdin, buf.Bytes()) {
				t.Fatalf("argv oder stdin: %s (%d Bytes)", calls, len(stdin))
			}
			if name == "KopieEntlinkt" {
				bestand, err := os.ReadFile(dir + "/bestand")
				if err != nil {
					t.Fatal(err)
				}
				for _, datei := range strings.Split(string(bestand), "\n") {
					if strings.HasPrefix(datei, "basis-") {
						t.Fatalf("Private Kopie während load noch im Zustandsverzeichnis: %s", datei)
					}
				}
			}
			if name == "Tausch" {
				b, _ := os.ReadFile(dir + "/archiv")
				if string(b) != "fremd" {
					t.Fatal("kein Austausch")
				}
			}
		})
	}
}
