package client

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// EnvSchutz setzt und löst die Rechte einer fertigen Umgebung envs/<key> (#1780). Die Umsetzung liegt am OS-Rand
// (platform: die Person schreibt nicht und legt nichts an). State.Envs == nil heißt kein OS-Schutz (Linux-Server, Tests).
type EnvSchutz interface {
	Setzen(dir string) error
	Aufheben(dir string) error
}

// envOrdner liefert die echten Ordner unter root/envs. Verweise zählen nie, denn Rechte auf einem Verweis träfen
// sein Ziel; ist envs selbst ein Verweis oder fehlt, ist die Liste leer.
func envOrdner(root string) ([]string, error) {
	area := filepath.Join(root, "envs")
	if !isPlainDir(area) {
		return nil, nil
	}
	entries, err := os.ReadDir(area)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, entry := range entries {
		if entry.Type() == fs.ModeDir {
			dirs = append(dirs, filepath.Join(area, entry.Name()))
		}
	}
	return dirs, nil
}

// schutzSetzen holt die Rechte an allen Umgebungen mit gültigem Schlüssel nach: nach einem Abbruch zwischen
// Umbenennen und Rechten und für den Bestand der alten Fassung.
func schutzSetzen(root string, g EnvSchutz) error {
	if g == nil {
		return nil
	}
	dirs, err := envOrdner(root)
	for _, dir := range dirs {
		if validEnvKey(filepath.Base(dir)) {
			err = errors.Join(err, g.Setzen(dir))
		}
	}
	return err
}

// SchutzAufheben stellt den Vollzugriff auf alle Umgebungen wieder her (Widerruf, Deinstallation). Zum Löschen reichen
// die gesetzten Rechte; das Lösen davor fängt ab, was ein Skript an ihnen verschärft hat. Es trifft auch fremde Namen.
func SchutzAufheben(root string, g EnvSchutz) error {
	if g == nil {
		return nil
	}
	dirs, err := envOrdner(root)
	for _, dir := range dirs {
		err = errors.Join(err, g.Aufheben(dir))
	}
	return err
}

// envSchutzSetzen und envSchutzAufheben treffen genau einen Ordner; Fehlendes und Verweise bleiben unberührt.
func (s *State) envSchutzSetzen(dir string) error {
	if s.Envs == nil {
		return nil
	}
	return s.Envs.Setzen(dir)
}

func (s *State) envSchutzAufheben(dir string) error {
	if s.Envs == nil || !isPlainDir(dir) {
		return nil
	}
	return s.Envs.Aufheben(dir)
}
