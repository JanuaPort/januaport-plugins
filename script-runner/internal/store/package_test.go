package store

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
)

// Probelauf (#1839): Ein bereits geprüftes Paket im RAM ist eine vollwertige
// Quelle der Senke — ohne Datei, ohne Journal, ohne Git.
func goldenPackage(t *testing.T) ([]byte, string, string) {
	t.Helper()
	b, e := os.ReadFile("../../contract/golden/storage/valid.gitobjects")
	if e != nil {
		t.Fatal(e)
	}
	var h struct{ Commit, Path string }
	if e = json.Unmarshal(b[4:4+binary.BigEndian.Uint32(b)], &h); e != nil {
		t.Fatal(e)
	}
	return b, h.Commit, h.Path
}

func TestOpenPackageLoadsTheCheckedGraphOnly(t *testing.T) {
	b, commit, path := goldenPackage(t)
	objects, e := gitobjects.Objects(b, commit, path)
	if e != nil {
		t.Fatal(e)
	}
	s := OpenPackage(objects, commit, path)
	for name, load := range map[string]func(context.Context, string, string) (Tree, error){"Load": s.Load, "LoadSkippingWheels": s.LoadSkippingWheels} {
		tree, e := load(context.Background(), commit, path)
		if e != nil || len(tree.Files) == 0 {
			t.Fatalf("%s: %v (%d files)", name, e, len(tree.Files))
		}
		for _, f := range tree.Files {
			if f.BlobID == "" || ObjectID("blob", f.Data, 32) != f.BlobID {
				t.Fatalf("%s: blob %s not recomputed", name, f.Path)
			}
		}
	}
}

func TestOpenPackageRefusesOtherCommitPathAndCancelledContext(t *testing.T) {
	b, commit, path := goldenPackage(t)
	objects, e := gitobjects.Objects(b, commit, path)
	if e != nil {
		t.Fatal(e)
	}
	s := OpenPackage(objects, commit, path)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, tc := range map[string]struct {
		ctx          context.Context
		commit, path string
	}{
		"other_commit": {context.Background(), strings.Repeat("0", 64), path},
		"other_path":   {context.Background(), commit, "scripts/other"},
		"cancelled":    {cancelled, commit, path},
	} {
		_, e := s.Load(tc.ctx, tc.commit, tc.path)
		var inv *Invalid
		if e == nil || !asInvalid(e, &inv) || inv.Reason != contract.ReasonFetchFailed {
			t.Errorf("%s: %v", name, e)
		}
	}
}

func asInvalid(e error, out **Invalid) bool {
	i, ok := e.(*Invalid)
	*out = i
	return ok
}
