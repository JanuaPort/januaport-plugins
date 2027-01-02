// Package contract ist der Draht-Vertrag Gateway ↔ Skript-Läufer
// (JanuaPort/januaport#928; Fassung 5: JanuaPort/januaport#1040; Fassung 6 mit
// ETL-Strom und Rückfall: JanuaPort/januaport#1215): Namen,
// Ende-Klassen, feste Sätze und die Form von tools/list und tools/call.
// Die Golden-Dateien unter contract/golden/ sind die Referenz; eine Änderung
// hier ist eine Vertragsänderung und braucht eine neue Fassung im Ticket.
package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/libs"
)

// Version ist die höchste Vertragsfassung, die der Läufer spricht (`contract`
// in `_meta["januaport.ai/runner"]`): Fassung 3 ist Fassung 2 plus ETL-Strom
// (JanuaPort/januaport#1215 P2). LegacyVersion ist die Rückfallebene bei einem
// Kern, der Fassung 3 nicht kennt oder dessen Version unlesbar ist (E4).
const (
	Version       = 3
	LegacyVersion = 2
)

// Schlüssel in `_meta`.
const (
	MetaRun    = "januaport.ai/run"
	MetaScript = "januaport.ai/script"
	MetaRunner = "januaport.ai/runner"
)

// Header, die das Gateway bei tools/call setzt (Vertrag §3).
const (
	HeaderRunToken  = "X-Jnpt-Run-Token"
	HeaderRunID     = "X-Jnpt-Run-Id"
	HeaderPinCommit = "X-Jnpt-Pin-Commit"
	HeaderRunLimits = "X-Jnpt-Run-Limits"
	// HeaderLibsPackage meldet dem Kern beim Holen eines Speicherbündels, dass
	// der Läufer Bibliothekspakete kann (#2224): genau einmal mit Wert "1".
	HeaderLibsPackage = "X-Jnpt-Bibliothekspaket"
	// HeaderProbeGrant trägt die Probe-Freigabe (#1839): base64 von {manifest,sig}.
	HeaderProbeGrant = "X-Jnpt-Probe-Grant"
	// HeaderRunParallel erlaubt, dass dieser Lauf neben einem Lauf desselben
	// Skripts startet (#2321): genau einmal mit Wert "1". Ohne sie ist er busy.
	// Additiv, keine neue Vertragsfassung.
	HeaderRunParallel = "X-Jnpt-Run-Parallel"
)

// Ende-Klassen (Vertrag §4).
const (
	EndOK       = "ok"
	EndError    = "error"
	EndLimit    = "limit"
	EndTimeout  = "timeout"
	EndBusy     = "busy"
	EndRefused  = "refused"
	EndInternal = "internal"
)

// detail-Codes (Vertrag §4).
const (
	DetailExit        = "exit"
	DetailException   = "exception"
	DetailOutput      = "output"
	DetailFrame       = "frame"
	DetailToolCalls   = "tool_calls"
	DetailMemory      = "memory"
	DetailSandboxLost = "sandbox_lost"
	DetailPin         = "pin"
	DetailCommit      = "commit"
	DetailState       = "state"
	DetailInput       = "input"
)

// Isolation der Sandbox (Vertrag §2, §5). `invalid` heißt: keine Sandbox
// mit Seccomp-Modus 2 gemeldet; lokale Skript-Läufe sind gesperrt.
// Desktop-Pins und ihr Paketabruf sind davon unabhängig.
const (
	IsolationGVisor   = "gvisor"
	IsolationStandard = "standard"
	IsolationInvalid  = "invalid"
)

// Ergebnis des Profil-Selbsttests im hello (Fassung 3, B2). Nur "jnpt"
// belegt, dass UNSER Seccomp-Profil aktiv ist; Modus 2 allein belegt nur
// irgendeinen Filter.
const (
	ProfileJnpt  = "jnpt"
	ProfileOther = "other"
)

// Zustände und Gründe eines Pins (Vertrag §2).
const (
	StatePending = "pending"
	StateReady   = "ready"
	StateInvalid = "invalid"

	ReasonFetchFailed        = "fetch_failed"
	ReasonNotOnDefaultBranch = "not_on_default_branch"
	ReasonRepoTooLarge       = "repo_too_large"
	ReasonHashMismatch       = "hash_mismatch"
	ReasonSymlink            = "symlink"
	ReasonGitlink            = "gitlink"
	ReasonBadPath            = "bad_path"
	ReasonManifestMissing    = "manifest_missing"
	ReasonManifestInvalid    = "manifest_invalid"
	// ReasonManifestName: Name in jnpt-desktop.yaml passt nicht zum Pin (#1555).
	// Nur für Desktop-Pins; lokale Skript-Pins melden weiter manifest_invalid.
	ReasonManifestName     = "manifest_name"
	ReasonToolNotQualified = "tool_not_qualified"

	// Python-Bibliotheken (#1041). Das Gateway reicht Gründe als Text durch,
	// im Kern ist dafür kein Code nötig.
	ReasonLibsInvalid      = libs.ReasonLibsInvalid
	ReasonLibsHashMismatch = libs.ReasonLibsHashMismatch
	ReasonLibsPlatform     = libs.ReasonLibsPlatform
	ReasonLibsTooLarge     = libs.ReasonLibsTooLarge
)

// Eingabe bleibt unverändert. Ohne Grenz-Header gelten die Altgrenzen.
const (
	MaxInputBytes      = 256 << 10
	DefaultWallS       = 25
	DefaultOutputBytes = 1 << 20
	DefaultToolCalls   = 50
)

// Technische Decken (Fassung 5, SEC L8). Eine größere Gateway-Vorgabe wird
// gekürzt, nicht abgewiesen. Die zusätzliche L6-Wandzeitkappe hält der Mediator.
const (
	MaxWallS       = 24 * 60 * 60
	MaxOutputBytes = 16 << 20
	MaxToolCalls   = 10000
)

// Ausgang des ETL-Stroms (Fassung 3, Feld `stream`). Nur `fertig` heißt: Der
// Strom endete mit dem Endsatz `fertig` des Gateways.
const (
	StreamFertig      = laufkern.StreamFertig
	StreamAbgebrochen = laufkern.StreamAbgebrochen
	StreamGeschlossen = laufkern.StreamGeschlossen
	StreamGrenze      = laufkern.StreamGrenze
	StreamVertrag     = laufkern.StreamVertrag
	StreamAbgewiesen  = laufkern.StreamAbgewiesen
)

// StreamReport ist das Feld `stream` im Lauf-Ergebnis (Fassung 3): Status und
// Zähler des vermittlers, nie Inhalte. Es steht nur, wenn der Lauf einen Strom
// geöffnet oder versucht hat.
type StreamReport = laufkern.StreamReport

// Run ist das Ergebnis eines Laufs, wie es in `_meta["januaport.ai/run"]`
// steht.
type Run struct {
	End       string        `json:"end"`
	Detail    string        `json:"detail,omitempty"`
	ErrorType string        `json:"error_type,omitempty"`
	ErrorAt   string        `json:"error_at,omitempty"`
	BytesOut  int           `json:"bytes_out"`
	ToolCalls int           `json:"tool_calls"`
	Isolation string        `json:"isolation"`
	Stream    *StreamReport `json:"stream,omitempty"`
	Log       string        `json:"log,omitempty"` // M6: explicit run log, only in _meta
}

var messages = map[string]string{
	EndError + "/" + DetailExit:        "Das Skript hat mit einem Fehlercode geendet.",
	EndLimit + "/" + DetailOutput:      "Die Ausgabe des Skripts überschreitet die Grenze dieses Laufs.",
	EndLimit + "/" + DetailFrame:       "Das Skript hat eine zu große Nachricht gesendet.",
	EndLimit + "/" + DetailToolCalls:   "Das Skript hat die Grenze der Werkzeugaufrufe dieses Laufs überschritten.",
	EndLimit + "/" + DetailMemory:      "Das Skript hat die Speichergrenze überschritten.",
	EndLimit + "/" + DetailSandboxLost: "Die Sandbox ist während des Laufs abgebrochen, zum Beispiel wegen zu vieler Prozesse.",
	EndTimeout + "/":                   "Das Skript hat die Wandzeit überschritten und wurde beendet.",
	EndBusy + "/":                      "Der Skript-Läufer ist gerade belegt. In etwa 10 Sekunden erneut versuchen.",
	EndRefused + "/" + DetailPin:       "Dieses Skript ist nicht gepinnt.",
	EndRefused + "/" + DetailCommit:    "Der gepinnte Stand passt nicht zum Stand im Skript-Läufer. Später erneut versuchen.",
	EndRefused + "/" + DetailState:     "Dieses Skript ist nicht ausführbereit.",
	EndRefused + "/" + DetailInput:     "Die Eingabe überschreitet die Grenze von 256 KiB.",
	EndInternal + "/":                  "Interner Fehler im Skript-Läufer.",
}

// Message ist der feste Satz an die KI. Nie ein Traceback, nie stderr (M6).
func Message(r Run) string {
	if r.End == EndError && r.Detail == DetailException {
		if r.ErrorAt != "" {
			return fmt.Sprintf("Das Skript ist mit einer Ausnahme abgebrochen: %s in %s.", r.ErrorType, r.ErrorAt)
		}
		return fmt.Sprintf("Das Skript ist mit einer Ausnahme abgebrochen: %s.", r.ErrorType)
	}
	if m, ok := messages[r.End+"/"+r.Detail]; ok {
		return m
	}
	return messages[EndInternal+"/"]
}

// Result baut das CallToolResult (Vertrag §4). Die Ausgabe des Skripts
// erscheint nur bei `ok`.
func Result(r Run, output []byte) *mcp.CallToolResult {
	res := &mcp.CallToolResult{Meta: mcp.Meta{MetaRun: r}}
	if r.End != EndOK {
		res.IsError = true
		res.Content = []mcp.Content{&mcp.TextContent{Text: Message(r)}}
		return res
	}
	text := strings.ToValidUTF8(string(output), "�")
	res.Content = []mcp.Content{&mcp.TextContent{Text: text}}
	if strings.HasPrefix(strings.TrimLeft(text, " \t\r\n"), "{") {
		raw := output
		if !utf8.Valid(raw) {
			raw = []byte(text)
		}
		// Die Ausgabe selbst statt eines geparsten Abbilds: Das kostete bei
		// vielen kleinen Werten ein Vielfaches ihrer Länge (#2321).
		if json.Valid(raw) && zahlenLesbar(raw) {
			res.StructuredContent = json.RawMessage(raw)
		}
	}
	return res
}

// zahlenLesbar weist in gültigem JSON Zahlen jenseits von float64 ab: Der
// Empfänger läse sonst das ganze Ergebnis nicht.
func zahlenLesbar(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case c == '"':
			for i++; raw[i] != '"'; i++ {
				if raw[i] == '\\' {
					i++
				}
			}
		case c == '-' || (c >= '0' && c <= '9'):
			ende := i + 1
			for ende < len(raw) && strings.IndexByte("0123456789+-.eE", raw[ende]) >= 0 {
				ende++
			}
			if _, err := strconv.ParseFloat(string(raw[i:ende]), 64); err != nil {
				return false
			}
			i = ende - 1
		}
	}
	return true
}

var errorTypeRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]{0,100}$`)

// SanitizeErrorType lässt nur einen Klassennamen durch (Vertrag §4, M6).
func SanitizeErrorType(s string) string {
	if errorTypeRe.MatchString(s) {
		return s
	}
	return "Exception"
}

// ScriptMeta ist `_meta["januaport.ai/script"]` je Werkzeug.
type ScriptMeta struct {
	Commit        string   `json:"commit"`
	Path          string   `json:"path"`
	DeclaredTools []string `json:"declared_tools"`
	TimeoutS      int      `json:"timeout_s"`
	// TimeoutDefault sagt, dass TimeoutS die Vorgabe ist: Das Manifest nennt keine Höchstdauer
	// (JanuaPort/januaport#2378). Ein Kern, der das Feld nicht kennt, liest weiter TimeoutS.
	TimeoutDefault bool   `json:"timeout_default,omitempty"`
	ManifestSHA    string `json:"manifest_sha"`
}

// PinStatus ist ein Eintrag in `_meta["januaport.ai/runner"].pins`.
type PinStatus struct {
	Name   string `json:"name"`
	Commit string `json:"commit"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// Package steht nur bei einem Pin mit Paketverweis, sobald das Lock des
	// Pakets gelesen ist (#2224); ein älterer Kern ignoriert es.
	Package *PinPackage `json:"package,omitempty"`
}

// PinPackage ist das Bibliothekspaket eines Pins: Ordner
// pakete/<name>/<number> und SHA-256 seines requirements.lock.
type PinPackage struct {
	Name       string `json:"name"`
	Number     int    `json:"number"`
	LockSHA256 string `json:"lock_sha256"`
}

// Zeitpläne (#1039, Kernvertrag docs/skript-zeitplaene.md). Zustände und
// Gründe sind die feste Menge, die der Kernparser annimmt.
const (
	// MaxSchedules ist eine technische Decke (JanuaPort/januaport#2371): Auch mit den
	// längsten Werten bleiben Datei und Meldung unter 1 MiB.
	MaxSchedules = 1000
	// MinIntervalMinutes ist der kleinste Abstand, den der Läufer taktet (#2377).
	MinIntervalMinutes = 1

	ScheduleReady    = "ready"
	SchedulePaused   = "paused"
	ScheduleDisabled = "disabled"

	ScheduleReasonToken = "token"
	ScheduleReasonPin   = "pin"
)

// ScheduleStatus ist ein Eintrag in `_meta["januaport.ai/runner"].schedules`:
// nur Systemzustand, keine Person, kein Freitext. Alle Felder stehen immer
// da; Zeiten RFC3339 in UTC oder leer.
type ScheduleStatus struct {
	Name        string `json:"name"`
	State       string `json:"state"`
	Reason      string `json:"reason"`
	NextRun     string `json:"next_run"`
	LastRun     string `json:"last_run"`
	LastEnd     string `json:"last_end"`
	Missed      uint64 `json:"missed"`
	SkippedBusy uint64 `json:"skipped_busy"`
}

// RunnerMeta ist `_meta["januaport.ai/runner"]` auf dem tools/list-Ergebnis.
// `schedules` fehlt ohne Zeitpläne, `desktop_pins` ohne Desktop-Pins.
// Die lokale Pin-/Werkzeugform und Kennung 2 bleiben erhalten.
type RunnerMeta struct {
	Contract    int                `json:"contract"`
	MaxWallS    int                `json:"max_wall_s,omitempty"`
	Isolation   string             `json:"isolation"`
	Pins        []PinStatus        `json:"pins"`
	Schedules   []ScheduleStatus   `json:"schedules,omitempty"`
	DesktopPins []DesktopPinStatus `json:"desktop_pins,omitempty"`
	// Probe = 1: Der Läufer führt Probeläufe gegen eine signierte Freigabe aus
	// (#1839). Nur eine Fähigkeit, nie ein Recht; fehlt sie, gibt es keine Probe.
	Probe int `json:"probe,omitempty"`
	// Plaetze ist die Zahl der Plätze für gleichzeitige Läufe (#2321), nur bei
	// mehr als einem.
	Plaetze int `json:"plaetze,omitempty"`
	// MaxSchedules sagt dem Kern, wie viele Zeitpläne der Läufer nimmt (#2371).
	// Ohne den Schlüssel nimmt er 20; ein Kern, der ihn nicht kennt, überliest ihn.
	MaxSchedules int `json:"max_schedules,omitempty"`
	// MinIntervalMinutes sagt dem Kern, bis zu welchem Abstand der Läufer Zeitpläne nimmt (#2377).
	// Ohne den Schlüssel legt der Kern Server-Pläne nur ab 5 Minuten an.
	MinIntervalMinutes int `json:"min_interval_minutes,omitempty"`
}

// DesktopPinStatus is metadata for the Desktop-Läufer, never an MCP tool.
// Name/Commit/Path/Algo are required materialized pin fields in every state.
// The core binds declarations only to its own matching name, commit and path.
type DesktopPinStatus struct {
	Name          string         `json:"name"`
	Commit        string         `json:"commit"`
	Path          string         `json:"path"`
	Algo          string         `json:"algo"`
	State         string         `json:"state"`
	Reason        string         `json:"reason"`
	DeclaredTools []string       `json:"declared_tools"`
	TimeoutS      int            `json:"timeout_s"`
	InputSchema   map[string]any `json:"input_schema"`
	Description   string         `json:"description"`
	// Package wie in PinStatus: nur mit Paketverweis, sobald das Lock gelesen ist.
	Package *PinPackage `json:"package,omitempty"`
}

// MaxDesktopEingabeBytes begrenzt je Desktop-Pin, was Beschreibung und Eingabeschema zusammen auf dem Draht belegen
// (JanuaPort/januaport#2202). Darüber meldet der Läufer beide nicht; der Kern behandelt den Pin wie ohne Angaben.
const MaxDesktopEingabeBytes = 16 << 10

// DesktopEingabe liefert die beiden Angaben nur, wenn sie in die Grenze passen.
func DesktopEingabe(description string, schema map[string]any) (string, map[string]any) {
	a, errText := json.Marshal(description)
	b, errSchema := json.Marshal(schema)
	if errText != nil || errSchema != nil || len(a)+len(b) > MaxDesktopEingabeBytes {
		return "", nil
	}
	return description, schema
}

// ListedPin ist ein Pin, wie ihn tools/list braucht. Script, Description
// und InputSchema sind nur bei `ready` gesetzt.
type ListedPin struct {
	Name        string
	Commit      string
	State       string
	Reason      string
	Script      *ScriptMeta
	Description string
	InputSchema map[string]any
	Package     *PinPackage
}

// ToolsList baut das tools/list-Ergebnis (Vertrag §2). Werkzeuge gibt es
// nur für lokale Skript-Pins im Zustand `ready` und nie bei isolation `invalid`. Die
// Zeitpläne meldet der Taktgeber (#1039), höchstens MaxSchedules. version ist
// die gewählte Fassung (ForCoreVersion).
func ToolsList(version int, pins []ListedPin, isolation string, schedules []ScheduleStatus) *mcp.ListToolsResult {
	meta := RunnerMeta{Contract: version, Isolation: isolation, Pins: []PinStatus{}, Schedules: schedules[:min(len(schedules), MaxSchedules)]}
	tools := []*mcp.Tool{}
	for _, p := range pins {
		state := p.State
		if state == StateReady && isolation == IsolationInvalid {
			// Vertrag §5: ohne Sandbox mit Seccomp 2 ist kein lokaler Skript-Pin ready.
			state = StatePending
		}
		meta.Pins = append(meta.Pins, PinStatus{Name: p.Name, Commit: p.Commit, State: state, Reason: p.Reason, Package: p.Package})
		if state != StateReady || p.Script == nil {
			continue
		}
		sm := *p.Script
		sm.Commit = p.Commit
		if sm.DeclaredTools == nil {
			sm.DeclaredTools = []string{}
		}
		tools = append(tools, &mcp.Tool{
			Meta:        mcp.Meta{MetaScript: sm},
			Name:        p.Name,
			Description: p.Description,
			InputSchema: p.InputSchema,
		})
	}
	// Die Werkzeugliste hängt an den Pins; kein Zwischenspeicher über den
	// Abgleich des Gateways hinaus.
	return &mcp.ListToolsResult{
		Meta:      mcp.Meta{MetaRunner: meta},
		Cacheable: mcp.Cacheable{TTLMs: 0, CacheScope: "private"},
		Tools:     tools,
	}
}

// ValidRunID sagt, ob s eine Lauf-ID (UUIDv4) ist.
func ValidRunID(s string) bool { return uuidV4Re.MatchString(s) }

// RunHeaders sind die geprüften Header eines tools/call.
type RunHeaders struct {
	RunToken  string
	RunID     string
	PinCommit string
	Limits    RunLimits
	Parallel  bool // HeaderRunParallel genau einmal mit "1"
}

var (
	runTokenRe = regexp.MustCompile(`^jnptrun_[A-Za-z0-9_-]{43}$`)
	uuidV4Re   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// ParseRunHeaders prüft Lauf-Token, Lauf-ID und die optionalen Lauf-Grenzen.
// Ohne Grenz-Header gelten die Altgrenzen. Fehlen Token oder ID oder sind
// vorhandene Lauf-Header falsch geformt, ist das ein Protokollverstoß
// (JSON-RPC-Fehler). Der
// Pin-Commit wird hier nur gelesen; ob er passt, entscheidet der Aufrufer
// (refused/commit).
func ParseRunHeaders(h http.Header) (RunHeaders, error) {
	rh := RunHeaders{RunToken: h.Get(HeaderRunToken), RunID: h.Get(HeaderRunID), PinCommit: h.Get(HeaderPinCommit)}
	if !runTokenRe.MatchString(rh.RunToken) {
		return RunHeaders{}, errors.New("contract: Lauf-Token fehlt oder ist falsch geformt")
	}
	if !uuidV4Re.MatchString(rh.RunID) {
		return RunHeaders{}, errors.New("contract: Lauf-ID ist keine UUIDv4")
	}
	if !utf8.ValidString(rh.PinCommit) {
		rh.PinCommit = ""
	}
	limits, err := parseRunLimits(h)
	if err != nil {
		return RunHeaders{}, err
	}
	rh.Limits = limits
	v := h.Values(HeaderRunParallel)
	rh.Parallel = len(v) == 1 && v[0] == "1"
	return rh, nil
}
