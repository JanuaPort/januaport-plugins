package client

import (
	"context"
	"path/filepath"
)

// ServerHeartbeat verbindet vor dem Start die Laufzeitprüfung und die
// optionale Messung. Beide verwenden dieselbe info-Antwort.
func (a *API) ServerHeartbeat(l LocalLimits, d *DockerExecutor, state string) {
	a.limits = l
	a.runtimeProbe = func(ctx context.Context, messen bool) (string, *plattenstand, error) {
		info, err := d.detectRuntime(ctx)
		if err != nil || !messen {
			return info.mode, nil, err
		}
		return info.mode, d.plattenstand(info.imageRoot, state), nil
	}
}

func (d *DockerExecutor) diskSpace(root string) (uint64, uint64, error) {
	if !filepath.IsAbs(root) {
		return 0, 0, ErrRuntime
	}
	if d.imageSpace != nil {
		return d.imageSpace(root)
	}
	return imageFilesystem(root)
}

func (d *DockerExecutor) plattenstand(images, state string) *plattenstand {
	const maxBytes = 1<<53 - 1
	p := &plattenstand{Gesperrt: "nein"}
	if d.Blocked() {
		p.Gesperrt = "ja"
	}
	for _, b := range []struct{ name, path string }{{"images", images}, {"zustand", state}, {"libs", d.LibsDir}} {
		free, total, err := d.diskSpace(b.path)
		if err != nil || total == 0 || total > maxBytes || free > total {
			continue
		}
		// Dateisysteme können identisch sein. Nur einen Bereich zählen.
		if len(p.Platte) == 0 || b.name == "zustand" {
			p.Belegt = total - free
		}
		p.Platte = append(p.Platte, plattenbereich{b.name, free, total})
	}
	if len(p.Platte) == 0 {
		return nil
	}
	return p
}
