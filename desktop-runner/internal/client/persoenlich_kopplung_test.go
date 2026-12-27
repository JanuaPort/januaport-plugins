package client

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A12c (#2136, SEC-R4): Eine lesbare Kopplung wird als solche erkannt und bleibt Byte für Byte stehen. Der öffentliche
// Schlüssel gehört dazu: Ohne ihn scheitert schon das Lesen, und der Riegel in NewPersoenlich wird nie erreicht.
func TestPersoenlichLaesstLesbareKopplungStehen(t *testing.T) {
	root := t.TempDir()
	st, err := OpenState(root, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Save("credential", Credential{Trust: Trust{URL: "https://anlage.example"}, DeviceID: "gekoppelt", Token: "jnpt_synthetic", Pubkey: make([]byte, 32)}); err != nil {
		t.Fatal(err)
	}
	var lesbar Credential
	if err = st.Load("credential", &lesbar); err != nil {
		t.Fatal("Prüfstand blind, die Kopplung ist nicht lesbar:", err)
	}
	vorher, err := os.ReadFile(filepath.Join(root, "credential"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewPersoenlich(PersoenlichConfig{Oeffnen: func() (*State, error) { return OpenState(root, testCipher{}) }})
	if !errors.Is(err, ErrGekoppelt) {
		t.Error("Kopplung nicht erkannt:", err)
	}
	nachher, err := os.ReadFile(filepath.Join(root, "credential"))
	if err != nil || !bytes.Equal(vorher, nachher) {
		t.Fatal("Kopplung verändert oder gelöscht:", err)
	}
}
