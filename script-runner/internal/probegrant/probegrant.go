// Package probegrant ist die Probe-Freigabe (JanuaPort/januaport#1839, SEC L1–L4):
// ein kurzlebiges, vom Kern signiertes Recht für genau einen Probelauf.
// Signatur, exaktes Schema und Zweck prüft storagepins.VerifyDocument, dieselbe
// Funktion wie bei der Pinliste. Dieses Paket kennt nur die Felder und ihre
// Bindungen an Aufruf, Basis-Pin und Paket. Es schreibt nie etwas und kennt
// weder Pins noch Zustand des Vermittlers.
package probegrant

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitref"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

const (
	// MaxAge ist die Lebensdauer: issued_at darf höchstens so weit zurückliegen.
	// Die Zukunftstoleranz ist die der Liste (storagepins.Skew).
	MaxAge = 2 * time.Minute
	// MaxRawBytes begrenzt den Umschlag, bevor etwas gelesen wird.
	MaxRawBytes = 16 << 10
)

// ErrPin: die Freigabe fehlt, ist ungültig oder gehört nicht zu diesem Aufruf
// (fester Satz refused/pin). ErrState: Basis oder Paket passen nicht (refused/state).
// Beide tragen nie ein Feld des Eingangs.
var (
	ErrPin   = errors.New("probe_grant: pin")
	ErrState = errors.New("probe_grant: state")
)

// Grant ist das exakte Schema des Zwecks skriptlaeufer-probe.v1.
type Grant struct {
	Purpose        string `json:"zweck"`
	Version        int    `json:"version"`
	Auftrag        string `json:"auftrag"`
	Name           string `json:"name"`
	BaseName       string `json:"base_name"`
	Commit         string `json:"commit"`
	Path           string `json:"path"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Libs           string `json:"libs"`
	RunID          string `json:"run_id"`
	TokenSHA256    string `json:"token_sha256"`
	IssuedAt       string `json:"issued_at"`
}

// Zweck macht Grant zu einem storagepins.Document.
func (g Grant) Zweck() string { return g.Purpose }

// Verified ist eine geprüfte Freigabe. ID ist der SHA-256 des kanonischen
// Manifests (Schlüssel der Einmal-Liste), Expires das Fristende.
type Verified struct {
	Grant   Grant
	ID      string
	Expires time.Time
}

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Verify prüft Signatur, Zweck, exaktes Schema, Felder und Frist. Jeder Fehler
// ist ErrPin.
func Verify(raw []byte, public ed25519.PublicKey, now time.Time) (Verified, error) {
	if len(raw) > MaxRawBytes {
		return Verified{}, ErrPin
	}
	var g Grant
	signed, err := storagepins.VerifyDocument(raw, public, storagepins.ProbePurpose, &g)
	if err != nil || !validFields(g) {
		return Verified{}, ErrPin
	}
	issued, err := time.Parse(time.RFC3339, g.IssuedAt)
	if err != nil || !strings.HasSuffix(g.IssuedAt, "Z") || issued.After(now.Add(storagepins.Skew)) || now.Sub(issued) > MaxAge {
		return Verified{}, ErrPin
	}
	sum := sha256.Sum256(signed.Manifest)
	return Verified{Grant: g, ID: hex.EncodeToString(sum[:]), Expires: issued.Add(MaxAge)}, nil
}

func validFields(g Grant) bool {
	return g.Version == 1 &&
		gitref.ValidProbeName(g.Name) && g.Name == gitref.ProbePrefix+g.Auftrag && g.Auftrag != "" &&
		gitref.ValidPinName(g.BaseName) &&
		hex64.MatchString(g.Commit) && gitref.ValidPinPath(g.Path) &&
		hex64.MatchString(g.ManifestSHA256) && (g.Libs == "" || hex64.MatchString(g.Libs)) &&
		contract.ValidRunID(g.RunID) && hex64.MatchString(g.TokenSHA256)
}

// BindsCall prüft, dass die Freigabe zu genau diesem Aufruf gehört: Name,
// Lauf-ID, SHA-256 des Lauf-Tokens und der Commit des Aufruf-Headers.
func (g Grant) BindsCall(name, runID, runToken, pinCommit string) error {
	sum := sha256.Sum256([]byte(runToken))
	token := hex.EncodeToString(sum[:])
	if name != g.Name || runID != g.RunID || pinCommit != g.Commit || subtle.ConstantTimeCompare([]byte(token), []byte(g.TokenSHA256)) != 1 {
		return ErrPin
	}
	return nil
}

// Base ist der Basis-Pin, wie ihn der Vermittler kennt (Zustand ready ist Sache des Aufrufers).
type Base struct{ Name, Path, ManifestSHA256, Libs string }

// BindsBase: Pfad, Manifest-Hash und Lock-Hash der Basis gleichen der Freigabe.
// Der Commit unterscheidet sich absichtlich: Die Probe ist die neue Fassung.
func (g Grant) BindsBase(b Base) error {
	if b.Name != g.BaseName || b.Path != g.Path || b.ManifestSHA256 != g.ManifestSHA256 || b.Libs != g.Libs {
		return ErrState
	}
	return nil
}

// BindsPackage: das nachgerechnete Manifest und das Lock im Paket gleichen der Freigabe.
func (g Grant) BindsPackage(manifestSHA256, libs string) error {
	if manifestSHA256 != g.ManifestSHA256 || libs != g.Libs {
		return ErrState
	}
	return nil
}

// Seen ist die Einmal-Liste: nur im RAM, Einträge bis zum Fristende. Eine
// neue Instanz (Neustart) kennt nichts; das Token ist dann ohnehin widerrufen.
type Seen struct {
	mu sync.Mutex
	m  map[string]time.Time
}

func NewSeen() *Seen { return &Seen{m: map[string]time.Time{}} }

// Claim verbraucht die Freigabe. false: schon gesehen.
func (s *Seen) Claim(v Verified, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, expires := range s.m {
		if now.After(expires) {
			delete(s.m, id)
		}
	}
	if _, used := s.m[v.ID]; used {
		return false
	}
	s.m[v.ID] = v.Expires
	return true
}

// Len ist die Zahl der gemerkten Freigaben (Test).
func (s *Seen) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.m)
}
