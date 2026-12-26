package store

import (
	"context"
	"errors"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/manifest"
)

// LibsPackage ist der Inhalt eines Bibliothekspakets (#2224): Lock, Wheels
// und die Baum-ID des Paketordners.
type LibsPackage struct {
	Lock   []byte
	Wheels []WheelRef
	TreeID string
}

// LoadLibsPackage liest den Paketordner dir aus commit; jedes Objekt ist
// nachgerechnet. Er enthält nur requirements.lock und wheels/*.whl, alles
// andere ist ein Fehler. Ein fehlender Ordner ist libs_invalid.
func (s *Store) LoadLibsPackage(ctx context.Context, commit, dir string) (LibsPackage, error) {
	fail := func(err error) (LibsPackage, error) { return LibsPackage{}, err }
	b, w, treeID, err := s.openPin(ctx, commit, dir)
	if err != nil {
		var inv *Invalid
		if errors.As(err, &inv) && inv.Reason == contract.ReasonBadPath {
			err = &Invalid{Reason: contract.ReasonLibsInvalid, Msg: "Paketordner fehlt"}
		}
		return fail(err)
	}
	defer b.close()
	data, err := w.read(treeID, "tree", MaxListingBytes)
	if err != nil {
		return fail(err)
	}
	entries, err := parseTree(data, w.hashLen)
	if err != nil {
		return fail(err)
	}
	p := LibsPackage{TreeID: treeID}
	locked := false
	for _, e := range entries {
		file := e.mode == "100644" || e.mode == "100755"
		switch {
		case e.mode == "120000":
			return fail(&Invalid{Reason: contract.ReasonSymlink, Msg: "Symlink im Paket"})
		case e.mode == "160000":
			return fail(&Invalid{Reason: contract.ReasonGitlink, Msg: "Gitlink im Paket"})
		case e.name == manifest.RequirementsFile && file:
			if p.Lock, err = w.read(e.id, "blob", maxObjectBytes); err != nil {
				return fail(err)
			}
			locked = true
		case e.name == wheelsDir && e.mode == "40000":
			if p.Wheels, err = w.wheels(e.id); err != nil {
				return fail(err)
			}
		default:
			return fail(&Invalid{Reason: contract.ReasonLibsInvalid, Msg: "Paketordner enthält mehr als Lock und Wheels"})
		}
	}
	if !locked {
		return fail(&Invalid{Reason: contract.ReasonLibsInvalid, Msg: "Paket ohne Lock"})
	}
	return p, nil
}
