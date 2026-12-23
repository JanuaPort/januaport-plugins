package fetcher

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// pushMain legt auf main einen Commit mit der Datei name an und schiebt ihn
// zum Remote.
func (r *branchRemote) pushMain(t *testing.T, name string, data []byte) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.work, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
	testGit(t, r.work, "add", name)
	testGit(t, r.work, "commit", "-q", "-m", name)
	testGit(t, r.work, "push", "-q", r.bare, "HEAD:main")
	return testGit(t, r.work, "rev-parse", "HEAD")
}

func random(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func setWanted(t *testing.T, s *setup, shas ...string) {
	t.Helper()
	dir := filepath.Join(s.store, "wanted")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, sha := range shas {
		if err := os.WriteFile(filepath.Join(dir, sha), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func objectPath(s *setup, rel string) string {
	return filepath.Join(s.store, "store.git", "objects", filepath.FromSlash(rel))
}

func packs(t *testing.T, s *setup) []string {
	t.Helper()
	m, err := filepath.Glob(objectPath(s, "pack/*.pack"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func storeBytes(s *setup) (total int64) {
	_ = filepath.WalkDir(filepath.Join(s.store, "store.git"), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func stored(s *setup, args ...string) error {
	return exec.Command("git", append([]string{"--git-dir=" + filepath.Join(s.store, "store.git")}, args...)...).Run()
}

// complete prüft, dass alles von sha aus Erreichbare im Store liegt.
func complete(t *testing.T, s *setup, sha string) {
	t.Helper()
	if err := stored(s, "fsck", "--connectivity-only", "--no-dangling", sha); err != nil {
		t.Errorf("Commit %s nicht vollständig im Store: %v", sha, err)
	}
}

func fetchesOf(g *localRemoteGit, sha string) (n int) {
	for _, call := range g.calls {
		if slices.Contains(call, "fetch") && call[len(call)-1] == sha {
			n++
		}
	}
	return n
}

// spaceSetup erzwingt Packs auch für kleine Fetches, wie bei großen Repos.
func spaceSetup(t *testing.T, r branchRemote, commits ...string) (*setup, *localRemoteGit) {
	t.Helper()
	s, g := branchSetup(t, r, commits...)
	g.extra = []string{"-c", "fetch.unpackLimit=1"}
	return s, g
}

// Ein abgebrochener Kontext beendet auch die Kinder von git (ssh, index-pack).
func TestExecGitEndsWholeProcessGroup(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nsleep 30 &\necho $! > \"$1\"\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	env := []string{"PATH=/usr/bin:/bin"}
	for name, run := range map[string]func(context.Context, string) error{
		"Run": func(ctx context.Context, pidFile string) error { return ExecGit{}.Run(ctx, env, pidFile) },
		"Output": func(ctx context.Context, pidFile string) error {
			_, err := ExecGit{}.Output(ctx, env, pidFile)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "pid")
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			start := time.Now()
			if err := run(ctx, pidFile); err == nil {
				t.Error("Abbruch ohne Fehler")
			}
			if d := time.Since(start); d > 15*time.Second {
				t.Errorf("Aufruf kehrte erst nach %v zurück", d)
			}
			b, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(3 * time.Second)
			for alive(pid) {
				if time.Now().After(deadline) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Fatal("Enkelprozess läuft nach dem Abbruch weiter")
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
}

func alive(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	_, state, _ := strings.Cut(string(b), ") ")
	return !strings.HasPrefix(state, "Z")
}

// leavingGit lässt beim Fetch eine halbe Packdatei liegen und scheitert.
type leavingGit struct {
	*localRemoteGit
	file string
}

func (g *leavingGit) Run(ctx context.Context, env []string, args ...string) error {
	if slices.Contains(args, "fetch") {
		if err := os.WriteFile(g.file, []byte("halb"), 0o600); err != nil {
			return err
		}
		return errors.New("fetch abgebrochen")
	}
	return g.localRemoteGit.Run(ctx, env, args...)
}

func TestFetchLeftoversAreRemoved(t *testing.T) {
	r := newBranchRemote(t, "main")
	s, g := spaceSetup(t, r, r.head)
	s.f.Once(context.Background())
	assertApproved(t, s, r.head)
	leftovers := []string{"pack/tmp_pack_a", "pack/tmp_idx_a", "tmp_obj_b", "ab/tmp_obj_c", "incoming-d/x"}
	for _, rel := range leftovers {
		if err := os.MkdirAll(filepath.Dir(objectPath(s, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(objectPath(s, rel), []byte("Rest"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gone := func(when string, rels []string) {
		for _, rel := range rels {
			if _, err := os.Stat(objectPath(s, rel)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: Rest %s noch da", when, rel)
			}
		}
	}
	g.beforeFetch = func() { gone("vor dem Fetch", leftovers) }
	s.f.Once(context.Background())
	s.f.cfg.Git = &leavingGit{localRemoteGit: g, file: objectPath(s, "pack/tmp_pack_neu")}
	s.f.Once(context.Background())
	gone("nach gescheitertem Fetch", []string{"pack/tmp_pack_neu"})
}

func TestStoreIsRepackedAcrossHeads(t *testing.T) {
	r := newBranchRemote(t, "main")
	s, g := spaceSetup(t, r, r.side, r.head)
	s.f.Once(context.Background())
	assertApproved(t, s, r.head)

	// Paralleler Leser wie der vermittler: kein Fehler beim Aufräumen.
	stop, readErr := make(chan struct{}), make(chan error, 1)
	var reads atomic.Int64
	go func() {
		for {
			select {
			case <-stop:
				readErr <- nil
				return
			default:
			}
			if err := stored(s, "cat-file", "blob", r.head+":script.py"); err != nil {
				readErr <- err
				return
			}
			reads.Add(1)
		}
	}()

	var head string
	for i := range 20 {
		head = r.pushMain(t, "lauf.txt", []byte(strconv.Itoa(i)))
		setWanted(t, s, r.head, head) // der Seitenzweig wird nicht mehr gewünscht
		s.f.Once(context.Background())
		assertApproved(t, s, head)
		if n := len(packs(t, s)); n >= 8 {
			t.Fatalf("%d Packs nach Kopf %d", n, i)
		}
	}
	close(stop)
	if err := <-readErr; err != nil || reads.Load() == 0 {
		t.Fatalf("paralleler Leser: %v nach %d Lesungen", err, reads.Load())
	}
	complete(t, s, r.head)
	complete(t, s, head)
	if stored(s, "cat-file", "-e", r.side) == nil {
		t.Error("nicht mehr gewünschter Commit liegt noch im Store")
	}
	var repacked bool
	for _, call := range g.calls {
		i := slices.Index(call, "pack-objects")
		if i < 0 {
			continue
		}
		repacked = true
		for _, arg := range []string{"gc.auto=0", "maintenance.auto=false"} {
			if !slices.Contains(call[:i], arg) {
				t.Errorf("pack-objects ohne -c %s: %v", arg, call)
			}
		}
		for _, arg := range []string{"--revs", "--window=0", "--threads=1"} {
			if !slices.Contains(call[i:], arg) {
				t.Errorf("pack-objects ohne %s: %v", arg, call)
			}
		}
	}
	if !repacked {
		t.Error("kein pack-objects gelaufen")
	}
}

// Reicht der Platz nach dem Aufräumen, wird der neue Kopf geholt und
// freigegeben.
func TestStoreLimitRepacksAndRetries(t *testing.T) {
	r := newBranchRemote(t, "main")
	base := r.pushMain(t, "daten.bin", random(t, 400<<10))
	s, _ := spaceSetup(t, r, base)
	s.f.cfg.StoreMaxBytes = 1 << 20
	s.f.Once(context.Background())
	assertApproved(t, s, base)
	for i := range 5 {
		head := r.pushMain(t, "lauf.txt", []byte(strconv.Itoa(i)))
		setWanted(t, s, base, head)
		s.f.Once(context.Background())
		assertApproved(t, s, head)
		assertApproved(t, s, base)
		complete(t, s, head)
		if n := storeBytes(s); n > 1<<20 {
			t.Fatalf("Store %d Bytes nach Kopf %d", n, i)
		}
	}
}

func TestStoreLimitReportsRepoTooLargeAndKeepsApprovals(t *testing.T) {
	r := newBranchRemote(t, "main")
	old := r.head
	s, g := spaceSetup(t, r, old)
	s.f.cfg.StoreMaxBytes = 1 << 20
	var log bytes.Buffer
	s.f.cfg.Logger = slog.New(slog.NewTextHandler(&log, nil))
	s.f.Once(context.Background())
	assertApproved(t, s, old)

	big := r.pushMain(t, "gross.bin", random(t, 2<<20))
	setWanted(t, s, old, big)
	s.f.Once(context.Background())
	assertApproved(t, s, old)
	assertRejected(t, s, big, "repo_too_large")
	if n := fetchesOf(g, big); n != 2 {
		t.Fatalf("%d Fetches des Kopfs, erwartet genau einen neuen Versuch", n)
	}
	if n := storeBytes(s); n > 1<<20 {
		t.Errorf("Store %d Bytes nach dem Abbruch", n)
	}
	complete(t, s, old)

	// In der Wartezeit: kein Fetch, Freigaben bleiben, keine neuen.
	setWanted(t, s, old, r.base, big)
	calls := len(g.calls)
	s.f.Once(context.Background())
	for _, call := range g.calls[calls:] {
		if slices.Contains(call, "fetch") {
			t.Errorf("Fetch in der Wartezeit: %v", call)
		}
	}
	assertApproved(t, s, old)
	assertRejected(t, s, big, "repo_too_large")
	assertRejected(t, s, r.base, "repo_too_large")

	s.f.cfg.RetryAfter = time.Nanosecond
	s.f.Once(context.Background())
	if n := fetchesOf(g, big); n != 4 {
		t.Errorf("%d Fetches nach der Wartezeit, erwartet 4", n)
	}
	if strings.Contains(log.String(), "example.com") || !strings.Contains(log.String(), "Store-Grenze") {
		t.Errorf("Logzeile: %s", log.String())
	}
}

func TestStoreLimitOnFirstFetchLeavesNoObjects(t *testing.T) {
	r := newBranchRemote(t, "main")
	big := r.pushMain(t, "gross.bin", random(t, 2<<20))
	s, _ := spaceSetup(t, r, big)
	s.f.cfg.StoreMaxBytes = 1 << 20
	s.f.Once(context.Background())
	assertRejected(t, s, big, "repo_too_large")
	if p := packs(t, s); len(p) != 0 || storeBytes(s) > 1<<20 {
		t.Errorf("Packs %v, Store %d Bytes", p, storeBytes(s))
	}
}

// fillingGit schreibt beim Fetch über die Grenze und endet erst mit dem
// Kontext, wie ein langer Fetch.
type fillingGit struct {
	*fakeGit
	dir string
}

func (g *fillingGit) Run(ctx context.Context, env []string, args ...string) error {
	err := g.fakeGit.Run(ctx, env, args...)
	if !slices.Contains(args, "fetch") {
		return err
	}
	if err := os.MkdirAll(g.dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(g.dir, "tmp_pack_x"), make([]byte, 2000), 0o600); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestStoreLimitAbortsRunningFetch(t *testing.T) {
	s := newSetup(t, goodURL, sha40)
	s.f.cfg.Git = &fillingGit{fakeGit: s.git, dir: objectPath(s, "pack")}
	s.f.cfg.StoreMaxBytes = 1000
	s.f.cfg.StoreCheckEvery = 5 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.f.Once(ctx)
	if ctx.Err() != nil {
		t.Fatal("Fetch nicht an der Grenze abgebrochen")
	}
	assertRejected(t, s, sha40, "repo_too_large")
	if _, err := os.Stat(objectPath(s, "pack/tmp_pack_x")); !errors.Is(err, os.ErrNotExist) {
		t.Error("Rest des Fetch noch da")
	}
}

// failingPack lässt nur das Neupacken scheitern.
type failingPack struct {
	*localRemoteGit
	packCalls int
}

func (g *failingPack) Input(context.Context, []string, []byte, ...string) ([]byte, error) {
	g.packCalls++
	return nil, errors.New("pack-objects gescheitert")
}

func TestFailedRepackKeepsEverythingAndWaits(t *testing.T) {
	r := newBranchRemote(t, "main")
	s, g := spaceSetup(t, r, r.head)
	failing := &failingPack{localRemoteGit: g}
	s.f.cfg.Git = failing
	var head string
	for i := range 10 {
		head = r.pushMain(t, "lauf.txt", []byte(strconv.Itoa(i)))
		setWanted(t, s, r.head, head)
		s.f.Once(context.Background())
		assertApproved(t, s, head)
	}
	if failing.packCalls != 1 {
		t.Errorf("%d Versuche, erwartet einen bis zum Ablauf der Wartezeit", failing.packCalls)
	}
	if n := len(packs(t, s)); n != 10 {
		t.Errorf("%d Packs, erwartet alle 10", n)
	}
}

// Kann git nicht sagen, welche Commits vorhanden sind, wird nichts gelöscht.
func TestRepackWithoutAnswerDeletesNothing(t *testing.T) {
	s := newSetup(t, goodURL, sha40)
	for i := range 9 {
		path := objectPath(s, fmt.Sprintf("pack/pack-%d.pack", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.store, "store.url"), []byte(goodURL), 0o600); err != nil {
		t.Fatal(err)
	}
	s.f.Once(context.Background())
	if n := len(packs(t, s)); n != 9 {
		t.Errorf("%d Packs, erwartet 9", n)
	}
}
