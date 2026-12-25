package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math"
	"path/filepath"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

// objectSource is owned by the consuming sink. Git's batch adapter remains
// unchanged; storage opens a newly authorized immutable graph per operation.
type objectSource interface {
	// get liefert Typ und Inhalt; ein Objekt über limit Byte ist ein Invalid.
	get(id string, limit int) (string, []byte, error)
	close()
}
type storageSource struct {
	root string
	pin  storagepins.Pin
	now  func() time.Time
}
type packageObjects map[string]gitobjects.Object

func (p packageObjects) get(id string, limit int) (string, []byte, error) {
	o, ok := p[id]
	if !ok {
		return "", nil, errMissing
	}
	if len(o.Data) > limit {
		return "", nil, overLimits()
	}
	return o.Type, o.Data, nil
}
func (packageObjects) close() {}

// packageSource ist ein geprüftes Paket im Speicher, ohne Journal und ohne Datei
// (Probelauf, #1839): Der Aufrufer hat gitobjects.Objects bereits bestanden.
type packageSource struct {
	objects      packageObjects
	commit, path string
	libsDir      string // zweiter erlaubter Pfad: der abgeleitete Paketordner (#2224)
}

// OpenPackage öffnet einen Store nur über ein bereits geprüftes Paket im RAM.
func OpenPackage(objects map[string]gitobjects.Object, commit, path string) *Store {
	return &Store{pkg: &packageSource{objects: objects, commit: commit, path: path}}
}

// WithLibsDir erlaubt einem Paket im RAM zusätzlich den Paketordner, den
// huelle.Open aus dem Manifest abgeleitet hat; leer ändert nichts.
func (s *Store) WithLibsDir(dir string) *Store {
	s.pkg.libsDir = dir
	return s
}

func OpenStorage(root string, pin storagepins.Pin, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{storage: &storageSource{root: root, pin: pin, now: now}}
}

func storageInvalid(reason string) error {
	return &Invalid{Reason: reason, Msg: "Speicherfreigabe ungültig"}
}

func (s *Store) storageApproval() (storagepins.Approval, error) {
	src := s.storage
	state, manifest, e := storagepins.ReadState(src.root)
	if e != nil || !state.Fresh(src.now()) || state.KeyFpr == "" {
		return storagepins.Approval{}, storageInvalid(contract.ReasonFetchFailed)
	}
	for _, failure := range state.Failed {
		if failure.Index == -1 || (failure.Index >= 0 && manifest.Pins[failure.Index].Name == src.pin.Name) {
			return storagepins.Approval{}, storageInvalid(contract.ReasonFetchFailed)
		}
	}
	for _, a := range state.Approved {
		if a.Name == src.pin.Name && a.Commit == src.pin.Commit && a.Path == src.pin.Path {
			return a, nil
		}
	}
	return storagepins.Approval{}, storageInvalid(contract.ReasonFetchFailed)
}

// storageObjects liest und prüft das freigegebene Bündel neu. libsDir ist der
// aus dem Manifest abgeleitete Paketordner; leer ohne Verweis.
func (s *Store) storageObjects() (source objectSource, libsDir string, err error) {
	fail := func(e error) (objectSource, string, error) { return nil, "", e }
	a, e := s.storageApproval()
	if e != nil {
		return fail(e)
	}
	b, e := storagepins.ReadFile(filepath.Join(s.storage.root, "inbox/pkg", a.Name+"-"+a.Commit+".pkg"), storagepins.MaxPackageBytes)
	if e != nil {
		return fail(storageInvalid(contract.ReasonFetchFailed))
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != a.PackageSHA256 {
		return fail(storageInvalid(contract.ReasonHashMismatch))
	}
	opened, e := huelle.Open(b, a.Name, a.Commit, a.Path)
	if e != nil {
		return fail(storageInvalid(contract.ReasonHashMismatch))
	}
	// A rename or expiration during reading must not authorize the old snapshot.
	current, e := s.storageApproval()
	if e != nil {
		return fail(e)
	}
	if current != a {
		return fail(storageInvalid(contract.ReasonFetchFailed))
	}
	return packageObjects(opened.Objects), opened.Dir, nil
}

// openObjects öffnet neben dem Pin-Pfad nur den abgeleiteten Paketpfad (#2224, A3).
func (s *Store) openObjects(ctx context.Context, commit, path string) (objectSource, error) {
	if s.pkg != nil {
		allowed := path == s.pkg.path || s.pkg.libsDir != "" && path == s.pkg.libsDir
		if commit != s.pkg.commit || !allowed || ctx.Err() != nil {
			return nil, storageInvalid(contract.ReasonFetchFailed)
		}
		return s.pkg.objects, nil
	}
	if s.storage == nil {
		return s.batch(ctx)
	}
	if commit != s.storage.pin.Commit || ctx.Err() != nil {
		return nil, storageInvalid(contract.ReasonFetchFailed)
	}
	b, libsDir, err := s.storageObjects()
	if err != nil {
		return nil, err
	}
	if path != s.storage.pin.Path && (libsDir == "" || path != libsDir) {
		b.close()
		return nil, storageInvalid(contract.ReasonFetchFailed)
	}
	return b, nil
}

// CheckStorage is used immediately before code handoff, including after
// waiting for a sandbox. It rereads approval, expiry and exact package hash.
func (s *Store) CheckStorage() error {
	b, _, e := s.storageObjects()
	if e == nil {
		b.close()
	}
	return e
}

func (s *Store) copyStorageBlob(ctx context.Context, id string, dst io.Writer, max int64) (int64, error) {
	b, e := s.openObjects(ctx, s.storage.pin.Commit, s.storage.pin.Path)
	if e != nil {
		return 0, e
	}
	defer b.close()
	// Die Grenze des Aufrufers prüft die Zeile darunter mit ihrem eigenen Grund.
	typ, data, e := b.get(id, math.MaxInt)
	if e != nil || typ != "blob" {
		return 0, storageInvalid(contract.ReasonHashMismatch)
	}
	if int64(len(data)) > max {
		return 0, storageInvalid(contract.ReasonLibsTooLarge)
	}
	if objectID(typ, data, 32) != id {
		return 0, storageInvalid(contract.ReasonHashMismatch)
	}
	if _, e = s.storageApproval(); e != nil {
		return 0, e
	}
	n, e := dst.Write(data)
	return int64(n), e
}
