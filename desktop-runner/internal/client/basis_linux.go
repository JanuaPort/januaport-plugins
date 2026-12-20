package client

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

type basisManifest struct {
	Index   string    `json:"index"`
	Config  string    `json:"config"`
	SHA     string    `json:"tar_sha256"`
	Version string    `json:"script_runner_version"`
	Created time.Time `json:"erstellt"`
}

var basisVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// LoadBasis meldet mit geladen, ob die Laufzeit das Archiv neu importiert hat.
// LoadBasis läuft unter runner.lock. Die Herkunft prüft die Release-Strecke.
// Der private, sofort ausgehängte Deskriptor schützt auch gegen Überschreiben
// der Quelldatei während der Prüfung (JanuaPort/januaport#2068 T2).
func (d *DockerExecutor) LoadBasis(ctx context.Context, stateDir, archive, metadata string) (geladen bool, err error) {
	var b basisManifest
	f, err := os.Open(metadata)
	if err != nil {
		return false, ErrHash
	}
	defer func() { _ = f.Close() }()
	if !basisJSON(f, &b) || !sandboxDigest.MatchString(b.Index) || !sandboxDigest.MatchString(b.Config) || !basisVersion.MatchString(b.Version) || b.Created.IsZero() {
		return false, ErrHash
	}
	src, err := os.Open(archive)
	if err != nil {
		return false, ErrHash
	}
	defer func() { _ = src.Close() }()
	tmp, err := os.CreateTemp(stateDir, "basis-*")
	if err != nil {
		return false, ErrRuntime
	}
	defer func() { _ = tmp.Close() }()
	if os.Remove(tmp.Name()) != nil {
		return false, ErrRuntime
	}
	h := sha256.New()
	if _, err = io.Copy(io.MultiWriter(tmp, h), src); err != nil || hex.EncodeToString(h.Sum(nil)) != b.SHA {
		return false, ErrHash
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil || !basisTags(tmp, b.Version) {
		return false, ErrHash
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return false, ErrRuntime
	}

	runtime, err := d.detectRuntime(ctx)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, 900*time.Second)
	defer cancel()
	// Eine leere Liste unterscheidet einen fehlenden Tag vom Laufzeitfehler.
	ref := sandboxRepository + ":" + b.Version
	raw, err := d.CLI.Call(ctx, nil, "image", "ls", "--quiet", "--no-trunc", ref)
	if err != nil {
		return false, ErrRuntime
	}
	bestand := strings.TrimSpace(string(raw))
	previous := localImageID(bestand, runtime.podman)
	if previous == "" && bestand != "" {
		return false, ErrRuntime
	}
	if previous == b.Index || previous == b.Config {
		return false, nil
	}

	_, loadErr := d.CLI.Call(ctx, tmp, "load")
	var id string
	if loadErr == nil {
		raw, err = d.CLI.Call(ctx, nil, "image", "inspect", "--format", "{{.Id}}", ref)
		if err == nil {
			id = localImageID(strings.TrimSpace(string(raw)), runtime.podman)
			if id == b.Index || id == b.Config {
				return true, nil
			}
		}
	}
	// Auch bei abgebrochenem Import die alte Zuordnung wiederherstellen.
	// Ohne vollständige fremde ID ist keine gezielte Entfernung möglich.
	cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	if id != "" && id != previous {
		_, err = d.CLI.Call(cleanup, nil, "image", "rm", id)
	}
	if previous != "" && previous != id {
		if _, tagErr := d.CLI.Call(cleanup, nil, "tag", previous, ref); tagErr != nil {
			return false, ErrRuntime
		}
	}
	if loadErr != nil || err != nil || id == "" {
		return false, ErrRuntime
	}
	return false, ErrHash
}

func basisJSON(r io.Reader, v any) bool {
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(raw) > limit {
		return false
	}
	// Mehrdeutige Schlüssel könnten je nach Archivleser andere Tags setzen.
	_, err = canonical(raw)
	return err == nil && json.Unmarshal(raw, v) == nil
}

// Ein docker save des Release-Tags enthält genau ein Image. Docker und
// Podman können unterschiedliche Verzeichnisse desselben Archivs auswerten.
func basisTags(r io.Reader, version string) bool {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return false
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	ref := sandboxRepository + ":" + version
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			// Auch den gzip-Abschluss prüfen, kein zweites Archiv hinter dem Ende.
			n, err := io.Copy(io.Discard, gz)
			return err == nil && n == 0 && seen["manifest.json"]
		}
		if err != nil {
			return false
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg || path.Clean(hdr.Name) != hdr.Name || strings.HasPrefix(hdr.Name, "/") || strings.HasPrefix(hdr.Name, "../") || seen[hdr.Name] {
			return false
		}
		seen[hdr.Name] = true
		switch hdr.Name {
		case "manifest.json":
			var images []struct{ RepoTags []string }
			if !basisJSON(tr, &images) || len(images) != 1 || len(images[0].RepoTags) != 1 || images[0].RepoTags[0] != ref {
				return false
			}
		case "index.json":
			var idx struct {
				Manifests []struct{ Annotations map[string]string }
			}
			if !basisJSON(tr, &idx) || len(idx.Manifests) != 1 {
				return false
			}
			a := idx.Manifests[0].Annotations
			if name := a["io.containerd.image.name"]; name != "" && name != ref {
				return false
			}
			if tag := a["org.opencontainers.image.ref.name"]; tag != "" && tag != version && tag != ref {
				return false
			}
		case "repositories":
			var repos map[string]map[string]string
			if !basisJSON(tr, &repos) || len(repos) != 1 || len(repos[sandboxRepository]) != 1 || repos[sandboxRepository][version] == "" {
				return false
			}
		}
	}
}
