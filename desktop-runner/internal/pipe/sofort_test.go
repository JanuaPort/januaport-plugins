package pipe

import (
	"bytes"
	"strings"
	"testing"
)

// JanuaPort/januaport#1726 (Sofortstart, Läuferteil): zwei neue Teile am Pipe-Schema, beide nur Läufer → Client.
// Das optionale Feld `fernstart` (bool, nur true) im Zustand zeigt dauerhaft, dass die geladene Konfiguration
// „fern“ sagt; die Nachricht `hinweis{code:"fernstart"}` meldet einen einzelnen Start. Beides trägt keinen Pin,
// keinen Titel und keinen Text: Der Hinweis auf dem Bildschirm ist fest im Bedienfeld.

const zustandKopf = `{"type":"zustand","zustand":"arbeitet","test":false,"netz":true,"beschaeftigt":false,"setups":[]`

func TestPipeFernstartImZustand(t *testing.T) {
	m, err := DecodeServer([]byte(zustandKopf + `,"fernstart":true}`))
	if err != nil || !m.Fernstart {
		t.Fatal(m, err)
	}
	m, err = DecodeServer([]byte(zustandKopf + `}`))
	if err != nil || m.Fernstart {
		t.Fatal("Zustand ohne Feld trägt Fernstart", m, err)
	}
	// Mit Freigabe des Folgelaufs zusammen gültig.
	if _, err = DecodeServer([]byte(zustandKopf + `,"fernstart":true,"folgelauf":{"app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00Z"}}`)); err != nil {
		t.Fatal(err)
	}
}

// Ohne Fernstart bleibt der Zustand bytegleich zu früher: kein neuer Schlüssel im Draht.
func TestPipeZustandOhneFernstartBleibtBytegleich(t *testing.T) {
	var w bytes.Buffer
	if err := WriteFrame(&w, Message{Type: "zustand", Zustand: "arbeitet", Netz: true}); err != nil {
		t.Fatal(err)
	}
	raw, _ := ReadFrame(&w)
	const want = `{"beschaeftigt":false,"netz":true,"setups":[],"test":false,"type":"zustand","zustand":"arbeitet"}`
	if string(raw) != want {
		t.Fatalf("%s", raw)
	}
	w.Reset()
	if err := WriteFrame(&w, Message{Type: "zustand", Zustand: "arbeitet", Netz: true, Fernstart: true}); err != nil {
		t.Fatal(err)
	}
	raw, _ = ReadFrame(&w)
	const withField = `{"beschaeftigt":false,"fernstart":true,"netz":true,"setups":[],"test":false,"type":"zustand","zustand":"arbeitet"}`
	if string(raw) != withField {
		t.Fatalf("%s", raw)
	}
}

func TestPipeFernstartStreng(t *testing.T) {
	for name, v := range map[string]string{
		"false":        `false`,
		"null":         `null`,
		"zeichenkette": `"true"`,
		"zahl":         `1`,
		"objekt":       `{}`,
		"liste":        `[true]`,
	} {
		if _, err := DecodeServer([]byte(zustandKopf + `,"fernstart":` + v + `}`)); err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	if _, err := DecodeServer([]byte(zustandKopf + `,"fernstart":true,"fernstart":true}`)); err == nil {
		t.Error("doppeltes Feld angenommen")
	}
	if _, err := DecodeServer([]byte(zustandKopf + `,"Fernstart":true}`)); err == nil {
		t.Error("Großschreibung angenommen")
	}
	// Das Feld gehört nur zum Zustand, in Serverrichtung.
	for _, s := range []string{
		`{"type":"fehler","code":"abgewiesen","fernstart":true}`,
		`{"type":"frage_weg","id":"x","fernstart":true}`,
		`{"type":"hinweis","code":"fernstart","fernstart":true}`,
		`{"type":"frage","id":"q1","titel":"Demo","text":"Fortfahren?","optionen":["Ja","Nein"],"frist_s":5,"fernstart":true}`,
	} {
		if _, err := DecodeServer([]byte(s)); err == nil {
			t.Errorf("Fernstart an fremder Nachricht: %s", s)
		}
	}
	if _, err := DecodeClient([]byte(zustandKopf + `,"fernstart":true}`)); err == nil {
		t.Error("Zustand mit Fernstart vom Client angenommen")
	}
	if _, err := DecodeClient([]byte(`{"type":"status","fernstart":true}`)); err == nil {
		t.Error("status mit Fernstart angenommen")
	}
}

func TestPipeHinweisFernstart(t *testing.T) {
	m, err := DecodeServer([]byte(`{"type":"hinweis","code":"fernstart"}`))
	if err != nil || m.Type != "hinweis" || m.Code != "fernstart" {
		t.Fatal(m, err)
	}
	var w bytes.Buffer
	if err = WriteFrame(&w, Message{Type: "hinweis", Code: "fernstart"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := ReadFrame(&w)
	if string(raw) != `{"code":"fernstart","type":"hinweis"}` {
		t.Fatalf("%s", raw)
	}
}

func TestPipeHinweisStreng(t *testing.T) {
	for name, s := range map[string]string{
		"andererCode":    `{"type":"hinweis","code":"ablehnung"}`,
		"leererCode":     `{"type":"hinweis","code":""}`,
		"grossgeschr":    `{"type":"hinweis","code":"Fernstart"}`,
		"codeFehlt":      `{"type":"hinweis"}`,
		"codeNull":       `{"type":"hinweis","code":null}`,
		"codeZahl":       `{"type":"hinweis","code":1}`,
		"mitPin":         `{"type":"hinweis","code":"fernstart","pin":"demo"}`,
		"mitTitel":       `{"type":"hinweis","code":"fernstart","titel":"Demo"}`,
		"mitText":        `{"type":"hinweis","code":"fernstart","text":"Lauf"}`,
		"mitId":          `{"type":"hinweis","code":"fernstart","id":"x"}`,
		"doppelterCode":  `{"type":"hinweis","code":"fernstart","code":"fernstart"}`,
		"folgedokument":  `{"type":"hinweis","code":"fernstart"} {}`,
		"typGross":       `{"type":"Hinweis","code":"fernstart"}`,
		"zuLangerCode":   `{"type":"hinweis","code":"` + strings.Repeat("a", 5000) + `"}`,
		"mitFolgelauf":   `{"type":"hinweis","code":"fernstart","folgelauf":{"app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00Z"}}`,
		"mitZustandfeld": `{"type":"hinweis","code":"fernstart","zustand":"arbeitet"}`,
	} {
		if _, err := DecodeServer([]byte(s)); err == nil {
			t.Errorf("%s: angenommen: %s", name, s)
		}
	}
	// Nur Richtung Client; der Client sendet nie einen Hinweis.
	if _, err := DecodeClient([]byte(`{"type":"hinweis","code":"fernstart"}`)); err == nil {
		t.Error("Hinweis in Clientrichtung angenommen")
	}
}

func TestPipeHinweisSchreibenPrueftDasSchema(t *testing.T) {
	for name, m := range map[string]Message{
		"andererCode": {Type: "hinweis", Code: "ablehnung"},
		"ohneCode":    {Type: "hinweis"},
	} {
		var w bytes.Buffer
		if err := WriteFrame(&w, m); err == nil {
			t.Errorf("%s: geschrieben: %s", name, w.String())
		}
	}
}
