package store

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
)

// wide schreibt einen Baum mit n Dateieinträgen zum Blob blob (je 35 Byte in
// der Ordnerliste) und den Zeilen extra.
func (r *testRepo) wide(blob string, n int, extra ...string) string {
	r.t.Helper()
	var b strings.Builder
	for _, line := range extra {
		b.WriteString(line + "\n")
	}
	for i := range n {
		fmt.Fprintf(&b, "100644 blob %s\tz%06d\n", blob, i)
	}
	return r.gitIn([]byte(b.String()), "mktree")
}

// deepLists verschachtelt fünf Ordnerlisten zu je 1,4 MB. Ganz unten liegt ein
// Symlink: Wer bis dorthin liest, meldet den Symlink statt der Grenze.
func (r *testRepo) deepLists(blob string) string {
	r.t.Helper()
	id := r.wide(blob, 0, "120000 blob "+blob+"\tlink")
	for range 5 {
		id = r.wide(blob, 40_000, "040000 tree "+id+"\ta")
	}
	return id
}

// commitRoot hängt pin unter name in ein Wurzelverzeichnis mit n weiteren Einträgen.
func (r *testRepo) commitRoot(blob, name, pin string, n int) string {
	r.t.Helper()
	return r.git("commit-tree", r.wide(blob, n, "040000 tree "+pin+"\t"+name), "-m", "c")
}

// longNames ist ein Pin-Ordner mit 900 Dateien und langen Namen (rund 0,2 MB Liste).
func (r *testRepo) longNames(blob string) string {
	r.t.Helper()
	var b strings.Builder
	for i := range 900 {
		fmt.Fprintf(&b, "100644 blob %s\t%s%04d\n", blob, strings.Repeat("n", 200), i)
	}
	return r.gitIn([]byte(b.String()), "mktree")
}

func listingContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func wantListingLimit(t *testing.T, err error) {
	t.Helper()
	var inv *Invalid
	if !errors.As(err, &inv) || inv.Reason != contract.ReasonManifestInvalid {
		t.Fatalf("Grenze für Ordnerlisten erwartet, err = %v", err)
	}
}

// JanuaPort/januaport#2166: Die Ordnerlisten eines Pin-Ordners zählen zusammen.
func TestLoadGrenzenFuerOrdnerlisten(t *testing.T) {
	r := newRepo(t, "sha1")
	blob := r.gitIn(nil, "hash-object", "-w", "--stdin")

	t.Run("zusammen_darueber", func(t *testing.T) {
		commit := r.commitRoot(blob, "tool", r.deepLists(blob), 0)
		_, err := Open(r.gitDir()).Load(listingContext(t), commit, "tool")
		wantListingLimit(t, err)
	})
	// Die Listen auf dem Weg zum Pin-Ordner zählen nicht zu seinen: Ein großes
	// Wurzelverzeichnis (rund 4 MB) sperrt keinen Pin.
	t.Run("grosses_wurzelverzeichnis", func(t *testing.T) {
		commit := r.commitRoot(blob, "tool", r.longNames(blob), 116_000)
		tree, err := Open(r.gitDir()).Load(listingContext(t), commit, "tool")
		if err != nil || len(tree.Files) != 900 {
			t.Fatalf("%d Dateien, %v", len(tree.Files), err)
		}
		if _, err := Open(r.gitDir()).ListWheels(listingContext(t), commit, "tool"); err != nil {
			t.Fatal(err)
		}
	})
}

// Dieselbe Grenze gilt für Pakete im Speicher (Speicher-Pins und Probelauf).
func TestLoadGrenzenFuerOrdnerlistenImPaket(t *testing.T) {
	objects := map[string]gitobjects.Object{}
	add := func(typ string, data []byte) string {
		id := ObjectID(typ, data, 20)
		objects[id] = gitobjects.Object{Type: typ, Data: data}
		return id
	}
	entry := func(b *strings.Builder, mode, name, id string) {
		raw, err := hex.DecodeString(id)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(mode + " " + name + "\x00" + string(raw))
	}
	blob := add("blob", nil)
	var bottom strings.Builder
	entry(&bottom, "120000", "link", blob)
	id := add("tree", []byte(bottom.String()))
	for range 5 {
		var b strings.Builder
		entry(&b, "40000", "a", id)
		for i := range 40_000 {
			entry(&b, "100644", fmt.Sprintf("z%06d", i), blob)
		}
		id = add("tree", []byte(b.String()))
	}
	var root strings.Builder
	entry(&root, "40000", "tool", id)
	commit := add("commit", []byte("tree "+add("tree", []byte(root.String()))+"\n"))
	_, err := OpenPackage(objects, commit, "tool").Load(listingContext(t), commit, "tool")
	wantListingLimit(t, err)
}

func TestDesktopPackageGrenzenFuerOrdnerlisten(t *testing.T) {
	r := newRepo(t, "sha1")
	blob := r.gitIn(nil, "hash-object", "-w", "--stdin")
	leer := r.wide(blob, 1)
	for _, c := range []struct {
		name   string
		commit string
		ok     bool
	}{
		{"zusammen_darueber", r.commitRoot(blob, "desk", r.deepLists(blob), 0), false},
		{"eine_liste_darueber", r.commitRoot(blob, "desk", leer, 130_000), false},
		{"grosses_wurzelverzeichnis", r.commitRoot(blob, "desk", r.longNames(blob), 116_000), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := Open(r.gitDir()).DesktopPackage(listingContext(t), c.commit, "desk", "sha1")
			if c.ok {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, ErrDesktopTooLarge) {
				t.Fatalf("Grenze für Ordnerlisten erwartet, err = %v", err)
			}
		})
	}
}
