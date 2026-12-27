package setupwin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

func zustandsOrdner(t *testing.T) (Zustand, *client.State) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "desktop-runner")
	st, err := client.OpenState(root, platform.DPAPI{})
	if err != nil {
		t.Fatal(err)
	}
	return Zustand{Root: root}, st
}

func schreibe(t *testing.T, pfad, inhalt string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pfad, []byte(inhalt), 0o600); err != nil {
		t.Fatal(err)
	}
}

// X3: keine Zugangsdatei heißt persönlich, unlesbare heißt Roboter.
func TestWindowsX3Rechner(t *testing.T) {
	z, st := zustandsOrdner(t)
	pruefe := func(fall string, want setup.Rechner) {
		t.Helper()
		if got, err := z.Rechner(); err != nil || got != want {
			t.Error(fall, got, err)
		}
	}
	pruefe("ohne Datei", setup.Persoenlich)
	// Wie nach Kopplung oder Anmeldung: Ohne Schlüssel der Anlage gilt die Datei als unlesbar.
	cred := client.Credential{Trust: client.Trust{URL: "https://anlage.example"}, DeviceID: "d", Token: "jnpt_synthetisch",
		Pubkey: make([]byte, 32)}
	if err := st.Save("credential", cred); err != nil {
		t.Fatal(err)
	}
	pruefe("gekoppelt", setup.Roboter)
	cred.Personal = true
	if err := st.Save("credential", cred); err != nil {
		t.Fatal(err)
	}
	pruefe("persönlich", setup.Persoenlich)
	schreibe(t, filepath.Join(z.Root, "credential"), "unlesbar")
	pruefe("unlesbar", setup.Roboter)
}

func TestWindowsOffeneErgebnisse(t *testing.T) {
	z, st := zustandsOrdner(t)
	if got := z.Offen(); got != setup.OffenNein {
		t.Error("leer", got)
	}
	if err := st.Append(client.Result{RunKey: "k"}); err != nil {
		t.Fatal(err)
	}
	if got := z.Offen(); got != setup.OffenJa {
		t.Error("mit Ergebnis", got)
	}
	schreibe(t, filepath.Join(z.Root, "journal"), "unlesbar")
	if got := z.Offen(); got != setup.OffenUnbekannt {
		t.Error("unlesbar", got)
	}
	if got := (Zustand{Root: filepath.Join(t.TempDir(), "fehlt")}).Offen(); got != setup.OffenNein {
		t.Error("ohne Ordner", got)
	}
}

// W5/W6: Widerrufen geht auch mit unlesbarem Zustand, folgt keinem Verweis und lässt keine Zugangsdatei zurück.
func TestWindowsWiderrufen(t *testing.T) {
	z, _ := zustandsOrdner(t)
	fremd := t.TempDir()
	schreibe(t, filepath.Join(fremd, "bleibt"), "x")
	schreibe(t, filepath.Join(z.Root, "credential"), "unlesbar")
	schreibe(t, filepath.Join(z.Root, "journal"), "unlesbar")
	if err := os.MkdirAll(filepath.Join(z.Root, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(z.Root, "tmp", "verweis"), fremd)
	if da, err := z.ZugangGespeichert(); err != nil || !da {
		t.Fatal("vorher", da, err)
	}
	if err := z.Widerrufen(); err != nil {
		t.Fatal(err)
	}
	if da, err := z.ZugangGespeichert(); err != nil || da {
		t.Error("nachher", da, err)
	}
	if _, err := os.Lstat(z.Root); !os.IsNotExist(err) {
		t.Error("Zustand übrig", err)
	}
	if _, err := os.Stat(filepath.Join(fremd, "bleibt")); err != nil {
		t.Error("Ziel eines Verweises berührt", err)
	}
}
