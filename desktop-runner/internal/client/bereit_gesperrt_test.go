package client

import (
	"errors"
	"testing"
)

// #2074: Ein gesperrter Server-Läufer lehnt jeden Lauf ab und darf deshalb
// nicht „bereit“ melden, sonst greift der Alarm „nicht bereit“ nie.
func TestBereitschaftBeachtetSperre(t *testing.T) {
	server := func(gesperrt bool) *Engine {
		d := &DockerExecutor{}
		d.blocked.Store(gesperrt)
		cfg := Config{Contract: ServerContract}
		cfg.Device.Kind = "server"
		cfg.StartPolicy.Mode = "always"
		return &Engine{API: &API{contract: ServerContract}, Container: d, bundle: Bundle{Manifest: ManifestState{Envelope: SignedManifest{Manifest: []byte(`{}`)}}, Config: cfg}}
	}
	windows := func() *Engine {
		cfg := Config{Contract: WindowsContract}
		cfg.StartPolicy.Mode = "always"
		return &Engine{bundle: Bundle{Manifest: ManifestState{Envelope: SignedManifest{Manifest: []byte(`{}`)}}, Config: cfg}, Session: func() (Session, error) { return Session{}, errors.New("keine Sitzung") }}
	}
	for _, tc := range []struct {
		name   string
		engine *Engine
		want   bool
	}{
		{"Server ungesperrt", server(false), true},
		{"Server gesperrt", server(true), false},
		{"Windows ohne Sitzung", windows(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.engine.isReady(); got != tc.want {
				t.Fatalf("isReady() = %v, erwartet %v", got, tc.want)
			}
		})
	}
}
