package mediator

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
	"github.com/januaport/januaport-plugins/script-runner/internal/probegrant"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

// Probelauf (#1839, SEC L1–L4, L7): Eine signierte Freigabe erlaubt genau einen
// Lauf einer neuen Fassung. Das Paket kommt nur in den Speicher, nichts davon
// berührt Pinliste, tools/list, Inbox oder state.json.

const (
	demoManifest = "name: demo\ndescription: Storage integration fixture.\nentry: main.py\ninput_schema:\n  type: object\ntools: []\n"
	probeName    = "probe_a1b2c3"
	probeMain    = "print('{\"probe\":true}')\n"
)

// buildPackage baut ein gültiges Speicherpaket (sha256) für path mit den Dateien files.
func buildPackage(t *testing.T, path string, files map[string]string) ([]byte, string) {
	t.Helper()
	type obj struct {
		kind byte
		data []byte
	}
	id := func(o obj) string {
		h := sha256.New()
		_, _ = fmt.Fprintf(h, "%s %d\x00", map[byte]string{'c': "commit", 't': "tree", 'b': "blob"}[o.kind], len(o.data))
		_, _ = h.Write(o.data)
		return hex.EncodeToString(h.Sum(nil))
	}
	raw := func(o obj) []byte { b, _ := hex.DecodeString(id(o)); return b }
	var objs []obj
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var entries []byte
	for _, n := range names {
		b := obj{'b', []byte(files[n])}
		objs = append(objs, b)
		entries = append(append(entries, []byte("100644 "+n+"\x00")...), raw(b)...)
	}
	cur := obj{'t', entries}
	objs = append(objs, cur)
	parts := strings.Split(path, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		cur = obj{'t', append([]byte("40000 "+parts[i]+"\x00"), raw(cur)...)}
		objs = append(objs, cur)
	}
	commit := obj{'c', []byte("tree " + id(cur) + "\nauthor Test <test@example.invalid> 1793620800 +0000\ncommitter Test <test@example.invalid> 1793620800 +0000\n\nProbe fixture\n")}
	objs = append(objs, commit)
	sort.Slice(objs, func(i, j int) bool { return id(objs[i]) < id(objs[j]) })
	var out bytes.Buffer
	write := func(b []byte) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(b)))
		out.Write(n[:])
		out.Write(b)
	}
	head, _ := json.Marshal(map[string]any{"format": "gitobjects", "version": 1, "algo": "sha256", "commit": id(commit), "path": path, "objects": len(objs)})
	write(head)
	for _, o := range objs {
		write(append([]byte{o.kind}, o.data...))
	}
	return out.Bytes(), id(commit)
}

// withProbeKey legt einen gültigen öffentlichen Probe-Schlüssel an und trägt ihn ein.
func withProbeKey(t *testing.T) envOpt {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "probe-grant.pub")
	if err = os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return func(c *Config) { c.ProbeKeyPath = path }
}

type probeRig struct {
	*storageAdapter
	g       *fakeGuard
	base    pinState
	pkg     []byte
	commit  string
	mu      sync.Mutex
	reqs    []probeRequest
	status  int
	servePk []byte
}

type probeRequest struct{ Method, URI, Auth string }

func newProbeRig(t *testing.T) *probeRig {
	t.Helper()
	x := newStorageAdapter(t)
	x.approve()
	r := &probeRig{storageAdapter: x}
	r.g = dialGuard(t, x.e.sock, "probe-rig", 2)
	r.base = x.cached(t)
	r.pkg, r.commit = buildPackage(t, x.pin.Path, map[string]string{"jnpt-script.yaml": demoManifest, "main.py": probeMain})
	r.servePk = r.pkg
	x.setProbeHandler(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.reqs = append(r.reqs, probeRequest{req.Method, req.URL.RequestURI(), req.Header.Get("Authorization")})
		status, body := r.status, r.servePk
		r.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write(body)
	})
	return r
}

func (r *probeRig) requests() []probeRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]probeRequest(nil), r.reqs...)
}

func tokenHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// grantFor liefert die Kopfzeile einer gültigen Freigabe; mutate verbiegt Felder.
func (r *probeRig) grantFor(t *testing.T, mutate func(*probegrant.Grant)) string {
	t.Helper()
	return r.signedGrant(t, r.probePriv, mutate)
}

func (r *probeRig) signedGrant(t *testing.T, key ed25519.PrivateKey, mutate func(*probegrant.Grant)) string {
	t.Helper()
	g := probegrant.Grant{
		Purpose: storagepins.ProbePurpose, Version: 1, Auftrag: "a1b2c3", Name: probeName, BaseName: r.pin.Name,
		Commit: r.commit, Path: r.pin.Path, ManifestSHA256: r.base.manifestSHA, Libs: r.base.libs,
		RunID: testRunID, TokenSHA256: tokenHash(testRunToken), IssuedAt: r.now().Format(time.RFC3339),
	}
	if mutate != nil {
		mutate(&g)
	}
	raw, _ := json.Marshal(g)
	canon, err := gitobjects.Canonical(raw)
	if err != nil {
		t.Fatal(err)
	}
	env, _ := json.Marshal(storagepins.Signed{Manifest: canon, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, canon))})
	return base64.StdEncoding.EncodeToString(env)
}

func (r *probeRig) call(t *testing.T, name, grant string, edit func(http.Header)) *mcp.CallToolResult {
	t.Helper()
	h := runHeaders(r.commit)
	if grant != "" {
		h.Set(contract.HeaderProbeGrant, grant)
	}
	if edit != nil {
		edit(h)
	}
	s, err := r.e.session(h)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	return res
}

// answerOnce ist ein Wächter, der den Job liest, eine Ausgabe liefert und endet.
func (r *probeRig) answerOnce(t *testing.T, instance string, jobs chan<- frame.Job) {
	t.Helper()
	g := dialGuard(t, r.e.sock, instance, 2)
	go func() {
		j := g.job()
		if jobs != nil {
			jobs <- j
		}
		g.send(frame.Output{Type: frame.TypeOutput, Data: `{"probe":true}`})
		g.exited(0)
		_ = g.conn.Close()
	}()
}

// snapshot hält die Bytes aller Dateien unter dir fest (Pfad → SHA-256).
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return e
		}
		h := sha256.Sum256(b)
		out[p] = hex.EncodeToString(h[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestProbeRunsTheNewVersionOnceAndLeavesNoState(t *testing.T) {
	r := newProbeRig(t)
	root := filepath.Join(r.e.fx.store, "speicher")
	before := snapshot(t, root)
	pinsBefore := len(storageMeta(t, r.e).Pins)
	jobs := make(chan frame.Job, 1)
	r.answerOnce(t, "probe-run", jobs)
	res := r.call(t, probeName, r.grantFor(t, nil), nil)
	assertEnd(t, res, contract.EndOK, "")
	j := <-jobs
	var main, manifest string
	for _, f := range j.Files {
		b, _ := base64.StdEncoding.DecodeString(f.DataB64)
		switch f.Path {
		case "main.py":
			main = string(b)
		case "jnpt-script.yaml":
			manifest = string(b)
		}
	}
	if main != probeMain || manifest != demoManifest || j.Entry != "main.py" {
		t.Fatalf("job does not carry the probe version: entry=%q main=%q", j.Entry, main)
	}
	// Das Paket kam mit dem Lauf-Token, genau einmal, vom Paket-Endpunkt des Kerns.
	reqs := r.requests()
	wantURI := "/api/plugin/script-runner/storage/packages/" + probeName + "/" + r.commit + "?path=" + strings.ReplaceAll(r.pin.Path, "/", "%2F")
	if len(reqs) != 1 || reqs[0].Method != http.MethodGet || reqs[0].URI != wantURI || reqs[0].Auth != "Bearer "+testRunToken {
		t.Fatalf("package request: %+v (want %s)", reqs, wantURI)
	}
	// L3: nichts bleibt zurück.
	if after := snapshot(t, root); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("inbox/state changed:\nbefore %v\nafter  %v", before, after)
	}
	for _, tool := range r.e.listTools().Tools {
		if strings.HasPrefix(tool.Name, "probe_") {
			t.Fatal("probe visible in tools/list")
		}
	}
	for _, p := range storageMeta(t, r.e).Pins {
		if strings.HasPrefix(p.Name, "probe_") {
			t.Fatal("probe visible in pin status")
		}
	}
	if len(storageMeta(t, r.e).Pins) != pinsBefore {
		t.Fatal("pin list changed")
	}
	r.e.m.mu.Lock()
	for _, p := range r.e.m.pins {
		if strings.HasPrefix(p.pin.Name, "probe_") {
			t.Fatal("probe in m.pins")
		}
	}
	r.e.m.mu.Unlock()
	if _, _, found := r.e.m.findPin(probeName); found {
		t.Fatal("findPin knows the probe")
	}
	// Token und Freigabe stehen nie im Dienstlog.
	if logs := r.e.logs.String(); strings.Contains(logs, testRunToken) || strings.Contains(logs, "X-Jnpt") || strings.Contains(logs, r.grantFor(t, nil)[:40]) {
		t.Fatalf("secret in log: %s", logs)
	}
	// Das Gateway sah das Lauf-Token nur an Weg B und am Paket-Endpunkt, nie den runtime-key als Probe-Bearer.
	for _, q := range reqs {
		if strings.Contains(q.Auth, testKey) {
			t.Fatal("runtime key used for the probe package")
		}
	}
}

func TestProbeRefusalsAreFixedPinRefusals(t *testing.T) {
	r := newProbeRig(t)
	stranger := func() ed25519.PrivateKey { _, k, _ := ed25519.GenerateKey(nil); return k }()
	good := r.grantFor(t, nil)
	env := func(h http.Header) {}
	for name, tc := range map[string]struct {
		grant string
		edit  func(http.Header)
		call  string
	}{
		"no_header":         {"", env, probeName},
		"garbage":           {"!!not-base64!!", env, probeName},
		"valid_base64_junk": {base64.StdEncoding.EncodeToString([]byte("secret-canary")), env, probeName},
		"oversized":         {strings.Repeat("A", 40<<10), env, probeName},
		"foreign_key":       {r.signedGrant(t, stranger, nil), env, probeName},
		"other_token": {good, func(h http.Header) {
			h.Set(contract.HeaderRunToken, "jnptrun_OTHER_EXAMPLE_EXAMPLE_EXAMPLE_EXAMPLE_EXA")
		}, probeName},
		"other_run_id":        {good, func(h http.Header) { h.Set(contract.HeaderRunID, "1b1e4c8a-6f2d-4b7e-9a31-2c5d7e8f9a10") }, probeName},
		"other_name":          {good, env, "probe_other"},
		"other_header_commit": {good, func(h http.Header) { h.Set(contract.HeaderPinCommit, strings.Repeat("a", 64)) }, probeName},
		"no_header_commit":    {good, func(h http.Header) { h.Del(contract.HeaderPinCommit) }, probeName},
		"name_not_auftrag":    {r.grantFor(t, func(g *probegrant.Grant) { g.Name = "probe_other" }), env, probeName},
		"list_purpose":        {r.grantFor(t, func(g *probegrant.Grant) { g.Purpose = storagepins.Purpose }), env, probeName},
		"issued_in_future":    {r.grantFor(t, func(g *probegrant.Grant) { g.IssuedAt = r.now().Add(3 * time.Minute).Format(time.RFC3339) }), env, probeName},
		"issued_too_old":      {r.grantFor(t, func(g *probegrant.Grant) { g.IssuedAt = r.now().Add(-3 * time.Minute).Format(time.RFC3339) }), env, probeName},
	} {
		t.Run(name, func(t *testing.T) {
			res := r.call(t, tc.call, tc.grant, tc.edit)
			assertEnd(t, res, contract.EndRefused, contract.DetailPin)
			if b, _ := json.Marshal(res); strings.Contains(string(b), "canary") || strings.Contains(string(b), "CANARY") {
				t.Fatalf("input echoed: %s", b)
			}
		})
	}
	assertNoSandboxJob(t, r.g)
	if n := len(r.requests()); n != 0 {
		t.Fatalf("package fetched for a refused grant: %d requests", n)
	}
	// Auch das Token einer anderen Seite bleibt draußen: keine Freigabe, kein Abruf.
	if res := r.call(t, probeName, "", nil); runMeta(t, res)["end"] != contract.EndRefused {
		t.Fatal("probe without grant ran")
	}
}

func TestProbeExpiredGrantIsRefused(t *testing.T) {
	r := newProbeRig(t)
	grant := r.grantFor(t, nil)
	r.clock.Add(int64(2*time.Minute + time.Second))
	assertEnd(t, r.call(t, probeName, grant, nil), contract.EndRefused, contract.DetailPin)
	assertNoSandboxJob(t, r.g)
}

func TestProbeGrantIsSingleUse(t *testing.T) {
	r := newProbeRig(t)
	grant := r.grantFor(t, nil)
	r.answerOnce(t, "first", nil)
	assertEnd(t, r.call(t, probeName, grant, nil), contract.EndOK, "")
	g2 := dialGuard(t, r.e.sock, "replay", 2)
	assertEnd(t, r.call(t, probeName, grant, nil), contract.EndRefused, contract.DetailPin)
	assertNoSandboxJob(t, g2)
	if n := len(r.requests()); n != 1 {
		t.Fatalf("replay fetched the package again: %d", n)
	}
	// Eine neue Freigabe desselben Laufs gilt wieder (eigene ID).
	r.clock.Add(int64(time.Second))
	r.answerOnce(t, "second", nil)
	assertEnd(t, r.call(t, probeName, r.grantFor(t, nil), nil), contract.EndOK, "")
}

func TestProbeRestartForgetsTheOneShotList(t *testing.T) {
	r := newProbeRig(t)
	r.answerOnce(t, "before-restart", nil)
	assertEnd(t, r.call(t, probeName, r.grantFor(t, nil), nil), contract.EndOK, "")
	if r.e.m.probeSeen.Len() != 1 {
		t.Fatal("grant not remembered")
	}
	cfg := r.e.m.cfg
	cfg.SocketPath = filepath.Join(t.TempDir(), "other.sock")
	again, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if again.probeSeen.Len() != 0 {
		t.Fatal("RAM list survived a new process")
	}
}

func TestProbeStateRefusals(t *testing.T) {
	r := newProbeRig(t)
	otherManifest := strings.Replace(demoManifest, "Storage integration fixture.", "Changed description.", 1)
	changedPkg, changedCommit := buildPackage(t, r.pin.Path, map[string]string{"jnpt-script.yaml": otherManifest, "main.py": probeMain})
	badPkg := append(bytes.Clone(r.pkg), 'x')
	flipped := bytes.Clone(r.pkg)
	flipped[len(flipped)-1] ^= 1
	otherPathPkg, otherPathCommit := buildPackage(t, "scripts/other", map[string]string{"jnpt-script.yaml": demoManifest, "main.py": probeMain})
	for name, tc := range map[string]struct {
		mutate func(*probegrant.Grant)
		serve  []byte
		status int
	}{
		"manifest_differs_in_package":  {nil, changedPkg, 0},
		"manifest_hash_in_grant_wrong": {func(g *probegrant.Grant) { g.ManifestSHA256 = strings.Repeat("0", 64) }, r.pkg, 0},
		"lock_differs_from_base":       {func(g *probegrant.Grant) { g.Libs = strings.Repeat("1", 64) }, r.pkg, 0},
		"path_differs_from_base":       {func(g *probegrant.Grant) { g.Path = "scripts/other" }, r.pkg, 0},
		"base_unknown":                 {func(g *probegrant.Grant) { g.BaseName = "nobody" }, r.pkg, 0},
		"package_trailing_byte":        {nil, badPkg, 0},
		"package_hash_flipped":         {nil, flipped, 0},
		"package_for_other_commit":     {nil, changedPkg, 0},
		"package_for_other_path":       {func(g *probegrant.Grant) { g.Commit, g.Path = otherPathCommit, "scripts/other" }, otherPathPkg, 0},
		"package_404":                  {nil, r.pkg, http.StatusNotFound},
		"package_500":                  {nil, r.pkg, http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			r.mu.Lock()
			r.servePk, r.status = tc.serve, tc.status
			r.mu.Unlock()
			grant := r.grantFor(t, tc.mutate)
			if name == "package_for_other_commit" {
				grant = r.grantFor(t, func(g *probegrant.Grant) { g.Commit = changedCommit })
			}
			h := func(h http.Header) {
				if name == "package_for_other_commit" {
					h.Set(contract.HeaderPinCommit, changedCommit)
				}
				if name == "package_for_other_path" {
					h.Set(contract.HeaderPinCommit, otherPathCommit)
				}
			}
			assertEnd(t, r.call(t, probeName, grant, h), contract.EndRefused, contract.DetailState)
		})
	}
	assertNoSandboxJob(t, r.g)
	_ = changedCommit
}

func TestProbeRefusedWhenTheBasePinIsNotReady(t *testing.T) {
	r := newProbeRig(t)
	// Die Basisfreigabe läuft ab (Frist der Liste), die Probe-Freigabe ist frisch.
	r.clock.Add(int64(11 * time.Minute))
	assertEnd(t, r.call(t, probeName, r.grantFor(t, nil), nil), contract.EndRefused, contract.DetailState)
	assertNoSandboxJob(t, r.g)
	if n := len(r.requests()); n != 0 {
		t.Fatalf("package fetched although the base is not ready: %d", n)
	}
}

func TestProbeInputLimitAndIsolation(t *testing.T) {
	r := newProbeRig(t)
	h := runHeaders(r.commit)
	h.Set(contract.HeaderProbeGrant, r.grantFor(t, nil))
	s, err := r.e.session(h)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: probeName, Arguments: map[string]any{"x": strings.Repeat("a", contract.MaxInputBytes+1)}})
	if err != nil {
		t.Fatal(err)
	}
	assertEnd(t, res, contract.EndRefused, contract.DetailInput)
	assertNoSandboxJob(t, r.g)
}

// Die Probe belegt den einen Slot; eine zweite gleichzeitige Probe und ein
// Normallauf warten nicht, sie sind busy. Es läuft nie mehr als eine.
func TestProbeUsesTheSingleSlotNeverTwoAtOnce(t *testing.T) {
	r := newProbeRig(t)
	r.e.m.cfg.BusyWait = 50 * time.Millisecond
	jobs := make(chan frame.Job, 1)
	release := make(chan struct{})
	g := dialGuard(t, r.e.sock, "slow", 2)
	go func() {
		jobs <- g.job()
		<-release
		g.exited(0)
		_ = g.conn.Close()
	}()
	first := make(chan *mcp.CallToolResult, 1)
	go func() { first <- r.call(t, probeName, r.grantFor(t, nil), nil) }()
	<-jobs
	r.clock.Add(int64(time.Second))
	assertEnd(t, r.call(t, probeName, r.grantFor(t, func(g *probegrant.Grant) { g.IssuedAt = r.now().Format(time.RFC3339) }), nil), contract.EndBusy, "")
	assertEnd(t, r.e.mustCall(r.pin.Name, map[string]any{}), contract.EndBusy, "")
	close(release)
	assertEnd(t, <-first, contract.EndOK, "")
}

func TestProbeRedirectOfThePackageEndpointIsNeverFollowed(t *testing.T) {
	r := newProbeRig(t)
	var seen []string
	var mu sync.Mutex
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		mu.Lock()
		seen = append(seen, q.Header.Get("Authorization"))
		mu.Unlock()
		_, _ = io.WriteString(w, "x")
	}))
	t.Cleanup(second.Close)
	r.setProbeHandler(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, second.URL+"/steal", http.StatusFound)
	})
	assertEnd(t, r.call(t, probeName, r.grantFor(t, nil), nil), contract.EndRefused, contract.DetailState)
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 0 {
		t.Fatalf("redirect followed, token leaked: %v", seen)
	}
}

func TestProbePackageIsBoundedByTheCourierLimit(t *testing.T) {
	r := newProbeRig(t)
	r.e.m.storageCourier.packageLimit = int64(len(r.pkg) - 1)
	assertEnd(t, r.call(t, probeName, r.grantFor(t, nil), nil), contract.EndRefused, contract.DetailState)
	assertNoSandboxJob(t, r.g)
}

func TestProbeKeyFileChecksAndCapability(t *testing.T) {
	r := newProbeRig(t)
	has := func() bool { return storageMeta(t, r.e).Probe == 1 }
	if !has() {
		t.Fatal("capability missing with a valid key")
	}
	rfc, _ := hex.DecodeString("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
	golden, _ := os.ReadFile("../../contract/golden/probe_grant_test-key.pub")
	pub := r.probePriv.Public().(ed25519.PublicKey)
	valid := []byte(base64.StdEncoding.EncodeToString(pub) + "\n")
	for name, tc := range map[string][]byte{
		"rfc8032":       []byte(base64.StdEncoding.EncodeToString(rfc) + "\n"),
		"probe_golden":  golden,
		"small_order":   []byte(base64.StdEncoding.EncodeToString(make([]byte, 32)) + "\n"),
		"no_lf":         valid[:len(valid)-1],
		"two_lf":        append(bytes.Clone(valid), '\n'),
		"truncated":     valid[:20],
		"empty":         nil,
		"directory_bad": nil,
	} {
		t.Run(name, func(t *testing.T) {
			if name == "directory_bad" {
				if e := os.Remove(r.probeKeyPath); e != nil {
					t.Fatal(e)
				}
				if e := os.Mkdir(r.probeKeyPath, 0o700); e != nil {
					t.Fatal(e)
				}
			} else if e := os.WriteFile(r.probeKeyPath, tc, 0o600); e != nil {
				t.Fatal(e)
			}
			grant := r.grantFor(t, nil)
			assertEnd(t, r.call(t, probeName, grant, nil), contract.EndRefused, contract.DetailPin)
			if has() {
				t.Fatal("capability reported with an invalid key")
			}
			_ = os.RemoveAll(r.probeKeyPath)
		})
	}
	// Bei jeder Probe neu gelesen: der Schlüssel kommt zurück, ohne Neustart.
	if e := os.WriteFile(r.probeKeyPath, valid, 0o600); e != nil {
		t.Fatal(e)
	}
	if !has() {
		t.Fatal("key not re-read")
	}
	r.answerOnce(t, "reread", nil)
	assertEnd(t, r.call(t, probeName, r.grantFor(t, nil), nil), contract.EndOK, "")
	// Ohne konfigurierten Pfad gibt es die Probe nicht.
	r.e.m.cfg.ProbeKeyPath = ""
	if has() {
		t.Fatal("capability without key path")
	}
	assertEnd(t, r.call(t, probeName, r.grantFor(t, nil), nil), contract.EndRefused, contract.DetailPin)
}

func TestNormalRunsAreUnaffectedByTheProbeBranch(t *testing.T) {
	r := newProbeRig(t)
	r.answerOnce(t, "normal", nil)
	res, err := r.e.call(r.pin.Name, map[string]any{}, r.pin.Commit)
	if err != nil {
		t.Fatal(err)
	}
	assertEnd(t, res, contract.EndOK, "")
	if len(r.requests()) != 0 {
		t.Fatal("a normal run touched the probe endpoint")
	}
}

// Ohne Schlüssel kein probe im Draht: Der Kern sieht „Probe nicht verfügbar“ und schaltet nie live.
func TestToolsListWithoutProbeKeyHasNoProbeField(t *testing.T) {
	e := newEnv(t, nil)
	_ = dialGuard(t, e.sock, "no-probe", 2)
	b, err := json.Marshal(e.listTools().Meta[contract.MetaRunner])
	if err != nil || strings.Contains(string(b), "probe") {
		t.Fatalf("probe on the wire without a key: %s %v", b, err)
	}
}
