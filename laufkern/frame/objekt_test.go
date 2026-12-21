package frame

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestObjektRichtung(t *testing.T) {
	for body, zumJob := range map[string]bool{
		`{"type":"objekt_open","id":1,"ablage":"box","schluessel":"a/b","richtung":"lesen"}`: false,
		`{"type":"objekt_close","id":1}`:                                        false,
		`{"type":"objekt_next","id":1}`:                                         false,
		`{"type":"objekt_bereit","id":1,"laenge":0}`:                            true,
		`{"type":"objekt_chunk","id":1,"data_b64":"YQ=="}`:                      true,
		`{"type":"objekt_end","id":1,"status":"vertrag","bytes":0,"sha256":""}`: true,
	} {
		_, a := Decode([]byte(body))
		_, b := DecodeToGuard([]byte(body), 0)
		if (a == nil) == zumJob || (b == nil) != zumJob {
			t.Errorf("%s: %v / %v", body, a, b)
		}
		for _, extra := range []string{`,"url":"https://privat"}`, `,"id":2}`, `,"ID":3}`} {
			p := []byte(strings.TrimSuffix(body, "}") + extra)
			if _, err := Decode(p); err == nil {
				t.Error(extra)
			}
			if _, err := DecodeToGuard(p, 0); err == nil {
				t.Error(extra)
			}
		}
	}
}
func TestObjektDrahtgrenzen(t *testing.T) {
	for _, s := range []string{
		`{"type":"objekt_open","id":1,"ablage":"a","schluessel":"k","richtung":"schreiben"}`,
		`{"type":"objekt_open","id":1,"ablage":"a","schluessel":"https://privat","richtung":"lesen"}`,
		`{"type":"objekt_open","id":1,"ablage":"a","schluessel":"../a","richtung":"lesen"}`,
		`{"type":"objekt_close","id":0}`, `{"type":"objekt_close"}`,
		`{"type":"objekt_next"}`, `{"type":"objekt_next","id":null}`,
		`{"type":"objekt_bereit","id":1,"laenge":-1}`,
		`{"type":"objekt_bereit","id":1,"laenge":null}`,
		`{"type":"objekt_chunk","id":1,"data_b64":"!"}`,
		`{"type":"objekt_chunk","id":1,"data_b64":"` + base64.StdEncoding.EncodeToString(make([]byte, 256<<10+1)) + `"}`,
		`{"type":"objekt_end","id":1,"status":"https://privat","bytes":0,"sha256":""}`,
		`{"type":"objekt_end","id":1,"status":"ok","bytes":0,"sha256":"https://privat"}`,
	} {
		if _, err := Decode([]byte(s)); err == nil {
			t.Error("Anfrage", s[:20])
		}
		if _, err := DecodeToGuard([]byte(s), 0); err == nil {
			t.Error("Antwort", s[:20])
		}
	}
}

func TestObjektSchluesselW7(t *testing.T) {
	b, err := os.ReadFile("testdata/objekt_schluessel.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		JSON, Hex string
		OK        bool
	}
	if err = json.Unmarshal(b, &cases); err != nil || len(cases) == 0 {
		t.Fatal(err)
	}
	for i, c := range cases {
		raw := []byte(c.JSON)
		if c.Hex != "" {
			raw, err = hex.DecodeString(c.Hex)
			if err != nil {
				t.Fatal(err)
			}
		}
		p := append([]byte(`{"type":"objekt_open","id":1,"ablage":"box","richtung":"lesen","schluessel":`), raw...)
		if _, err := Decode(append(p, '}')); (err == nil) != c.OK {
			t.Errorf("Fall %d: erwartet gültig=%v, Fehler %v", i, c.OK, err)
		}
	}
}
