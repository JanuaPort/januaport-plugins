package mediator

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
	"github.com/januaport/januaport-plugins/script-runner/internal/manifest"
	"github.com/januaport/januaport-plugins/script-runner/internal/pins"
	"github.com/januaport/januaport-plugins/script-runner/internal/probegrant"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
	"github.com/januaport/januaport-plugins/script-runner/internal/store"
)

// Probelauf (JanuaPort/januaport#1839, SEC L1–L5, L7): Der Kern gibt für genau
// einen Lauf eine signierte Freigabe aus. Der Vermittler prüft sie, holt das
// Paket der neuen Fassung nur in den Speicher, führt es einmal auf einem Platz
// aus und verwirft alles. Nie berührt werden m.pins, tools/list, Inbox,
// state.json und highest_seq. Fehler sind feste Sätze ohne Feld-Echo.

// maxProbeHeaderBytes: base64 von höchstens probegrant.MaxRawBytes.
const maxProbeHeaderBytes = probegrant.MaxRawBytes/3*4 + 8

// probeRun gehört einem Probelauf: das Paket im RAM, das Fristende der Freigabe
// und der Name des Basis-Skripts.
type probeRun struct {
	source  *store.Store
	expires time.Time
	base    string
}

func refused(detail string) (contract.Run, []byte) {
	return contract.Run{End: contract.EndRefused, Detail: detail}, nil
}

// probeKey liest den öffentlichen Prüfschlüssel bei jedem Aufruf neu, mit
// derselben Prüfung wie der Abholer (32 Byte + LF, keine Testschlüssel, keine
// Punkte kleiner Ordnung). Ohne gültigen Schlüssel gibt es keine Probe.
func (m *Mediator) probeKey() (ed25519.PublicKey, bool) {
	if m.cfg.ProbeKeyPath == "" {
		return nil, false
	}
	key, err := storagepins.LoadKey(m.cfg.ProbeKeyPath)
	return key, err == nil
}

// noteProbeKey meldet nur den Wechsel zwischen „gültig da“ und „fehlt oder
// ungültig“, ohne Pfad oder Inhalt (#2110). Skripte laufen auch ohne den
// Schlüssel, nur die Probe wird dann abgewiesen. Der Anfangszustand „da“ bleibt still.
func (m *Mediator) noteProbeKey() {
	if m.cfg.ProbeKeyPath == "" {
		return
	}
	m.probeKeyMu.Lock()
	defer m.probeKeyMu.Unlock()
	_, ok := m.probeKey()
	if ok != m.probeKeyMissing {
		return
	}
	m.probeKeyMissing = !ok
	if ok {
		m.log.Info("probe_key_present")
	} else {
		m.log.Warn("probe_key_missing")
	}
}

func (m *Mediator) currentIsolation() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.isolation
}

// callProbe führt einen Probelauf aus. Die Reihenfolge ist Absicht: erst die
// Freigabe (Signatur, Frist), dann verbrauchen, dann alle Bindungen, dann erst
// Basis, Platz und Netz. Eine Freigabe, die irgendeine Prüfung bestanden hat,
// ist verbraucht.
func (m *Mediator) callProbe(ctx context.Context, name string, args json.RawMessage, rh contract.RunHeaders, header http.Header) (contract.Run, []byte) {
	value := header.Get(contract.HeaderProbeGrant)
	key, ok := m.probeKey()
	if !ok || value == "" || len(value) > maxProbeHeaderBytes {
		return refused(contract.DetailPin)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil {
		return refused(contract.DetailPin)
	}
	now := m.cfg.Now()
	v, err := probegrant.Verify(raw, key, now)
	if err != nil || !m.probeSeen.Claim(v, now) {
		return refused(contract.DetailPin)
	}
	g := v.Grant
	if g.BindsCall(name, rh.RunID, rh.RunToken, rh.PinCommit) != nil {
		return refused(contract.DetailPin)
	}
	base, ok := m.probeBase(g)
	if !ok || m.currentIsolation() == contract.IsolationInvalid {
		return refused(contract.DetailState)
	}
	if len(args) > contract.MaxInputBytes {
		return refused(contract.DetailInput)
	}
	// Höchstens eine Probe zugleich, auch während des Abrufs: begrenzt den Speicher.
	select {
	case m.probeBusy <- struct{}{}:
		defer func() { <-m.probeBusy }()
	default:
		return contract.Run{End: contract.EndBusy}, nil
	}
	ps, ok := m.probePin(ctx, v, base, rh.RunToken)
	if !ok {
		return refused(contract.DetailState)
	}
	return m.run(ctx, ps, args, rh)
}

// probeBase prüft den Basis-Pin: bekannt, ready, jetzt noch freigegeben, und
// Pfad, Manifest und Lock gleichen der Freigabe (L4).
func (m *Mediator) probeBase(g probegrant.Grant) (pinState, bool) {
	base, _, found := m.findPin(g.BaseName)
	if !found || base.state != contract.StateReady || base.manifest == nil || m.pinApproval(base).state != contract.StateReady {
		return pinState{}, false
	}
	b := probegrant.Base{Name: base.pin.Name, Path: base.pin.Path, ManifestSHA256: base.manifestSHA, Libs: base.libs}
	return base, g.BindsBase(b) == nil
}

// probePin holt das Paket in den Speicher, prüft es und baut den flüchtigen
// Pin. Nichts davon wird abgelegt.
func (m *Mediator) probePin(ctx context.Context, v probegrant.Verified, base pinState, runToken string) (pinState, bool) {
	g := v.Grant
	pkg, ok := m.storageCourier.fetchProbePackage(ctx, g.Name, g.Commit, g.Path, runToken)
	if !ok {
		m.log.Warn("probe_fetch_failed")
		return pinState{}, false
	}
	// Nacktes Bündel oder Hülle, passend zum Verweis im Manifest (#2224).
	opened, err := huelle.Open(pkg, g.BaseName, g.Commit, g.Path)
	if err != nil {
		return pinState{}, false
	}
	source := store.OpenPackage(opened.Objects, g.Commit, g.Path).WithLibsDir(opened.Dir)
	tree, err := source.LoadSkippingWheels(ctx, g.Commit, g.Path)
	if err != nil {
		return pinState{}, false
	}
	if tree.HasWheelsDir && !wantsLibs(tree, g.BaseName) {
		if tree, err = source.Load(ctx, g.Commit, g.Path); err != nil {
			return pinState{}, false
		}
	}
	mf := tree.File(manifest.FileName)
	if mf == nil {
		return pinState{}, false
	}
	man, err := manifest.Parse(mf.Data, g.BaseName)
	if err != nil || tree.File(man.Entry) == nil {
		return pinState{}, false
	}
	libs, pkgTree := "", ""
	if man.UsesLibs() {
		var lock []byte
		if ref, shared := man.Package(); shared {
			p, err := packageFolder(ctx, source, g.Commit, g.Path, tree, ref)
			if err != nil {
				return pinState{}, false
			}
			lock, pkgTree = p.Lock, p.TreeID
		} else {
			f := tree.File(manifest.RequirementsFile)
			if f == nil {
				return pinState{}, false
			}
			lock = f.Data
		}
		libs = lockSHA256(lock)
	}
	// Manifest-Hash nachgerechnet (BlobID stammt aus dem geprüften Baum), Lock
	// und Paketinhalt gleich der Basis (#2224, A6).
	if g.BindsPackage(mf.BlobID, libs) != nil || base.libs != libs || base.pkgTree != pkgTree {
		return pinState{}, false
	}
	return pinState{
		pin:     pins.Pin{Name: g.Name, Commit: g.Commit, Path: g.Path},
		probe:   &probeRun{source: source, expires: v.Expires, base: g.BaseName},
		verdict: verdict{state: contract.StateReady, manifest: &man, manifestSHA: mf.BlobID, libs: libs, pkg: base.pkg, pkgTree: pkgTree, verified: true},
	}, true
}
