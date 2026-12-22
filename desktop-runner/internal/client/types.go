package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/laufkern"
)

var (
	ErrHash      = errors.New("refused/hash")
	ErrRuntime   = errors.New("refused/runtime")
	ErrManifest  = errors.New("refused/manifest")
	ErrAccount   = errors.New("refused/account")
	ErrIdle      = errors.New("refused/idle")
	ErrFolgelauf = errors.New("refused/folgelauf")
	// ErrNichtBestaetigt (#1726 S6): Ein Sofortstart mit Rückfrage wurde nicht bestätigt (abgelehnt, Frist, Halt, Pause,
	// Trennung). Ein Detail für alle Ursachen.
	ErrNichtBestaetigt = errors.New("refused/nicht_bestaetigt")
	ErrOffline         = errors.New("refused/offline")
	ErrProtocol        = errors.New("protocol")
	ErrRevoked         = errors.New("revoked")
	ErrBusy            = errors.New("busy")
)

// strict also rejects duplicate keys, null/missing required fields and trailing JSON.
func strict(b []byte, v any) error {
	if _, err := canonical(b); err != nil {
		return ErrProtocol
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return ErrProtocol
	}
	if err := required(b, reflect.TypeOf(v).Elem()); err != nil {
		return err
	}
	return nil
}
func required(b []byte, t reflect.Type) error {
	if t == reflect.TypeOf(json.RawMessage{}) || t == reflect.TypeOf(time.Time{}) {
		return nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil || m == nil {
			return ErrProtocol
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			if name == "" {
				name = f.Name
			}
			raw, ok := m[name]
			if !ok && strings.Contains(opts, "omitempty") {
				continue
			}
			if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				return ErrProtocol
			}
			if err := required(raw, f.Type); err != nil {
				return err
			}
		}
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Struct {
			var a []json.RawMessage
			if json.Unmarshal(b, &a) != nil {
				return ErrProtocol
			}
			for _, x := range a {
				if err := required(x, t.Elem()); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

type Pin struct {
	Sandbox       *Sandbox   `json:"sandbox,omitempty"`
	Setups        []Setup    `json:"setups,omitempty"`
	GraceHours    *int       `json:"grace_hours,omitempty"`
	Container     *Container `json:"container,omitempty"`
	Pin           string     `json:"pin"`
	Commit        string     `json:"commit"`
	Path          string     `json:"path"`
	Algo          string     `json:"algo"`
	DeclaredTools []string   `json:"declared_tools"`
	Schedules     []Schedule `json:"schedules"`
}
type FreeField struct {
	Name      string   `json:"name"`
	Typ       string   `json:"typ"`
	Optionen  []string `json:"optionen,omitempty"`
	MaxLaenge int      `json:"max_laenge,omitempty"`
}
type Setup struct {
	Name  string          `json:"name"`
	Label string          `json:"label"`
	Input json.RawMessage `json:"input"`
	Frei  []FreeField     `json:"frei"`
}
type Schedule struct {
	Name  string          `json:"name"`
	Cron  string          `json:"cron"`
	TZ    string          `json:"tz"`
	Input json.RawMessage `json:"input"`
}

// WindowsContract ist der Vertrag der Windows-Geräte (#1048 K6b, Vertrag 5:
// Vertrag 4 plus die zugewiesenen PC-Apps). Linux-Server verwenden Vertrag 7 mit Rückfall auf 6.
const WindowsContract = 5

// appsContract ist der erste Vertrag mit dem Manifestfeld apps.
const appsContract = 5

// App ist ein dem Gerät zugewiesener Manifesteintrag (Vertrag 5): Name,
// SHA-256-Speichercommit und der feste Pfad apps/<name>. Keine Identity, keine Person.
// Mode ist optional (a/b/leer), ausschließlich Bedienhilfe für die native Anmeldeleiste.
type App struct {
	Mode   string `json:"mode,omitempty"`
	Name   string `json:"name"`
	Commit string `json:"commit"`
	Path   string `json:"path"`
}

type Manifest struct {
	Apps       *[]App `json:"apps,omitempty"`
	TestDevice bool   `json:"test_device,omitempty"`
	Contract   int    `json:"contract"`
	DeviceID   string `json:"device_id"`
	Seq        uint64 `json:"seq"`
	IssuedAt   string `json:"issued_at"`
	GraceHours int    `json:"grace_hours"`
	Pins       []Pin  `json:"pins"`
}
type SignedManifest struct {
	Manifest json.RawMessage `json:"manifest"`
	Sig      string          `json:"sig"`
}
type ManifestState struct {
	Envelope SignedManifest `json:"envelope"`
	LastSync time.Time      `json:"last_sync"`
}
type Config struct {
	Contract int `json:"contract"`
	Device   struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"device"`
	ExpectedAccount string `json:"expected_account"`
	StartPolicy     struct {
		Mode        string `json:"mode"`
		IdleMinutes int    `json:"idle_minutes"`
	} `json:"start_policy"`
	HeartbeatS int `json:"heartbeat_s"`
	PollHoldS  int `json:"poll_hold_s"`
	// Folgelauf ist die Fähigkeit des Kerns, den Claim-Körper `folgelauf` zu verstehen (#1649 A). Fehlt das Feld, gilt
	// false; ohne die Fähigkeit nimmt der Läufer keine Freigabe an und sendet nie einen Körper.
	Folgelauf bool `json:"folgelauf,omitempty"`
	// Sofortstart ist der Schalter des Geräts für Sofort-Aufträge (#1726): aus, bestaetigen oder fern. Fehlt das Feld
	// (alter Kern oder ohne Header), gilt aus. Der Läufer nennt den Modus im Claim und wendet genau ihn an.
	Sofortstart string `json:"sofortstart,omitempty"`
	// ElementFehlt: Der Kern nimmt das Signal `element_fehlt` am Ergebnis an (#1919 N3). Fehlt das Feld, wird es nie
	// gesendet, denn ein älterer Kern wiese das ganze Ergebnis ab.
	ElementFehlt bool `json:"element_fehlt,omitempty"`
}
type Heartbeat struct {
	Contract      int    `json:"contract"`
	Ready         bool   `json:"ready"`
	RunnerVersion string `json:"runner_version"`
	ManifestSeq   uint64 `json:"manifest_seq"`
}
type HeartbeatReply struct {
	Cancel             []string `json:"cancel"`
	ManifestSeqCurrent uint64   `json:"manifest_seq_current"`
}
type Job struct {
	AllowedSecretNames []string        `json:"allowed_secret_names,omitempty"`
	JobID              string          `json:"job_id"`
	Pin                string          `json:"pin"`
	Commit             string          `json:"commit"`
	Path               string          `json:"path"`
	Algo               string          `json:"algo"`
	ManifestSeq        uint64          `json:"manifest_seq"`
	Input              json.RawMessage `json:"input"`
	Limits             struct {
		WallS     int `json:"wall_s"`
		ToolCalls int `json:"tool_calls"`
	} `json:"limits"`
	StartBy string `json:"start_by"`
}
type Result struct {
	Stream             *laufkern.StreamReport `json:"stream,omitempty"`
	Result             json.RawMessage        `json:"result,omitempty"`
	MountedSecretNames *[]string              `json:"mounted_secret_names,omitempty"`
	RunKey             string                 `json:"run_key,omitempty"`
	JobID              string                 `json:"job_id,omitempty"`
	ManifestSeq        uint64                 `json:"manifest_seq"`
	Commit             string                 `json:"commit"`
	End                string                 `json:"end"`
	Detail             string                 `json:"detail,omitempty"`
	Log                string                 `json:"log"`
	RanOffline         bool                   `json:"ran_offline"`
	FinishedAt         string                 `json:"finished_at"`
	// ElementFehlt: Der Lauf fand ein Element nicht (#1919 N3). Nur der Name aus oberflaeche.json, leer wenn unbekannt,
	// nie Text des Skripts oder Fensters. Hinaus geht es nur über Engine.mitSignal.
	ElementFehlt *string `json:"element_fehlt,omitempty"`
}

func (r Result) Key() string {
	if r.JobID != "" {
		return r.JobID
	}
	return r.RunKey
}

type Session struct {
	Active  bool
	Account string
	Idle    time.Duration
	// Locked meldet die Sperre der Sitzung (WTSSessionInfoEx). Die Startregel liest es nie; nur die Freigabe des
	// Folgelaufs (#1649 A) endet mit der Sperre.
	Locked bool
}

func Ready(s Session, c Config, verified bool) bool {
	return verified && s.Active && s.Account != "" && strings.EqualFold(s.Account, c.ExpectedAccount) && (c.StartPolicy.Mode == "always" || (c.StartPolicy.Mode == "idle" && s.Idle >= time.Duration(c.StartPolicy.IdleMinutes)*time.Minute))
}

// startRefusal sagt, warum die Startregel nicht erfüllt ist; nil heißt bereit.
// idle gilt nur, wenn das Gerät ohne die Leerlaufbedingung bereit wäre.
func startRefusal(s Session, c Config) error {
	if Ready(s, c, true) {
		return nil
	}
	always := c
	always.StartPolicy.Mode = "always"
	if c.StartPolicy.Mode == "idle" && Ready(s, always, true) {
		return ErrIdle
	}
	return ErrAccount
}

// localStartRefusal ist die Startregel für einen Lauf, den der Mensch im Bedienfeld selbst auslöst
// (#1354): Der Klick setzt den Leerlauf auf null, also entfällt nur die Leerlaufbedingung. Aktive
// Sitzung und Konto bleiben Pflicht; fehlen sie, lautet die Ablehnung account, nie idle.
func localStartRefusal(s Session, c Config) error {
	c.StartPolicy.Mode = "always"
	if Ready(s, c, true) {
		return nil
	}
	return ErrAccount
}

// Launch has no run-token member; it is also used by the real Windows adapter.
type Launch struct {
	Dir  string
	Exe  string
	Args []string
	Env  []string
}
type Process interface {
	Input() io.WriteCloser
	Output() io.ReadCloser
	Wait() error
	Kill() error
	Close() error
}
type Spawn func(context.Context, Launch) (Process, error)
