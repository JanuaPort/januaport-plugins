package setupwin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// Zustand ist der Zustandsordner des Läufers (platform.Root). Gelesen wird nur über den Reader, der nichts verändert.
type Zustand struct {
	Root string
	Env  client.EnvSchutz // nil: die Rechte unter envs löst platform.EnvSchutz
}

func (z Zustand) lesen(name string, v any) error {
	r, err := client.NewReader(z.Root, platform.DPAPI{})
	if err != nil {
		return err
	}
	return r.Load(name, v)
}

// Rechner: Keine Zugangsdatei heißt persönlich, eine unlesbare heißt Roboter.
func (z Zustand) Rechner() (setup.Rechner, error) {
	var c client.Credential
	switch err := z.lesen("credential", &c); {
	case errors.Is(err, fs.ErrNotExist):
		return setup.Persoenlich, nil
	case err == nil && c.Personal:
		return setup.Persoenlich, nil
	}
	return setup.Roboter, nil
}

func (z Zustand) Offen() setup.Offen {
	var j client.Journal
	switch err := z.lesen("journal", &j); {
	case errors.Is(err, fs.ErrNotExist):
		return setup.OffenNein
	case err != nil:
		return setup.OffenUnbekannt
	case len(j.Results) > 0 || j.Marker != nil:
		return setup.OffenJa
	}
	return setup.OffenNein
}

func (z Zustand) Widerrufen() error {
	env := z.Env
	if env == nil {
		env = platform.EnvSchutz{}
	}
	return client.Widerrufen(z.Root, env)
}

func (z Zustand) ZugangGespeichert() (bool, error) {
	if !filepath.IsAbs(z.Root) {
		return false, errPfad
	}
	_, err := os.Lstat(filepath.Join(z.Root, "credential"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
