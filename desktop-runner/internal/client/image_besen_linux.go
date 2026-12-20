package client

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

var imageTag = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`)
var containerShortID = regexp.MustCompile(`^[a-f0-9]{12,64}$`)

func imageFilesystem(root string) (uint64, uint64, error) {
	var s unix.Statfs_t
	if err := unix.Statfs(root, &s); err != nil {
		return 0, 0, err
	}
	return s.Bavail * uint64(s.Bsize), s.Blocks * uint64(s.Bsize), nil
}

func (d *DockerExecutor) imagePressure(ctx context.Context) (bool, bool, error) {
	raw, err := d.CLI.Call(ctx, nil, "info", "--format", "{{json .}}")
	if err != nil {
		return false, false, err
	}
	runtime, err := parseContainerRuntime(raw)
	if err != nil {
		return false, false, err
	}
	var info struct {
		DockerRootDir string
		Store         struct{ GraphRoot string }
	}
	if json.Unmarshal(raw, &info) != nil {
		return false, false, ErrRuntime
	}
	root := info.DockerRootDir
	if runtime.podman {
		root = info.Store.GraphRoot
	}
	space := d.imageSpace
	if space == nil {
		space = imageFilesystem
	}
	// Bei unbekannter Belegung bleibt die normale Frist bestehen.
	if !filepath.IsAbs(root) {
		return runtime.podman, false, nil
	}
	free, total, err := space(root)
	return runtime.podman, err == nil && total > 0 && (free < 1<<30 || float64(free) < float64(total)/20), nil
}

func localImageID(id string, podman bool) string {
	if podman && len(id) == 64 {
		id = "sha256:" + id
	}
	if !sandboxDigest.MatchString(id) {
		return ""
	}
	return id
}

func (d *DockerExecutor) labelledImages(ctx context.Context, podman bool) (map[string]bool, error) {
	raw, err := d.CLI.Call(ctx, nil, "ps", "--all", "--quiet", "--filter", "label=ai.januaport.run")
	if err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, cid := range strings.Fields(string(raw)) {
		if !containerShortID.MatchString(cid) {
			return nil, ErrRuntime
		}
		out, err := d.CLI.Call(ctx, nil, "container", "inspect", "--format", "{{.Image}}", cid)
		id := localImageID(strings.TrimSpace(string(out)), podman)
		if err != nil || id == "" {
			return nil, ErrRuntime
		}
		keep[id] = true
	}
	return keep, nil
}

type storedImage struct {
	ID                    string
	RepoDigests, RepoTags []string
}

func (img storedImage) removableRefs(keep map[string]bool) []string {
	var refs []string
	for _, ref := range img.RepoDigests {
		repo, digest, ok := strings.Cut(ref, "@")
		if !ok || !sandboxDigest.MatchString(digest) {
			continue
		}
		if keep[digest] {
			return nil
		}
		if repo == sandboxRepository {
			refs = append(refs, ref)
		}
	}
	for _, ref := range img.RepoTags {
		if tag, ok := strings.CutPrefix(ref, sandboxRepository+":"); ok && imageTag.MatchString(tag) {
			refs = append(refs, ref)
		}
	}
	return refs
}

func protectedDigests(m Manifest) map[string]bool {
	keep := map[string]bool{}
	for _, p := range m.Pins {
		if p.Sandbox != nil {
			keep[p.Sandbox.Image] = true
			if config := p.Sandbox.configDigest(m.Contract); config != "" {
				keep[config] = true
			}
		}
		if p.Container != nil {
			_, digest, _ := strings.Cut(p.Container.Image, "@")
			keep[digest] = true
		}
	}
	return keep
}

// Der serielle Takt übergibt das zuletzt erfolgreich synchronisierte Manifest.
// Bei unvollständiger Bestandsaufnahme findet kein Löschversuch statt.
func (e *Engine) sweepImages(ctx context.Context, m Manifest, now time.Time) {
	d, ok := e.Container.(*DockerExecutor)
	if !ok || !e.runMu.TryLock() {
		return
	}
	defer e.runMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	podman, urgent, err := d.imagePressure(ctx)
	if err != nil {
		return
	}
	used, err := d.labelledImages(ctx, podman)
	if err != nil {
		return
	}
	raw, err := d.CLI.Call(ctx, nil, "image", "ls", "--quiet", "--no-trunc")
	if err != nil {
		return
	}
	keep := protectedDigests(m)
	seen := map[string]time.Time{}
	var remove []string
	for _, key := range strings.Fields(string(raw)) {
		id := localImageID(key, podman)
		if id == "" {
			return
		}
		if _, exists := seen[id]; exists {
			continue
		}
		last, known := e.imageUse[id]
		if !known || used[id] {
			last = now
		}
		seen[id] = last
		if keep[id] || used[id] || (!urgent && now.Sub(last) < 24*time.Hour) {
			continue
		}
		out, err := d.CLI.Call(ctx, nil, "image", "inspect", key)
		var images []storedImage
		if err != nil || json.Unmarshal(out, &images) != nil || len(images) != 1 || localImageID(images[0].ID, podman) != id {
			return
		}
		remove = append(remove, images[0].removableRefs(keep)...)
	}
	e.imageUse = seen
	for _, ref := range remove {
		if ctx.Err() != nil {
			return
		}
		_, _ = d.CLI.Call(ctx, nil, "image", "rm", ref)
	}
}
