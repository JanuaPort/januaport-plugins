// Package manifest liest jnpt-script.yaml, das Manifest jedes Skriptordners.
// Die Felder sind in script-runner/CLAUDE.md festgeschrieben (Vertrag §10).
package manifest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitref"
)

// FileName ist der feste Name des Manifests im Skriptordner.
const FileName = "jnpt-script.yaml"

// RequirementsFile ist der feste Name des Locks (#1041). Das optionale
// Manifest-Feld `requirements` trägt entweder diesen Wert (Lock und `wheels/`
// im Skriptordner) oder den Verweis auf einen Paketordner (#2224).
const RequirementsFile = "requirements.lock"

// packageRefRe ist die einzige Verweisform (#2224, A1): kleingeschrieben, die
// Nummer ohne führende Null.
var packageRefRe = regexp.MustCompile(`^(pakete/([a-z0-9][a-z0-9_-]{0,62})/([1-9][0-9]{0,5}))/requirements\.lock$`)

// PackageRef ist der Verweis auf ein Bibliothekspaket im selben Commit.
type PackageRef struct {
	Dir    string // pakete/<name>/<nummer>
	Name   string
	Number int
}

// MaxTimeoutS ist die technische Wandzeitdecke (#1040 Schritt L).
const MaxTimeoutS = contract.MaxWallS

// Manifest beschreibt ein Skript.
type Manifest struct {
	Name        string         `yaml:"name"`
	Description string         `yaml:"description"`
	Entry       string         `yaml:"entry"`
	InputSchema map[string]any `yaml:"input_schema"`
	Tools       []string       `yaml:"tools"`
	// TimeoutS meldet ohne Vorschlag die Altgrenze contract.DefaultWallS.
	// HasTimeout unterscheidet diesen Metadaten-Ersatzwert von einer
	// ausdrücklichen Manifestgrenze, die auch den Lauf begrenzt.
	TimeoutS   int  `yaml:"-"`
	HasTimeout bool `yaml:"-"`
	// Requirements ist der Knoten des optionalen Felds; Kind 0 heißt: nicht
	// vorhanden. Ein Knoten statt eines Strings, damit ein leeres oder null-Feld
	// von einem fehlenden unterscheidbar bleibt.
	Requirements yaml.Node `yaml:"requirements"`
}

// Invalid ist ein abgewiesenes Manifest mit Grund aus Vertrag §2.
type Invalid struct {
	Reason string
	Msg    string
}

func (e *Invalid) Error() string { return "manifest: " + e.Msg }

// ValidToolName: ein qualifizierter Werkzeugname, wie ihn das Gateway auf
// /mcp zeigt (Kleinbuchstaben, Ziffern, `_`, `-`). `script_*` und `admin_*`
// sowie etl_objekt_url (auch mit Bindestrichen) sind gesperrt. Ob das Werkzeug
// existiert, prüft nur das Gateway (Vertrag §2c).
func ValidToolName(s string) bool {
	return laufkern.ValidToolName(s)
}

// Parse liest und prüft ein Manifest. pinName ist der Name aus pins.json;
// das Manifest muss denselben Namen tragen.
func Parse(data []byte, pinName string) (Manifest, error) {
	var raw struct {
		Manifest `yaml:",inline"`
		Timeout  yaml.Node `yaml:"timeout_s"`
		// title und use_case beschreiben das Skript im Kern (JanuaPort/januaport#1661,
		// #1826). Der Läufer nimmt sie wie der Kern als Text an und verwirft sie:
		// keine Wirkung auf Lauf, Pinprüfung, tools/list oder Draht.
		Title   string `yaml:"title"`
		UseCase string `yaml:"use_case"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil {
		return Manifest{}, invalid("kein gültiges YAML")
	}
	m := raw.Manifest
	m.TimeoutS = contract.DefaultWallS
	if raw.Timeout.Kind != 0 {
		m.HasTimeout = true
		if raw.Timeout.Kind != yaml.ScalarNode || raw.Timeout.Tag != "!!int" || raw.Timeout.Decode(&m.TimeoutS) != nil {
			return Manifest{}, invalid("timeout_s ist keine Ganzzahl")
		}
	}
	if err := check(m, pinName); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func check(m Manifest, pinName string) error {
	if err := checkWithTimeout(m, pinName, MaxTimeoutS); err != nil {
		return err
	}
	if !asJSON(m.InputSchema) {
		return invalid("input_schema lässt sich nicht als JSON ausgeben")
	}
	return nil
}

// asJSON: Die Werkzeugliste gibt das Schema unter weiteren Ebenen aus (bei
// Skript-Pins vier, bei Desktop-Pins sechs); die Probe legt deshalb acht Ebenen
// darum.
func asJSON(schema map[string]any) bool {
	var v any = schema
	for range 8 {
		v = []any{v}
	}
	_, err := json.Marshal(v)
	return err == nil
}

func checkWithTimeout(m Manifest, pinName string, maxTimeout int) error {
	switch {
	case m.Name != pinName:
		return invalid("name weicht vom Pin ab")
	case m.Description == "" || utf8.RuneCountInString(m.Description) > 1024:
		return invalid("description leer oder länger als 1024 Zeichen")
	case !validEntry(m.Entry):
		return invalid("entry ist kein relativer .py-Pfad")
	case m.InputSchema == nil || m.InputSchema["type"] != "object":
		return invalid("input_schema ist kein Objekt-Schema")
	case !validRequirements(m.Requirements):
		return invalid("requirements ist weder \"" + RequirementsFile + "\" noch ein Paketverweis")
	case m.TimeoutS < 1 || m.TimeoutS > maxTimeout:
		return invalid(fmt.Sprintf("timeout_s nicht in 1..%d", maxTimeout))
	}
	seen := map[string]bool{}
	for _, t := range m.Tools {
		if !ValidToolName(t) {
			return &Invalid{Reason: contract.ReasonToolNotQualified, Msg: "Werkzeugname nicht qualifiziert"}
		}
		if seen[t] {
			return invalid("Werkzeug doppelt deklariert")
		}
		seen[t] = true
	}
	return nil
}

func validEntry(e string) bool {
	return gitref.ValidPinPath(e) && path.Ext(e) == ".py"
}

func invalid(msg string) error {
	return &Invalid{Reason: contract.ReasonManifestInvalid, Msg: msg}
}

// UsesLibs sagt, ob das Manifest Python-Bibliotheken verlangt (#1041).
func (m Manifest) UsesLibs() bool { return m.Requirements.Kind != 0 }

// Package liefert den Paketordner aus `requirements`; ok=false ohne Verweis.
// Der Paketpfad entsteht nur hier, aus dem geprüften Manifest.
func (m Manifest) Package() (PackageRef, bool) {
	g := packageRefRe.FindStringSubmatch(m.Requirements.Value)
	if g == nil || !validRequirements(m.Requirements) {
		return PackageRef{}, false
	}
	n, err := strconv.Atoi(g[3])
	if err != nil {
		return PackageRef{}, false
	}
	return PackageRef{Dir: g[1], Name: g[2], Number: n}, true
}

// validRequirements: fehlt das Feld, ist alles wie bisher; sonst muss es
// genau requirements.lock oder ein Paketverweis sein.
func validRequirements(n yaml.Node) bool {
	if n.Kind == 0 {
		return true
	}
	return n.Kind == yaml.ScalarNode && n.Tag == "!!str" && (n.Value == RequirementsFile || packageRefRe.MatchString(n.Value))
}
