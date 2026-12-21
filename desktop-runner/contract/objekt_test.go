package contract_test

import (
	"os"
	"testing"
)

func TestObjektVertrag7(t *testing.T) {
	for name, want := range map[string]string{
		"anfrage":      `{"ablage":"lager","schluessel":"eingang/a.csv","richtung":"lesen"}`,
		"antwort":      `{"transfer_id":"00112233445566778899aabbccddeeff","laenge":5,"methode":"GET","url":"https://bucket.example.invalid/lager/eingang/a.csv?X-Amz-Expires=120","kopf":{"If-Match":"\"5d41402abc4b2a76b9719d911017c592\"","Range":"bytes=0-4"},"gueltig_bis":"2026-12-21T15:02:00Z"}`,
		"antwort_leer": `{"transfer_id":"00112233445566778899aabbccddeeff","laenge":0}`,
		"ergebnis":     `{"transfer_id":"00112233445566778899aabbccddeeff","status":"ok","bytes":5,"sha256":"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"}`,
	} {
		b, err := os.ReadFile("golden-v7/objekt_url_" + name + ".json")
		if err != nil || string(b) != want {
			t.Error(name, err)
		}
	}
}
