package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// folders schreibt einen Baum, dessen n Einträge alle auf den Ordner sub zeigen.
func (r *testRepo) folders(sub string, n int) string {
	r.t.Helper()
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "040000 tree %s\td%05d\n", sub, i)
	}
	return r.gitIn([]byte(b.String()), "mktree")
}

func (r *testRepo) loadPinTree(pinTree string) error {
	r.t.Helper()
	root := r.gitIn(fmt.Appendf(nil, "040000 tree %s\ttool\n", pinTree), "mktree")
	commit := r.git("commit-tree", root, "-m", "c")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := Open(r.gitDir()).Load(ctx, commit, "tool")
	return err
}

// JanuaPort/januaport#2166: Grenzen für besuchte Ordner (4096) und Tiefe (64).
func TestLoadGrenzenFuerOrdnerzahlUndTiefe(t *testing.T) {
	r := newRepo(t, "sha1")
	leer := r.folders("", 0)
	kette := func(tiefe int) string {
		id := leer
		for range tiefe {
			id = r.folders(id, 1)
		}
		return id
	}
	// Acht Ebenen zu je zehn Ordnern.
	breit := leer
	for range 8 {
		breit = r.folders(breit, 10)
	}
	for _, c := range []struct {
		name string
		tree string
		ok   bool
	}{
		{"ordner_an_der_grenze", r.folders(leer, 4095), true},
		{"ordner_darueber", r.folders(leer, 4096), false},
		{"tiefe_an_der_grenze", kette(64), true},
		{"tiefe_darueber", kette(65), false},
		{"breit_und_verschachtelt", breit, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := r.loadPinTree(c.tree)
			if c.ok {
				if err != nil {
					t.Fatalf("an der Grenze: %v", err)
				}
				return
			}
			var inv *Invalid
			if !errors.As(err, &inv) || inv.Reason != contract.ReasonManifestInvalid || inv.Msg != "Pin-Ordner über den Grenzen v1" {
				t.Fatalf("Invalid über den Grenzen erwartet, err = %v", err)
			}
		})
	}
}
