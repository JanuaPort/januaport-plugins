package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/libs"
	"golang.org/x/sys/unix"
)

// Nur geprüfte Paketbytes, auch bei bereits vorhandenem Cache-Eintrag.
type wheelSource map[string][]byte

// Der asynchrone Manager liefert den Grund, die Quelle den letzten Dateinamen.
type trackedSource struct {
	libs.Source
	last string
}

func (s *trackedSource) Fetch(ctx context.Context, file string, dst io.Writer, max int64) error {
	s.last = file
	return s.Source.Fetch(ctx, file, dst, max)
}

func (s wheelSource) Fetch(ctx context.Context, file string, dst io.Writer, max int64) error {
	data := s["wheels/"+file]
	if int64(len(data)) > max {
		return ErrManifest
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := dst.Write(data)
	return err
}

func wheelPlan(files map[string][]byte) (libs.Plan, string, error) {
	var names []string
	for path := range files {
		if name, ok := strings.CutPrefix(path, "wheels/"); ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	plan, err := libs.NewPlan(files["requirements.lock"], names)
	if err != nil {
		// NewPlan nennt den Grund, aber keine Dateinamen. Auch bei langen
		// Listen nur den betroffenen Namen in den Ergebnisrahmen übernehmen.
		name := "requirements.lock"
		lock, lockErr := libs.ParseLock(files["requirements.lock"])
		used := map[string]bool{}
		for _, n := range names {
			name = n
			w, e := libs.ParseWheelName(n)
			if e != nil || lockErr != nil || used[w.Name] || !slices.ContainsFunc(lock.Entries, func(entry libs.Entry) bool {
				return entry.Name == w.Name && strings.EqualFold(entry.Version, w.Version)
			}) {
				break
			}
			used[w.Name] = true
		}
		return plan, "", fmt.Errorf("%.255q (requirements.lock): %w", name, err)
	}
	var binding strings.Builder
	for _, w := range plan.Wheels {
		if w.Entry.Name == "pip" || w.Entry.Name == "ensurepip" {
			return plan, "", fmt.Errorf("%s: Paketinstallation gesperrt", w.File)
		}
		digest := sum(files["wheels/"+w.File])
		if !slices.Contains(w.Entry.Hashes, digest) {
			return plan, "", fmt.Errorf("%s: SHA-256 stimmt nicht mit requirements.lock überein", w.File)
		}
		fmt.Fprintln(&binding, w.File, digest)
	}
	return plan, sum([]byte(binding.String())), nil
}

func (d *DockerExecutor) prepareWheels(ctx context.Context, cipher Cipher, files map[string][]byte) (wheelMount, func(), error) {
	plan, binding, err := wheelPlan(files)
	if err != nil {
		return wheelMount{}, nil, err
	}
	cache := wheelCache{dir: d.LibsDir, cipher: cipher, binding: binding}
	hash := plan.Lock.Hash
	release, err := cache.Acquire(hash)
	if err != nil {
		if err = cache.Ensure(ctx, plan, wheelSource(files)); err == nil {
			release, err = cache.Acquire(hash)
		}
	}
	if err != nil {
		var failure *wheelFailure
		if errors.As(err, &failure) {
			return wheelMount{}, nil, failure
		}
		if parent, ok := err.(writableCacheParent); ok {
			return wheelMount{}, nil, parent
		}
		return wheelMount{}, nil, errors.New("libs: Bibliothekscache nicht verfügbar oder ungültig")
	}
	return wheelMount{d.LibsDir, hash}, release, nil
}

type wheelFailure struct{ file, reason string }

func (e *wheelFailure) Error() string {
	return e.file + ": Entpacken oder Prüfung fehlgeschlagen (" + e.reason + ")"
}

// P1a veröffentlicht zunächst privat mit 0555/0444. Nur der Läufer
// benötigt die abweichenden Host-Modi und das an sein Gerät gebundene Siegel.
func unpackWheels(ctx context.Context, tmp string, plan libs.Plan, source libs.Source) (string, error) {
	src := &trackedSource{Source: source}
	ready := filepath.Join(tmp, "ready")
	if err := os.Mkdir(ready, 0700); err != nil {
		return "", err
	}
	lim := libs.DefaultLimits
	lim.MaxFileBytes = 256 << 20
	lim.MaxLockBytes = 512 << 20
	manager, err := libs.Open(ready, filepath.Join(tmp, "stage"), lim, slog.New(slog.DiscardHandler))
	if err != nil {
		return "", err
	}
	defer manager.Close()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		state := manager.Ensure(plan, src)
		switch state.Status {
		case libs.StatusReady:
			return manager.Path(plan.Lock.Hash), nil
		case libs.StatusFailed:
			return "", &wheelFailure{src.last, state.Reason}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
		}
	}
}

// V3 prüft den Quellmount je Lauf erneut, auch nach einem Cache-Treffer.
// Die Prüfung im Mount-Namespace des Jobs bleibt davon unabhängig.
func (d *DockerExecutor) libsMountOK() bool {
	statfs := d.statfs
	if statfs == nil {
		statfs = mountFlags
	}
	flags, err := statfs(d.LibsDir)
	const required = unix.ST_NOSUID | unix.ST_NODEV
	return err == nil && flags&required == required
}

func mountFlags(path string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Flags), nil
}
