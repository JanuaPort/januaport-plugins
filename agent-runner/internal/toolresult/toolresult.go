// Package toolresult holds the projection rule shared by the protocol adapters.
package toolresult

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
)

// CarriedByText reports whether one of the texts is JSON with the same value as
// structured (JanuaPort/januaport#1786). Only then may structuredContent be left
// out of the history: a summary or a partial text would otherwise hide data.
// Key order and whitespace do not matter, the spelling of numbers does.
func CarriedByText(structured json.RawMessage, texts []string) bool {
	want, ok := decode(structured)
	if !ok {
		return false
	}
	for _, text := range texts {
		if got, ok := decode([]byte(text)); ok && reflect.DeepEqual(got, want) {
			return true
		}
	}
	return false
}

// decode accepts exactly one JSON value and keeps numbers as written, so that
// integers beyond 2^53 are not compared as rounded floats.
func decode(raw []byte) (any, bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if d.Decode(&value) != nil {
		return nil, false
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, false
	}
	return value, true
}
