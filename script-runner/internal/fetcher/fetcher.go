// Package fetcher ist der abholer: Für Git gelten nur Vorfahren des frisch aufgelösten
// Remote-Standard-Zweigkopfs werden freigegeben (SEC L3, #1083). Er holt Objekte
// per ssh in den Bare-Store (Vertrag §8, Nachtrag 2a). Er vertraut dem
// vermittler nicht: jede Zeile aus wanted/ und die repo_url prüft er selbst
// (V2, M7). Der Git-Anbieter wird nur mit ls-remote und fetch gelesen.
// Speicherpins prüft storage.go getrennt anhand signierter Liste und Pakethashes.
package fetcher

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitref"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

// Runner führt git mit genau dieser Umgebung aus.
type Runner interface {
	Run(ctx context.Context, env []string, args ...string) error
	Output(ctx context.Context, env []string, args ...string) ([]byte, error)
	Input(ctx context.Context, env []string, stdin []byte, args ...string) ([]byte, error)
}

// ExecGit ruft das git des Images. Stderr ist nur für Tests; im Betrieb
// bleibt die Ausgabe von git ungelesen (sie kann Pfade und URLs tragen).
type ExecGit struct{ Stderr io.Writer }

// Run implementiert Runner.
func (g ExecGit) Run(ctx context.Context, env []string, args ...string) error {
	return g.command(ctx, env, args...).Run()
}

func (g ExecGit) command(ctx context.Context, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = env
	cmd.Stderr = g.Stderr
	// git startet ssh und index-pack. Ein Abbruch beendet die ganze Gruppe,
	// sonst schreibt ein Kind weiter in den Store.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// Output liest ausschließlich die begrenzte HEAD-Antwort von ls-remote.
func (g ExecGit) Output(ctx context.Context, env []string, args ...string) ([]byte, error) {
	return shortOutput(g.command(ctx, env, args...))
}

// Input gibt stdin an pack-objects und liest die kurze Antwort (Packname).
func (g ExecGit) Input(ctx context.Context, env []string, stdin []byte, args ...string) ([]byte, error) {
	cmd := g.command(ctx, env, args...)
	cmd.Stdin = bytes.NewReader(stdin)
	return shortOutput(cmd)
}

func shortOutput(cmd *exec.Cmd) ([]byte, error) {
	var out headOutput
	cmd.Stdout = &out
	err := cmd.Run()
	return out.buf.Bytes(), err
}

type headOutput struct{ buf bytes.Buffer }

func (b *headOutput) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > 4096 {
		return 0, errors.New("fetcher: git-Antwort zu groß")
	}
	return b.buf.Write(p)
}

// Config des abholers.
type Config struct {
	StoreDir   string        // gemeinsames Volume: Git-Pfade sowie getrennt speicher/
	KeyPath    string        // Deploy-Key (…/script-runner-git/runtime-key)
	TmpDir     string        // tmpfs für die Schlüsselkopie
	Interval   time.Duration // Abstand der Durchläufe
	RetryAfter time.Duration // Wartezeit nach einem gescheiterten Fetch
	Git        Runner
	Logger     *slog.Logger
	StorageNow func() time.Time // eigene Uhr nur für Speicher; Standard time.Now
	// StoreMaxBytes begrenzt store.git, StoreCheckEvery ist der Takt der
	// Größenprüfung während eines Fetch.
	StoreMaxBytes   int64
	StoreCheckEvery time.Duration
}

// DefaultStoreMaxBytes ist die Grenze des Git-Stores ohne eigene Angabe.
const DefaultStoreMaxBytes = 4 << 30

// Fetcher ist der abholer.
type Fetcher struct {
	cfg                Config
	rejected           atomic.Int64
	storageMu          sync.Mutex
	storage            *storagepins.Journal
	storageListMissing bool // Log state only; guarded by storageMu.
	// Nur im Speicher, nur aus Once: der letzte geholte Kopf, der an der Grenze
	// gescheiterte Kopf und das letzte gescheiterte Neupacken.
	lastHead       string
	tooLargeHead   string
	tooLargeAt     time.Time
	repackFailedAt time.Time
}

// New setzt Standards für leere Felder.
func New(cfg Config) *Fetcher {
	if cfg.Interval == 0 {
		cfg.Interval = 5 * time.Second
	}
	if cfg.RetryAfter == 0 {
		cfg.RetryAfter = 5 * time.Minute
	}
	if cfg.StoreMaxBytes == 0 {
		cfg.StoreMaxBytes = DefaultStoreMaxBytes
	}
	if cfg.StoreCheckEvery == 0 {
		cfg.StoreCheckEvery = time.Second
	}
	if cfg.Git == nil {
		cfg.Git = ExecGit{}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Fetcher{cfg: cfg, storage: storagepins.NewJournal(filepath.Join(cfg.StoreDir, "speicher"), cfg.StorageNow, cfg.Logger)}
}

// Rejected zählt verworfene wanted-Einträge.
func (f *Fetcher) Rejected() int64 { return f.rejected.Load() }

// Run läuft bis ctx endet.
func (f *Fetcher) Run(ctx context.Context) error {
	storageCtx, cancelStorage := context.WithCancel(ctx)
	storageDone := make(chan struct{})
	go func() { defer close(storageDone); f.runStorage(storageCtx) }()
	defer func() { cancelStorage(); <-storageDone }()
	t := time.NewTicker(f.cfg.Interval)
	defer t.Stop()
	for {
		f.Once(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (f *Fetcher) gitDir() string { return filepath.Join(f.cfg.StoreDir, "store.git") }

// Once ist ein Durchlauf.
func (f *Fetcher) Once(ctx context.Context) {
	wanted := f.wanted()
	if len(wanted) == 0 {
		return
	}
	url := f.repoURL()
	if gitref.CheckRepoURL(url) != nil {
		f.cfg.Logger.Warn("repo_url abgewiesen", "wanted", len(wanted))
		for _, sha := range wanted {
			f.markFailed(sha, contract.ReasonFetchFailed)
		}
		return
	}
	if err := f.ensureStore(ctx, url, wanted[0]); err != nil {
		f.cfg.Logger.Warn("Store nicht bereit")
		f.failUnverified(wanted, url, contract.ReasonFetchFailed)
		return
	}
	key, err := f.copyKey()
	if err != nil {
		f.failUnverified(wanted, url, contract.ReasonFetchFailed)
		return
	}
	defer func() { _ = os.Remove(key) }()
	// Auch gespeicherte und zuletzt abgewiesene Pins werden frisch geprüft.
	// Der Fetch holt exakt den angekündigten Hash, selbst wenn HEAD danach
	// schon weitergezogen ist.
	head, err := f.defaultHead(ctx, key)
	if err != nil {
		f.failUnverified(wanted, url, contract.ReasonFetchFailed)
		return
	}
	// Ein Kopf, der nicht in den Store passt, wird erst nach RetryAfter wieder
	// geholt. Bis dahin ist nichts neu geprüft.
	if head == f.tooLargeHead && time.Since(f.tooLargeAt) < f.cfg.RetryAfter {
		f.failUnverified(wanted, url, contract.ReasonRepoTooLarge)
		return
	}
	if err := f.fetchBounded(ctx, head, key, wanted); err != nil {
		if errors.Is(err, errStoreTooLarge) {
			f.tooLargeHead, f.tooLargeAt = head, time.Now()
		}
		f.failUnverified(wanted, url, fetchReason(err))
		return
	}
	f.lastHead = head
	var fetched, failed int
	for _, sha := range wanted {
		if sha != head && !f.hasCommit(ctx, sha) {
			if f.recentlyFailed(sha) {
				continue
			}
			if err := f.fetchBounded(ctx, sha, key, wanted); err != nil {
				f.failUnverified([]string{sha}, url, fetchReason(err))
				failed++
				continue
			}
		}
		if err := f.isAncestor(ctx, sha, head); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 {
				f.markFailed(sha, contract.ReasonNotOnDefaultBranch)
			} else {
				f.failUnverified([]string{sha}, url, contract.ReasonFetchFailed)
			}
			failed++
			continue
		}
		if err := f.markApproved(sha, url); err != nil {
			f.failUnverified([]string{sha}, url, contract.ReasonFetchFailed)
			failed++
			continue
		}
		_ = os.Remove(filepath.Join(f.cfg.StoreDir, "failed", sha))
		fetched++
	}
	if fetched+failed > 0 {
		f.cfg.Logger.Info("Durchlauf", "fetched", fetched, "failed", failed, "rejected_total", f.Rejected())
	}
	// Ein scheiterndes Neupacken läuft nicht in jedem Durchlauf erneut.
	if f.packCount() >= repackPacks && time.Since(f.repackFailedAt) >= f.cfg.RetryAfter && !f.repack(ctx, wanted) {
		f.repackFailedAt = time.Now()
	}
}

func fetchReason(err error) string {
	if errors.Is(err, errStoreTooLarge) {
		return contract.ReasonRepoTooLarge
	}
	return contract.ReasonFetchFailed
}

// wanted liest die Einträge aus wanted/. Jeder Name wird selbst geprüft
// (V2): nur 40 oder 64 kleine Hex-Zeichen, sonst verworfen und gezählt.
func (f *Fetcher) wanted() []string {
	entries, err := os.ReadDir(filepath.Join(f.cfg.StoreDir, "wanted"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.Type().IsRegular() || !gitref.ValidCommit(e.Name()) {
			f.rejected.Add(1)
			continue
		}
		out = append(out, e.Name())
	}
	return out
}

func (f *Fetcher) repoURL() string {
	b, err := os.ReadFile(filepath.Join(f.cfg.StoreDir, "repo_url"))
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(b), "\n")
}

// ensureStore legt den Store an und leert ihn, wenn sich die repo_url
// geändert hat (Nachtrag 2a, zweite Linie).
func (f *Fetcher) ensureStore(ctx context.Context, url, firstSha string) error {
	current, err := os.ReadFile(filepath.Join(f.cfg.StoreDir, "store.url"))
	if err == nil && string(current) == url {
		return nil
	}
	return f.initStore(ctx, url, firstSha)
}

// initStore legt einen leeren Bare-Store für url an. Das Objektformat folgt
// der Hashlänge (40 → sha1, 64 → sha256).
func (f *Fetcher) initStore(ctx context.Context, url, sha string) error {
	for _, p := range []string{filepath.Join(f.cfg.StoreDir, "approved"), f.gitDir(), filepath.Join(f.cfg.StoreDir, "failed"), filepath.Join(f.cfg.StoreDir, "store.url")} {
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	format := "sha1"
	if len(sha) == 64 {
		format = "sha256"
	}
	env := f.env("")
	if err := f.cfg.Git.Run(ctx, env, append(append([]string{}, hardening...), "init", "-q", "--bare", "--object-format="+format, f.gitDir())...); err != nil {
		return err
	}
	if err := f.cfg.Git.Run(ctx, env, f.gitArgs("config", "remote.origin.url", url)...); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.cfg.StoreDir, "store.url"), []byte(url), 0o600)
}

func (f *Fetcher) hasCommit(ctx context.Context, sha string) bool {
	return f.cfg.Git.Run(ctx, f.env(""), f.gitArgs("cat-file", "-e", sha+"^{commit}")...) == nil
}

func (f *Fetcher) recentlyFailed(sha string) bool {
	st, err := os.Stat(filepath.Join(f.cfg.StoreDir, "failed", sha))
	return err == nil && time.Since(st.ModTime()) < f.cfg.RetryAfter
}

// Ein Ausfall liefert keinen negativen Vorfahren-Befund. Bereits geprüfte
// Freigaben für dieselbe Repository-URL bleiben erhalten; neue Pins nicht.
func (f *Fetcher) failUnverified(wanted []string, url, reason string) {
	// Keine Fehlertexte oder URLs loggen: Git kann Zugangsdaten darin tragen.
	f.cfg.Logger.Warn("Prüfung nicht abgeschlossen", "wanted", len(wanted))
	for _, sha := range wanted {
		approved, err := os.ReadFile(filepath.Join(f.cfg.StoreDir, "approved", sha))
		if err == nil && string(approved) == url {
			continue
		}
		f.markFailed(sha, reason)
	}
}

func (f *Fetcher) markFailed(sha, reason string) {
	_ = os.Remove(filepath.Join(f.cfg.StoreDir, "approved", sha))
	dir := filepath.Join(f.cfg.StoreDir, "failed")
	if err := writeMarker(dir, sha, reason); err != nil {
		f.cfg.Logger.Warn("Fehlerzustand nicht gespeichert")
	}
}

// Freigaben sind an die geprüfte repo_url gebunden. Vorhandene Objekte
// allein reichen dem vermittler nicht; alte Stores starten ohne Freigabe.
func (f *Fetcher) markApproved(sha, url string) error {
	return writeMarker(filepath.Join(f.cfg.StoreDir, "approved"), sha, url)
}

func writeMarker(dir, sha, content string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, sha)
	if err := os.WriteFile(path+".tmp", []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// hardening gilt für jeden Git-Aufruf: nur ssh, jedes Objekt geprüft, keine
// Hooks, keine Submodule. Der Store ist bare; es gibt keinen Checkout und
// damit weder LFS-Filter noch Arbeitsbaum.
// Keine automatische GC oder Maintenance: Fetch darf keinen abgelösten
// Schreiber starten, der nach dem Aufruf noch in objects/ arbeitet (#1085).
// Aufräumen macht der abholer deshalb nur selbst und seriell (space.go).
// Diese Liste wird auch allen lokalen Prüfungen und ls-remote mitgegeben.
var hardening = []string{
	"-c", "protocol.allow=never",
	"-c", "protocol.ssh.allow=always",
	"-c", "transfer.fsckObjects=true",
	"-c", "fetch.fsckObjects=true",
	"-c", "core.hooksPath=/dev/null",
	"-c", "submodule.recurse=false",
	"-c", "fetch.recurseSubmodules=false",
	"-c", "gc.auto=0",
	"-c", "maintenance.auto=false",
}

func (f *Fetcher) gitArgs(args ...string) []string {
	return append(append(append([]string{}, hardening...), "--git-dir="+f.gitDir()), args...)
}

func (f *Fetcher) defaultHead(ctx context.Context, key string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	b, err := f.cfg.Git.Output(ctx, f.env(key), f.gitArgs("ls-remote", "--symref", "origin", "HEAD")...)
	if err != nil {
		return "", err
	}
	var branch, head string
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 2 || fields[1] != "HEAD" {
			return "", errors.New("fetcher: ungültige Remote-HEAD-Antwort")
		}
		switch {
		case strings.HasPrefix(fields[0], "ref: refs/heads/") && len(fields[0]) > len("ref: refs/heads/") && branch == "":
			branch = fields[0]
		case gitref.ValidCommit(fields[0]) && head == "":
			head = fields[0]
		default:
			return "", errors.New("fetcher: ungültige Remote-HEAD-Antwort")
		}
	}
	if branch == "" || head == "" {
		return "", errors.New("fetcher: kein Standard-Zweig")
	}
	return head, nil
}

func (f *Fetcher) isAncestor(ctx context.Context, sha, head string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return f.cfg.Git.Run(ctx, f.env(""), f.gitArgs("merge-base", "--is-ancestor", sha, head)...)
}

// fetch holt ein Objekt per Hash. Ausführbar wird es erst nach dem
// Vorfahr-Nachweis gegen den frisch aufgelösten Standard-Zweigkopf (L3).
func (f *Fetcher) fetch(ctx context.Context, sha string) error {
	if !gitref.ValidCommit(sha) {
		return errors.New("fetcher: ungültiger Commit")
	}
	key, err := f.copyKey()
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(key) }()
	return f.fetchWithKey(ctx, sha, key)
}

func (f *Fetcher) fetchWithKey(ctx context.Context, sha, key string) error {
	if !gitref.ValidCommit(sha) {
		return errors.New("fetcher: ungültiger Commit")
	}
	args := f.gitArgs("fetch", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "origin", "--", sha)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return f.cfg.Git.Run(ctx, f.env(key), args...)
}

// copyKey legt eine Kopie des Deploy-Keys mit 0600 und abschließendem
// Zeilenumbruch an. ssh verweigert sonst Schlüssel mit offenen Rechten oder
// ohne Zeilenende.
func (f *Fetcher) copyKey() (string, error) {
	b, err := os.ReadFile(f.cfg.KeyPath)
	if err != nil {
		return "", errors.New("fetcher: Deploy-Key nicht lesbar")
	}
	if len(b) == 0 || b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	rnd := make([]byte, 8)
	_, _ = rand.Read(rnd)
	p := filepath.Join(f.cfg.TmpDir, "id-"+hex.EncodeToString(rnd))
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return "", err
	}
	return p, nil
}

func (f *Fetcher) env(key string) []string {
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"HOME=" + f.cfg.TmpDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
	}
	if key != "" {
		env = append(env, "GIT_SSH_COMMAND=ssh -i "+key+" -F /dev/null -o IdentitiesOnly=yes -o BatchMode=yes"+
			" -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="+filepath.Join(f.cfg.StoreDir, "known_hosts"))
	}
	return env
}
