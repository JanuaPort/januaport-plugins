package mediator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"github.com/januaport/januaport-plugins/laufkern/libs"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/manifest"
	"github.com/januaport/januaport-plugins/script-runner/internal/pins"
	"github.com/januaport/januaport-plugins/script-runner/internal/store"
)

// packageFolder prüft den Skriptordner neben einem Verweis und liest den
// Paketordner desselben Commits (#2224). Ein eigenes Lock oder wheels/ daneben
// ist ein Fehler, und der Paketordner darf nie im Skriptbaum liegen.
func packageFolder(ctx context.Context, source *store.Store, commit, pinPath string, tree store.Tree, ref manifest.PackageRef) (store.LibsPackage, error) {
	if overlaps(pinPath, ref.Dir) || tree.HasWheelsDir || tree.File(manifest.RequirementsFile) != nil || tree.File("wheels") != nil {
		return store.LibsPackage{}, &store.Invalid{Reason: contract.ReasonLibsInvalid, Msg: "Skriptordner und Paketordner vermischt"}
	}
	return source.LoadLibsPackage(ctx, commit, ref.Dir)
}

func overlaps(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func lockSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// libsVerdict bewertet einen Pin mit `requirements` (#1041): Lock und
// Wheel-Namen werden sofort geprüft (Format, Plattform, 1:1), die Wheels
// selbst holt und entpackt der Manager asynchron. Bis libs/<lockhash> fertig
// ist, bleibt der Pin pending; jede Abweichung ist ein endgültiger
// invalid-Grund, nie ein Werkzeug.
func (m *Mediator) libsVerdict(ctx context.Context, p pins.Pin, tree store.Tree, man manifest.Manifest, manifestSHA string, source *store.Store) verdict {
	base := verdict{manifest: &man, manifestSHA: manifestSHA, verified: true}
	fail := func(reason string) verdict {
		return verdict{state: contract.StateInvalid, reason: reason, verified: true, pkg: base.pkg}
	}
	if m.libs == nil {
		return fail(contract.ReasonLibsInvalid)
	}
	var lockData []byte
	var refs []store.WheelRef
	var err error
	ref, shared := man.Package()
	if shared {
		var pkg store.LibsPackage
		pkg, err = packageFolder(ctx, source, p.Commit, p.Path, tree, ref)
		lockData, refs, base.pkgTree = pkg.Lock, pkg.Wheels, pkg.TreeID
	} else {
		lock := tree.File(manifest.RequirementsFile)
		if lock == nil {
			return fail(contract.ReasonLibsInvalid)
		}
		lockData = lock.Data
		refs, err = source.ListWheels(ctx, p.Commit, p.Path)
	}
	if err != nil {
		if v := invalidVerdict(err); v.state == contract.StateInvalid {
			return fail(v.reason)
		}
		// Ohne gelesenes Lock des Pakets ist libs unbekannt: nicht aufräumen.
		base.state, base.transient, base.verified = contract.StatePending, true, !shared
		return base
	}
	if shared {
		base.pkg = &contract.PinPackage{Name: ref.Name, Number: ref.Number, LockSHA256: lockSHA256(lockData)}
	}
	names := make([]string, 0, len(refs))
	blobs := make(map[string]string, len(refs))
	for _, r := range refs {
		names = append(names, r.Name)
		blobs[r.Name] = r.BlobID
	}
	plan, err := libs.NewPlan(lockData, names)
	if err != nil {
		return fail(libsReason(err))
	}
	base.libs = plan.Lock.Hash
	switch st := m.libs.Ensure(plan, storeSource{s: source, blobs: blobs}); st.Status {
	case libs.StatusReady:
		base.state = contract.StateReady
	case libs.StatusFailed:
		if st.Retry {
			base.state, base.transient = contract.StatePending, true
		} else {
			v := fail(st.Reason)
			v.libs = base.libs
			return v
		}
	default:
		base.state, base.transient = contract.StatePending, true
	}
	return base
}

func libsReason(err error) string {
	var le *libs.Error
	if errors.As(err, &le) {
		return le.Reason
	}
	return contract.ReasonLibsInvalid
}

// libsStillReady: ein gecachtes ready mit Bibliotheken gilt nur, solange das
// Verzeichnis da ist; sonst wird neu bewertet (und neu vorbereitet).
func (m *Mediator) libsStillReady(v verdict) bool {
	if v.libs == "" || v.state != contract.StateReady {
		return true
	}
	return m.libs != nil && m.libs.State(v.libs).Status == libs.StatusReady
}

// libsReady sagt, ob das Lock (im Baum oder im Paketordner) das geprüfte ist
// (das Verzeichnis selbst leiht der Lauf mit Manager.Acquire).
func (m *Mediator) libsReady(ctx context.Context, p pinState, tree store.Tree) bool {
	if p.libs == "" {
		return true
	}
	if m.libs == nil {
		return false
	}
	if ref, ok := p.manifest.Package(); ok {
		pkg, err := m.pinSource(p).LoadLibsPackage(ctx, p.pin.Commit, ref.Dir)
		return err == nil && lockSHA256(pkg.Lock) == p.libs
	}
	lock := tree.File(manifest.RequirementsFile)
	return lock != nil && lockSHA256(lock.Data) == p.libs
}

// loadTree liest den Pin-Ordner für einen Lauf: mit Bibliotheken ohne
// wheels/, sonst wie bisher.
func (m *Mediator) loadTree(ctx context.Context, p pinState) (store.Tree, error) {
	source := m.pinSource(p)
	if p.manifest != nil && p.manifest.UsesLibs() {
		return source.LoadSkippingWheels(ctx, p.pin.Commit, p.pin.Path)
	}
	return source.Load(ctx, p.pin.Commit, p.pin.Path)
}

// resetLibsOnURLChange leert libs bei einem Wechsel der Repository-URL. Nur
// eine gültige pins.json zählt; der erste Abgleich nach dem Start ist kein
// Wechsel (libs überlebt den Neustart; was nicht mehr referenziert ist, räumt
// pruneLibs auf). Der Abgleich wartet nicht auf laufende Skripte (#1423): Er
// stößt das Entwässern an, das im Hintergrund auf die Leihen wartet; bis dahin
// bekommt kein Lauf eine Leihe (fail-closed), Pins mit Bibliotheken bleiben
// pending.
func (m *Mediator) resetLibsOnURLChange(f pins.File, parsedOK bool) {
	if !parsedOK || f.RepoURL == "" {
		return
	}
	m.mu.Lock()
	changed := m.libsURL != "" && m.libsURL != f.RepoURL
	m.libsURL = f.RepoURL
	m.mu.Unlock()
	if changed && m.libs != nil {
		m.libs.BeginReset()
	}
}

// pruneLibs räumt auf, was kein Pin mehr referenziert — aber nur, wenn die
// Lage vollständig bekannt ist: jeder Pin hat sein Manifest gelesen oder ist
// ungültig, pins.json war lesbar; Verzeichnisse, die ein Lauf hält, bleiben.
func (m *Mediator) pruneLibs(states []pinState) {
	if m.libs == nil {
		return
	}
	keep := map[string]bool{}
	for _, s := range states {
		if !s.verified && s.state != contract.StateInvalid {
			return
		}
		if s.libs != "" {
			keep[s.libs] = true
		}
	}
	m.libs.Prune(keep)
}

// storeSource liest Wheels aus der Senke. Die Blob-IDs stammen aus dem
// nachgerechneten Baum; CopyBlob rechnet den Hash des Inhalts nach (M5).
type storeSource struct {
	s     *store.Store
	blobs map[string]string
}

func (s storeSource) Fetch(ctx context.Context, file string, dst io.Writer, max int64) error {
	id, ok := s.blobs[file]
	if !ok {
		return &libs.Error{Reason: contract.ReasonLibsInvalid, Msg: "Wheel nicht im Plan"}
	}
	_, err := s.s.CopyBlob(ctx, id, dst, max)
	var si *store.Invalid
	if errors.As(err, &si) {
		return &libs.Error{Reason: si.Reason, Msg: si.Msg}
	}
	return err
}

// Identity ist die Blob-ID des Wheels: Sie ändert sich mit dem Inhalt. Damit
// merkt sich der Manager die SHA-256 jedes gelesenen Wheels und prüft auch Pins,
// deren Lock schon vorbereitet ist.
func (s storeSource) Identity(file string) string { return s.blobs[file] }
