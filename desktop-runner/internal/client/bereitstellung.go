package client

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

type preparedImage struct {
	id     string
	podman bool
}

func (d *DockerExecutor) prepareContainer(ctx context.Context, p Pin) (preparedImage, error) {
	if err := validateContainerPin(p); err != nil {
		return preparedImage{}, err
	}
	if d.Blocked() {
		return preparedImage{}, ErrRuntime
	}
	runtime, err := d.detectRuntime(ctx)
	if err != nil {
		return preparedImage{}, err
	}
	return d.prepareImage(ctx, p.Container.Image, runtime.podman)
}

// Die Registry-Referenz bezeichnet das Manifest. Nur die lokale ID aus
// derselben Inspektion wie die RepoDigests darf an run gehen.
func (d *DockerExecutor) prepareImage(ctx context.Context, ref string, podman bool) (preparedImage, error) {
	ctx, cancel := context.WithTimeout(ctx, 900*time.Second)
	defer cancel()
	inspect := func() ([]byte, error) {
		return d.CLI.Call(ctx, nil, "image", "inspect", "--format", "{{.Id}} {{.RepoDigests}}", ref)
	}
	raw, err := inspect()
	if err != nil && ctx.Err() == nil {
		if _, err = d.CLI.Call(ctx, nil, "pull", ref); err == nil {
			raw, err = inspect()
		}
	}
	if ctx.Err() != nil {
		return preparedImage{}, ctx.Err()
	}
	if err != nil {
		return preparedImage{}, ErrRuntime
	}
	id, repos, ok := strings.Cut(strings.TrimSpace(string(raw)), " ")
	// Podman gibt die vollständige ID auch ohne Algorithmus aus.
	if podman && len(id) == 64 {
		id = "sha256:" + id
	}
	_, digest, _ := strings.Cut(ref, "@sha256:")
	if !ok || !sandboxDigest.MatchString(id) || !strings.HasPrefix(repos, "[") || !strings.HasSuffix(repos, "]") || !repoDigestMatches([]byte(repos), digest) {
		return preparedImage{}, ErrHash
	}
	return preparedImage{id, podman}, nil
}

func preparationFailure(r Result, err error) Result {
	if r.MountedSecretNames != nil && errors.Is(err, ErrHash) {
		return refused(r, ErrHash)
	}
	r = refused(r, ErrRuntime)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		r.Log = "Image-Bereitstellung nach 900 Sekunden abgebrochen."
	case errors.Is(err, ErrHash):
		r.Log = "Lokales Image passt nicht zum freigegebenen Digest"
	}
	return r
}

// T4: Kein zweiter Claim (der könnte einen anderen Job reservieren).
// Der Heartbeat liefert Stornos, jobs/start entscheidet zuletzt atomar.
func (e *Engine) recheckStart(ctx context.Context, r Result, p Pin, deadline time.Time) error {
	h, err := e.API.heartbeat(ctx, Heartbeat{e.API.Contract(), e.isReady(), e.Version, r.ManifestSeq}, false)
	if err != nil || slices.Contains(h.Cancel, r.Key()) {
		return ErrRuntime
	}
	signed, err := e.API.Manifest(ctx)
	if err != nil {
		return manifestFetchError("Startprüfung", err)
	}
	m, err := e.verifyCurrentManifest(signed, e.view())
	if err != nil {
		logManifest("Startprüfung Signatur oder Inhalt")
		return ErrManifest
	}
	if m.Seq < max(h.ManifestSeqCurrent, r.ManifestSeq) {
		logManifest("Startprüfung Sequenz")
		return ErrManifest
	}
	if !pinCurrent(m, p) {
		logManifest("Startprüfung Pin")
		return ErrManifest
	}
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return ErrRuntime
	}
	return ctx.Err()
}

// Unter runMu. Pro lokaler ID nur die letzte Nutzung bis zum Laufende.
func (e *Engine) noteImageUse(id string, now time.Time) {
	if e.imageUse == nil {
		e.imageUse = make(map[string]time.Time)
	}
	e.imageUse[id] = now
}
