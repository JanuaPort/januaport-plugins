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
	case TypeObjektClose:
		dst = &ObjektClose{}
	case TypeObjektOpen:
		if !objektUnicode(p) {
			return nil, ErrInvalid
		}
		dst = &ObjektOpen{}
	case TypeObjektNext:
		dst = &ObjektNext{}
	case TypeETLOpen:
		dst = &ETLOpen{}
	case TypeETLNext:
		dst = &ETLNext{}
	default:
		return nil, ErrInvalid
	}
	return decodeFields(json.NewDecoder(bytes.NewReader(p)), dst, 0)
}

// DecodeToGuard prüft die Gegenrichtung. Die Phase prüft der Wächter.
// maxFiles begrenzt den Dateibaum schon beim Aufbau der Liste.
func DecodeToGuard(p []byte, maxFiles int) (any, error) {
	if len(p) > MaxJobFrame {
		return nil, ErrTooLarge
	}
	typ, err := TypeOf(p)
	if err != nil {
		return nil, ErrInvalid
	}
	var dst any
	switch typ {
	case TypeJob:
		dst = &Job{}
	case TypeToolResult:
		dst = &ToolResult{}
	case TypeObjektBereit:
		dst = &ObjektBereit{}
	case TypeObjektChunk:
		dst = &ObjektChunk{}
	case TypeObjektEnd:
		dst = &ObjektEnd{}
	case TypeETLChunk:
		dst = &ETLChunk{}
	case TypeETLEnd:
		dst = &ETLEnd{}
	default:
		return nil, ErrInvalid
	}
	return decodeFields(json.NewDecoder(bytes.NewReader(p)), dst, maxFiles)
}

func decodeFields(d *json.Decoder, dst any, maxFiles int) (any, error) {
	// DisallowUnknownFields allein akzeptiert auch abweichende Großschreibung
	// und doppelte Schlüssel. Nur der Umschlag ist fest, Nutzdaten bleiben JSON.
	obj, strict := dst.(objektRahmen)
	t := reflect.TypeOf(dst).Elem()
	allowed := make(map[string]any, t.NumField())
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		allowed[name] = reflect.ValueOf(dst).Elem().Field(i).Addr().Interface()
	}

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
		// Dateieinträge gehören zum Umschlag. input und result bleiben frei.
		if files, ok := field.(*[]File); ok {
			if tok, err := d.Token(); err != nil || tok != json.Delim('[') {
				return nil, ErrInvalid
			}
			for d.More() {
				if len(*files) >= maxFiles {
					return nil, ErrInvalid
				}
				var f File
				if _, err := decodeFields(d, &f, 0); err != nil {
					return nil, err
				}
				*files = append(*files, f)
			}
			if _, err := d.Token(); err != nil {
				return nil, ErrInvalid
			}
		} else if strict {
			// Alle Objektfelder sind Pflicht. JSON null darf keine Nullwerte erzeugen.
			v := reflect.ValueOf(field)
			ptr := reflect.New(v.Type())
			if d.Decode(ptr.Interface()) != nil || ptr.Elem().IsNil() {
				return nil, ErrInvalid
			}
			v.Elem().Set(ptr.Elem().Elem())
		} else if d.Decode(field) != nil {
			return nil, ErrInvalid
		}
	}
	// TypeOf hat das vollständige JSON bereits geprüft.
	if _, err := d.Token(); err != nil {
		return nil, ErrInvalid
	}
	if strict && (len(allowed) != 0 || !obj.gueltig()) {
		return nil, ErrInvalid
	}
	return dst, nil
}
