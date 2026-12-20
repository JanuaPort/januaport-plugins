package frame

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

// MaxJobFrame begrenzt die Leserichtung zum Wächter.
const MaxJobFrame = 8 << 20

// Input transportiert auch Lesefehler in der Reihenfolge des Stroms.
type Input struct {
	Payload []byte
	Err     error
}

var ErrInvalid = errors.New("frame: ungültiger Sandbox-Rahmen")

// Decode akzeptiert nur die Richtung Sandbox → Läufer einschließlich hello.
// Die Aufrufer prüfen zusätzlich die Phase (Handshake oder Lauf).
func Decode(p []byte) (any, error) {
	if len(p) > MaxFromSandbox {
		return nil, ErrTooLarge
	}
	typ, err := TypeOf(p)
	if err != nil {
		return nil, ErrInvalid
	}
	var dst any
	switch typ {
	case TypeHello:
		dst = &Hello{}
	case TypeToolCall:
		dst = &ToolCall{}
	case TypeOutput:
		dst = &Output{}
	case TypeLog:
		dst = &Log{}
	case TypeExited:
		dst = &Exited{}
	case TypeETLOpen:
		dst = &ETLOpen{}
	case TypeETLNext:
		dst = &ETLNext{}
	default:
		return nil, ErrInvalid
	}
	// DisallowUnknownFields allein akzeptiert auch abweichende Großschreibung
	// und doppelte Schlüssel. Nur der Umschlag ist fest, Nutzdaten bleiben JSON.
	t := reflect.TypeOf(dst).Elem()
	allowed := make(map[string]any, t.NumField())
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		allowed[name] = reflect.ValueOf(dst).Elem().Field(i).Addr().Interface()
	}
	d := json.NewDecoder(bytes.NewReader(p))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return nil, ErrInvalid
	}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || allowed[name] == nil {
			return nil, ErrInvalid
		}
		field := allowed[name]
		delete(allowed, name)
		if d.Decode(field) != nil {
			return nil, ErrInvalid
		}
	}
	// TypeOf hat das vollständige JSON bereits geprüft.
	return dst, nil
}
