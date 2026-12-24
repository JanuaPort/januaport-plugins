package fetcher

// Platz im Git-Store (JanuaPort/januaport#2166). Der Store hat keine Refs:
// Jeder neue Zweigkopf kommt mit seiner ganzen Historie als weiteres Pack. Der
// abholer begrenzt deshalb die Größe, räumt Reste weg und packt selbst neu. Er
// ist der einzige Schreiber in store.git und arbeitet seriell; der vermittler
// liest gleichzeitig.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/gitref"
)

// errStoreTooLarge: Der Store liegt über Config.StoreMaxBytes.
var errStoreTooLarge = errors.New("fetcher: Store über der Grenze")

const (
	// repackPacks ist die Packzahl, ab der nach einem Durchlauf neu gepackt wird.
	repackPacks   = 8
	repackTimeout = 10 * time.Minute
)

func (f *Fetcher) objectsDir() string { return filepath.Join(f.gitDir(), "objects") }

// fetchBounded holt sha innerhalb der Grenze: Reicht der Platz nicht, räumt der
// abholer einmal auf und versucht es genau noch einmal.
func (f *Fetcher) fetchBounded(ctx context.Context, sha, key string, wanted []string) error {
	err := f.fetchWatched(ctx, sha, key)
	if errors.Is(err, errStoreTooLarge) {
		f.cfg.Logger.Warn("Store-Grenze erreicht", "max_bytes", f.cfg.StoreMaxBytes)
		f.repack(ctx, wanted)
		err = f.fetchWatched(ctx, sha, key)
	}
	return err
}

// fetchWatched holt sha und prüft dabei die Größe des Stores. Über der Grenze
// bricht er ab und nimmt alles zurück, was dieser Versuch geschrieben hat.
func (f *Fetcher) fetchWatched(ctx context.Context, sha, key string) error {
	f.removeLeftovers()
	before := map[string]bool{}
	for _, path := range f.objectFiles() {
		before[path] = true
	}
	watched, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(f.cfg.StoreCheckEvery)
		defer t.Stop()
		for {
			select {
			case <-watched.Done():
				return
			case <-t.C:
				if f.tooLarge() {
					cancel(errStoreTooLarge)
					return
				}
			}
		}
	}()
	err := f.fetchWithKey(watched, sha, key)
	cancel(nil)
	<-done
	// Auch nach dem Fetch prüfen: Ein kurzer Fetch endet vor dem nächsten Takt.
	over := errors.Is(context.Cause(watched), errStoreTooLarge) || f.tooLarge()
	if err != nil || over {
		f.removeLeftovers()
	}
	if !over {
		return err
	}
	removeObjects(f.objectFiles(), func(path string) bool { return !before[path] })
	return errStoreTooLarge
}

func (f *Fetcher) tooLarge() bool {
	var total int64
	// Dateien können während des Gangs verschwinden; sie zählen dann nicht.
	_ = filepath.WalkDir(f.gitDir(), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total > f.cfg.StoreMaxBytes
}

// removeLeftovers entfernt, was ein abgebrochener Fetch oder pack-objects
// liegen lässt.
func (f *Fetcher) removeLeftovers() {
	for _, pattern := range []string{"pack/tmp_*", "tmp_obj_*", "??/tmp_obj_*", "incoming-*"} {
		matches, _ := filepath.Glob(filepath.Join(f.objectsDir(), filepath.FromSlash(pattern)))
		for _, path := range matches {
			_ = os.RemoveAll(path)
		}
	}
}

// objectFiles listet die Packdateien und die losen Objekte.
func (f *Fetcher) objectFiles() []string {
	var out []string
	for _, pattern := range []string{"pack/pack-*", "??/*"} {
		matches, _ := filepath.Glob(filepath.Join(f.objectsDir(), filepath.FromSlash(pattern)))
		out = append(out, matches...)
	}
	return out
}

// removeObjects löscht die ausgewählten Dateien, jede Index-Datei vor ihrem
// Pack: Ein Leser darf keinen Index ohne Pack finden.
func removeObjects(files []string, remove func(string) bool) {
	for _, indexes := range []bool{true, false} {
		for _, path := range files {
			if strings.HasSuffix(path, ".idx") == indexes && remove(path) {
				_ = os.Remove(path)
			}
		}
	}
}

func (f *Fetcher) packCount() int {
	m, _ := filepath.Glob(filepath.Join(f.objectsDir(), "pack", "*.pack"))
	return len(m)
}

// repack packt ohne Netz neu: den letzten Kopf und die vorhandenen gewünschten
// Commits samt Historie in ein Pack. Erst wenn es liegt, fallen die vorher
// vorhandenen Packs und losen Objekte weg. Der Ordner bleibt stehen wie bei
// `git repack -a -d`, weil der vermittler gleichzeitig liest. Bei einem Fehler
// bleibt alles Alte, und false kommt zurück.
func (f *Fetcher) repack(ctx context.Context, wanted []string) bool {
	f.removeLeftovers()
	old := f.objectFiles()
	roots, ok := f.presentCommits(ctx, append([]string{f.lastHead}, wanted...))
	if !ok {
		return f.repackFailed()
	}
	keep := ""
	if len(roots) > 0 {
		ctx, cancel := context.WithTimeout(ctx, repackTimeout)
		defer cancel()
		args := f.gitArgs("pack-objects", "--revs", "--window=0", "--threads=1", filepath.Join(f.objectsDir(), "pack", "pack"))
		out, err := f.cfg.Git.Input(ctx, f.env(""), []byte(strings.Join(roots, "\n")+"\n"), args...)
		name := strings.TrimSpace(string(out))
		if err != nil || !gitref.ValidCommit(name) {
			return f.repackFailed()
		}
		// Derselbe Inhalt ergibt denselben Namen; dieses Pack bleibt.
		keep = "pack-" + name + "."
	}
	removeObjects(old, func(path string) bool { return keep == "" || !strings.HasPrefix(filepath.Base(path), keep) })
	return true
}

func (f *Fetcher) repackFailed() bool {
	f.removeLeftovers()
	f.cfg.Logger.Warn("Store nicht neu gepackt")
	return false
}

// presentCommits filtert die vorhandenen Commits. ok ist false, wenn git die
// Frage nicht beantwortet hat (Abbruch, Signal, Startfehler): Dann darf aus der
// Liste nichts Fehlendes folgen.
func (f *Fetcher) presentCommits(ctx context.Context, shas []string) (present []string, ok bool) {
	for _, sha := range shas {
		if sha == "" || slices.Contains(present, sha) {
			continue
		}
		err := f.cfg.Git.Run(ctx, f.env(""), f.gitArgs("cat-file", "-e", sha+"^{commit}")...)
		var exit *exec.ExitError
		switch {
		case err == nil:
			present = append(present, sha)
		case ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() < 1:
			return nil, false
		}
	}
	return present, true
}
