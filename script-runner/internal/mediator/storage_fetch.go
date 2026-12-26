package mediator

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitref"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

const (
	storagePollInterval  = 10 * time.Second
	storageErrorInterval = time.Minute
)

// storageCourier transports opaque bytes. It has no public/deploy key and
// never writes state.json. Routing validation is not an approval decision.
type storageCourier struct {
	base, keyPath, root      string
	now                      func() time.Time
	log                      *slog.Logger
	client                   *http.Client
	mu                       sync.Mutex
	next, nextLog            time.Time
	packageNext              map[string]time.Time
	pruneMu                  sync.Mutex
	approvedPackages         map[string]bool
	packageLimit, totalLimit int64
}

func newStorageCourier(base, keyPath, storeDir string, now func() time.Time, log *slog.Logger) *storageCourier {
	transport := directTransport()
	transport.DisableCompression = true
	return &storageCourier{base: strings.TrimRight(base, "/"), keyPath: keyPath, root: filepath.Join(storeDir, "speicher"), now: now, log: log,
		client:      &http.Client{Timeout: 35 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		packageNext: map[string]time.Time{}, packageLimit: storagepins.MaxPackageBytes, totalLimit: storagepins.MaxTotalBytes}
}

func (c *storageCourier) Run(ctx context.Context) {
	defer c.client.CloseIdleConnections()
	// Ein Timer bis zur tatsächlichen Fälligkeit vermeidet verpasste Takte
	// durch kleine Zeitabweichungen. Nach einem Überlauf geht es sofort weiter.
	for ctx.Err() == nil {
		next := c.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(next.Sub(c.now())):
		}
	}
}

func (c *storageCourier) Once(ctx context.Context) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if start := c.now(); !start.Before(c.next) {
		c.next = start.Add(storagePollInterval)
		c.poll(ctx)
	}
	return c.next
}

func (c *storageCourier) poll(ctx context.Context) {
	for _, dir := range []string{c.root, filepath.Join(c.root, "inbox"), filepath.Join(c.root, "inbox/pkg")} {
		if storagepins.EnsureDirectory(dir) != nil {
			c.next = c.failure(storageErrorInterval)
			return
		}
	}
	raw, delay, ok := c.get(ctx, "/api/plugin/script-runner/storage/pins", storagepins.MaxListBytes, false)
	if !ok {
		c.next = c.failure(delay)
		return
	}
	if retry := c.now().Add(delay); delay > 0 && retry.After(c.next) {
		c.next = retry
	}
	path := filepath.Join(c.root, "inbox/list.json")
	old, err := storagepins.ReadFile(path, storagepins.MaxListBytes)
	if err != nil || !bytes.Equal(old, raw) {
		if storagepins.WriteFile(path, raw, storagepins.MaxListBytes) != nil {
			c.next = c.failure(max(delay, storageErrorInterval))
			return
		}
	}
	// Only extract safe routing tuples; preserve and publish the original body
	// even if it is unsigned or malformed. The fetcher decides validity.
	var envelope storagepins.Signed
	var list storagepins.Manifest
	if json.Unmarshal(raw, &envelope) != nil || json.Unmarshal(envelope.Manifest, &list) != nil || list.Pins == nil {
		return
	}
	wanted := map[string]bool{}
	for _, p := range list.Pins {
		if !gitref.ValidPinName(p.Name) || len(p.Commit) != 64 || !gitref.ValidCommit(p.Commit) {
			return
		}
		wanted[p.Name+"-"+p.Commit+".pkg"] = true
	}
	pkgDir := filepath.Join(c.root, "inbox/pkg")
	if names, e := storagepins.DirectoryNames(pkgDir); e == nil {
		for _, name := range names {
			if !wanted[name] {
				_ = storagepins.RemoveFile(filepath.Join(pkgDir, name))
				delete(c.packageNext, name)
			}
		}
	}
	// Reserve all existing bytes first: a missing package sorted before an
	// existing one must not let the directory exceed the total limit.
	budget := c.totalLimit
	existing := map[string]bool{}
	for _, p := range list.Pins {
		name := p.Name + "-" + p.Commit + ".pkg"
		if existing[name] {
			continue
		}
		path := filepath.Join(pkgDir, name)
		if size, e := storagepins.FileSize(path); e == nil && size <= c.packageLimit {
			if size > budget {
				_ = storagepins.RemoveFile(path)
				continue
			}
			budget -= size
			existing[name] = true
		}
	}
	for _, p := range list.Pins {
		name := p.Name + "-" + p.Commit + ".pkg"
		if existing[name] {
			continue
		}
		path := filepath.Join(pkgDir, name)
		limit := min(c.packageLimit, budget)
		if limit <= 0 {
			return
		}
		if c.now().Before(c.packageNext[name]) {
			continue
		}
		route := "/api/plugin/script-runner/storage/packages/" + p.Name + "/" + p.Commit + "?" + url.Values{"path": []string{p.Path}}.Encode()
		b, wait, ok := c.get(ctx, route, limit, true)
		if !ok {
			c.packageNext[name] = c.failure(wait)
			budget -= limit
			continue
		}
		wait = max(wait, storageErrorInterval)
		budget -= int64(len(b))
		if storagepins.WriteFile(path, b, c.packageLimit) != nil {
			c.packageNext[name] = c.failure(wait)
		} else {
			c.packageNext[name] = c.now().Add(wait)
			existing[name] = true
		}
	}
}

// Der alte Minutentakt konnte nach Ablauf der Sperre noch eine Minute
// kosten. Nur für den gemeinsamen Warncode bleibt dieser Abstand erhalten.
func (c *storageCourier) failure(wait time.Duration) time.Time {
	now := c.now()
	next := now.Add(wait)
	if !now.Before(c.nextLog) {
		c.log.Warn("storage_transport_failed")
		c.nextLog = next.Add(time.Minute)
	}
	return next
}

func (c *storageCourier) get(ctx context.Context, route string, limit int64, bundle bool) ([]byte, time.Duration, bool) {
	key := readKey(c.keyPath)
	if key == "" {
		return nil, storageErrorInterval, false
	}
	return c.fetch(ctx, key, route, limit, bundle)
}

// fetch ist ein GET mit Bearer, ohne Umleitung und mit hartem Lesedeckel. Es
// loggt nichts: Der Aufrufer kennt den Zweck und wählt den festen Code. Ein
// Bündelabruf (bundle) meldet die Fähigkeit „Bibliothekspaket“ und nimmt eine
// Hülle nur mit ihrem Content-Type an, und diesen nur mit Hülle (#2224).
func (c *storageCourier) fetch(ctx context.Context, bearer, route string, limit int64, bundle bool) ([]byte, time.Duration, bool) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, c.base+route, nil)
	if e != nil {
		return nil, storageErrorInterval, false
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	if bundle {
		req.Header.Set(contract.HeaderLibsPackage, "1")
	}
	resp, e := c.client.Do(req)
	if e != nil {
		return nil, storageErrorInterval, false
	}
	defer func() { _ = resp.Body.Close() }()
	wait := storageRetryAfter(resp, c.now())
	if resp.StatusCode != http.StatusOK {
		return nil, wait, false
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil || int64(len(b)) > limit {
		return nil, max(wait, storageErrorInterval), false
	}
	if bundle && huelle.Is(b) != (resp.Header.Get("Content-Type") == huelle.ContentType) {
		return nil, max(wait, storageErrorInterval), false
	}
	return b, wait, true
}

// fetchProbePackage holt das Paket einer Probe mit dem Lauf-Token als Bearer
// (#1839, SEC L5): an genau das Gateway, das es ausgestellt hat, ohne Umleitung.
// Name, Commit und Pfad stammen aus der geprüften Freigabe. Nichts wird abgelegt.
func (c *storageCourier) fetchProbePackage(ctx context.Context, name, commit, path, runToken string) ([]byte, bool) {
	route := "/api/plugin/script-runner/storage/packages/" + name + "/" + commit + "?" + url.Values{"path": []string{path}}.Encode()
	b, _, ok := c.fetch(ctx, runToken, route, c.packageLimit, true)
	return b, ok
}

func storageRetryAfter(resp *http.Response, now time.Time) time.Duration {
	var wait time.Duration
	if resp.StatusCode == http.StatusNotFound {
		wait = 5 * time.Minute
	} else if resp.StatusCode != http.StatusOK {
		wait = storageErrorInterval
	}
	if seconds, e := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 64); e == nil && seconds > 0 && seconds <= int64((1<<63-1)/time.Second) {
		wait = max(wait, time.Duration(seconds)*time.Second)
	} else if at, e := http.ParseTime(resp.Header.Get("Retry-After")); e == nil {
		wait = max(wait, at.Sub(now))
	}
	return wait
}
