package probegrant

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

// Probe-Freigabe (#1839, SEC L2–L4). Die Golden-Vektoren unter
// contract/golden/probe_grant*.json gelten für Kern und Plugin gleich; der
// Testschlüssel ist öffentlich (Seed: 32 Byte ASCII P) und nie ein Vertrauensanker.

const (
	goldenDir = "../../contract/golden/"
	issuedAt  = "2026-12-15T10:00:00Z"
	runID     = "0b1e4c8a-6f2d-4b7e-9a31-2c5d7e8f9a10"
	runToken  = "jnptrun_EXAMPLE_EXAMPLE_EXAMPLE_EXAMPLE_EXAMPLE_EXA"
	hash64a   = "7557ff927b2f2e82b826087aa80597499207f18b26f1704368ebae6c19e81760"
	hash64b   = "b91ade017420fb8a50c4da7162fc30882502e2ff67bf5deb7ef2e98519647c8e"
)

func testSeed() []byte { return bytes.Repeat([]byte{0x50}, 32) }

func testPrivate() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(testSeed()) }

func tokenSHA() string { h := sha256.Sum256([]byte(runToken)); return hex.EncodeToString(h[:]) }

func baseGrant() Grant {
	return Grant{
		Purpose: storagepins.ProbePurpose, Version: 1, Auftrag: "a1b2c3", Name: "probe_a1b2c3", BaseName: "demo",
		Commit: hash64a, Path: "scripts/demo", ManifestSHA256: hash64b, Libs: hash64a,
		RunID: runID, TokenSHA256: tokenSHA(), IssuedAt: issuedAt,
	}
}

func sign(t *testing.T, key ed25519.PrivateKey, doc any) []byte {
	t.Helper()
	raw, e := json.Marshal(doc)
	if e != nil {
		t.Fatal(e)
	}
	return signRaw(t, key, raw)
}

func signRaw(t *testing.T, key ed25519.PrivateKey, raw []byte) []byte {
	t.Helper()
	canon, e := gitobjects.Canonical(raw)
	if e != nil {
		// Ein Vektor mit doppeltem Schlüssel wird über die Rohbytes signiert.
		canon = raw
	}
	out, e := json.Marshal(storagepins.Signed{Manifest: json.RawMessage(canon), Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, canon))})
	if e != nil {
		t.Fatal(e)
	}
	return append(out, '\n')
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, e := time.Parse(time.RFC3339, s)
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func TestVerifyAcceptsTheValidGrantAndReturnsItsFields(t *testing.T) {
	pub := testPrivate().Public().(ed25519.PublicKey)
	now := mustTime(t, issuedAt).Add(30 * time.Second)
	v, e := Verify(sign(t, testPrivate(), baseGrant()), pub, now)
	if e != nil {
		t.Fatal(e)
	}
	if v.Grant != baseGrant() {
		t.Fatalf("fields changed: %+v", v.Grant)
	}
	if v.Expires != mustTime(t, issuedAt).Add(MaxAge) || len(v.ID) != 64 {
		t.Fatalf("expiry/id: %v %q", v.Expires, v.ID)
	}
}

func TestVerifyAgeAndSkewBoundaries(t *testing.T) {
	pub := testPrivate().Public().(ed25519.PublicKey)
	raw := sign(t, testPrivate(), baseGrant())
	at := mustTime(t, issuedAt)
	for name, tc := range map[string]struct {
		now   time.Time
		valid bool
	}{
		"fresh":               {at, true},
		"two_minutes_exact":   {at.Add(2 * time.Minute), true},
		"two_minutes_one_ns":  {at.Add(2*time.Minute + time.Nanosecond), false},
		"future_two_minutes":  {at.Add(-2 * time.Minute), true},
		"future_over_two_min": {at.Add(-2*time.Minute - time.Nanosecond), false},
		"ten_minutes":         {at.Add(10 * time.Minute), false},
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := Verify(raw, pub, tc.now); (e == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, e)
			}
		})
	}
	if MaxAge != 2*time.Minute || MaxAge >= storagepins.MaxAge || storagepins.Skew != 2*time.Minute {
		t.Fatal("grant lifetime must stay at 2 min with the list's skew")
	}
}

func TestVerifyRejectsMalformedFields(t *testing.T) {
	pub := testPrivate().Public().(ed25519.PublicKey)
	now := mustTime(t, issuedAt)
	for name, mutate := range map[string]func(*Grant){
		"version_2":          func(g *Grant) { g.Version = 2 },
		"name_not_auftrag":   func(g *Grant) { g.Name = "probe_other" },
		"name_without_probe": func(g *Grant) { g.Name = g.Auftrag },
		"auftrag_empty":      func(g *Grant) { g.Auftrag, g.Name = "", "probe_" },
		"auftrag_upper":      func(g *Grant) { g.Auftrag, g.Name = "A1", "probe_A1" },
		"auftrag_too_long":   func(g *Grant) { g.Auftrag = strings.Repeat("a", 43); g.Name = "probe_" + g.Auftrag },
		"base_is_probe":      func(g *Grant) { g.BaseName = "probe_x" },
		"base_empty":         func(g *Grant) { g.BaseName = "" },
		"commit_sha1":        func(g *Grant) { g.Commit = strings.Repeat("a", 40) },
		"commit_upper":       func(g *Grant) { g.Commit = strings.ToUpper(hash64a) },
		"path_dotdot":        func(g *Grant) { g.Path = "scripts/../x" },
		"path_empty":         func(g *Grant) { g.Path = "" },
		"manifest_short":     func(g *Grant) { g.ManifestSHA256 = hash64b[:63] },
		"manifest_empty":     func(g *Grant) { g.ManifestSHA256 = "" },
		"libs_short":         func(g *Grant) { g.Libs = "abc" },
		"run_id_not_uuid":    func(g *Grant) { g.RunID = "nope" },
		"run_id_v1":          func(g *Grant) { g.RunID = "0b1e4c8a-6f2d-1b7e-9a31-2c5d7e8f9a10" },
		"token_sha_short":    func(g *Grant) { g.TokenSHA256 = g.TokenSHA256[:10] },
		"issued_no_z":        func(g *Grant) { g.IssuedAt = "2026-12-15T10:00:00+00:00" },
		"issued_garbage":     func(g *Grant) { g.IssuedAt = "gestern" },
		"purpose_list":       func(g *Grant) { g.Purpose = storagepins.Purpose },
	} {
		t.Run(name, func(t *testing.T) {
			g := baseGrant()
			mutate(&g)
			if _, e := Verify(sign(t, testPrivate(), g), pub, now); e == nil {
				t.Fatal("accepted")
			}
		})
	}
	g := baseGrant()
	g.Libs = ""
	if _, e := Verify(sign(t, testPrivate(), g), pub, now); e != nil {
		t.Fatalf("libs empty must be valid: %v", e)
	}
}

func TestVerifyRejectsOversizedInput(t *testing.T) {
	pub := testPrivate().Public().(ed25519.PublicKey)
	raw := append(bytes.Repeat([]byte(" "), MaxRawBytes), sign(t, testPrivate(), baseGrant())...)
	if _, e := Verify(raw, pub, mustTime(t, issuedAt)); e == nil {
		t.Fatal("oversized grant accepted")
	}
}

// Liste ≠ Freigabe und Freigabe ≠ Liste, mit gültiger Signatur desselben Schlüssels (SEC L2).
func TestDomainSeparationBothWays(t *testing.T) {
	priv := testPrivate()
	pub := priv.Public().(ed25519.PublicKey)
	now := mustTime(t, issuedAt)
	list := sign(t, priv, storagepins.Manifest{Purpose: storagepins.Purpose, Version: 1, Source: "speicher", Seq: 1, IssuedAt: issuedAt, Pins: []storagepins.Pin{}})
	if _, _, e := storagepins.Verify(list, pub, 0, time.Time{}, now); e != nil {
		t.Fatalf("control: list invalid: %v", e)
	}
	if _, e := Verify(list, pub, now); e == nil {
		t.Fatal("pin list accepted as probe grant")
	}
	grant := sign(t, priv, baseGrant())
	if _, _, e := storagepins.Verify(grant, pub, 0, time.Time{}, now); e == nil {
		t.Fatal("probe grant accepted as pin list")
	}
	// Eine Liste mit dem Zweck der Freigabe (und umgekehrt) fällt am Zweck.
	wrong := baseGrant()
	wrong.Purpose = storagepins.Purpose
	if _, e := Verify(sign(t, priv, wrong), pub, now); e == nil {
		t.Fatal("grant with list purpose accepted")
	}
}

func TestBindsCall(t *testing.T) {
	g := baseGrant()
	if e := g.BindsCall(g.Name, runID, runToken, g.Commit); e != nil {
		t.Fatal(e)
	}
	for name, c := range map[string][4]string{
		"other_name":   {"probe_other", runID, runToken, g.Commit},
		"other_run":    {g.Name, "1b1e4c8a-6f2d-4b7e-9a31-2c5d7e8f9a10", runToken, g.Commit},
		"other_token":  {g.Name, runID, "jnptrun_OTHER_EXAMPLE_EXAMPLE_EXAMPLE_EXAMPLE_EXA", g.Commit},
		"empty_token":  {g.Name, runID, "", g.Commit},
		"other_commit": {g.Name, runID, runToken, hash64b},
		"no_commit":    {g.Name, runID, runToken, ""},
		"base_name":    {g.BaseName, runID, runToken, g.Commit},
	} {
		if e := g.BindsCall(c[0], c[1], c[2], c[3]); !errors.Is(e, ErrPin) {
			t.Errorf("%s: want ErrPin, got %v", name, e)
		}
	}
}

func TestBindsBaseAndPackage(t *testing.T) {
	g := baseGrant()
	base := Base{Name: "demo", Path: "scripts/demo", ManifestSHA256: hash64b, Libs: hash64a}
	if e := g.BindsBase(base); e != nil {
		t.Fatal(e)
	}
	if e := g.BindsPackage(hash64b, hash64a); e != nil {
		t.Fatal(e)
	}
	for name, b := range map[string]Base{
		"name":     {Name: "other", Path: "scripts/demo", ManifestSHA256: hash64b, Libs: hash64a},
		"path":     {Name: "demo", Path: "scripts/other", ManifestSHA256: hash64b, Libs: hash64a},
		"manifest": {Name: "demo", Path: "scripts/demo", ManifestSHA256: hash64a, Libs: hash64a},
		"libs":     {Name: "demo", Path: "scripts/demo", ManifestSHA256: hash64b, Libs: hash64b},
		"no_libs":  {Name: "demo", Path: "scripts/demo", ManifestSHA256: hash64b},
	} {
		if e := g.BindsBase(b); !errors.Is(e, ErrState) {
			t.Errorf("base %s: want ErrState, got %v", name, e)
		}
	}
	for name, p := range map[string][2]string{"manifest": {hash64a, hash64a}, "libs": {hash64b, hash64b}, "no_libs": {hash64b, ""}} {
		if e := g.BindsPackage(p[0], p[1]); !errors.Is(e, ErrState) {
			t.Errorf("package %s: want ErrState, got %v", name, e)
		}
	}
}

func TestSeenIsOneShotUntilExpiryAndRAMOnly(t *testing.T) {
	pub := testPrivate().Public().(ed25519.PublicKey)
	at := mustTime(t, issuedAt)
	v, e := Verify(sign(t, testPrivate(), baseGrant()), pub, at)
	if e != nil {
		t.Fatal(e)
	}
	seen := NewSeen()
	if !seen.Claim(v, at) {
		t.Fatal("first claim refused")
	}
	if seen.Claim(v, at.Add(time.Second)) || seen.Claim(v, at.Add(MaxAge)) {
		t.Fatal("replay within lifetime accepted")
	}
	// Nach Fristende ist der Eintrag weg; ein Replay scheitert dann an Verify (Alter).
	if !seen.Claim(v, at.Add(MaxAge+time.Nanosecond)) {
		t.Fatal("entry not pruned after expiry")
	}
	if _, e = Verify(sign(t, testPrivate(), baseGrant()), pub, at.Add(MaxAge+time.Nanosecond)); e == nil {
		t.Fatal("expired grant verifies")
	}
	if seen.Len() != 1 {
		t.Fatalf("list not bounded: %d", seen.Len())
	}
	// Eine neue Instanz (Neustart) kennt nichts.
	if n := NewSeen(); n.Len() != 0 || !n.Claim(v, at) {
		t.Fatal("restart did not forget")
	}
	// Andere Freigabe, anderes Recht.
	g := baseGrant()
	g.RunID = "1b1e4c8a-6f2d-4b7e-9a31-2c5d7e8f9a10"
	v2, e := Verify(sign(t, testPrivate(), g), pub, at)
	if e != nil || v2.ID == v.ID || !seen.Claim(v2, at) {
		t.Fatalf("second grant: %v", e)
	}
}

func TestErrorsCarryNoFields(t *testing.T) {
	pub := testPrivate().Public().(ed25519.PublicKey)
	g := baseGrant()
	g.Name = "probe_SECRET-CANARY"
	_, e := Verify(sign(t, testPrivate(), g), pub, mustTime(t, issuedAt))
	if e == nil || strings.Contains(e.Error(), "CANARY") || !errors.Is(e, ErrPin) {
		t.Fatalf("error echoes input or is not ErrPin: %v", e)
	}
}

// --- Golden-Vektoren (Kern und Plugin gleich) ---

type vector struct {
	Case     string `json:"case"`
	File     string `json:"file"`
	Verifier string `json:"verifier"` // freigabe | liste
	Now      string `json:"now"`
	Valid    bool   `json:"valid"`
}

func otherKey() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x51}, 32)) }

// goldenFiles erzeugt alle Vektoren deterministisch (Ed25519 ist deterministisch).
func goldenFiles(t *testing.T) (map[string][]byte, []vector) {
	t.Helper()
	priv := testPrivate()
	files := map[string][]byte{}
	var vs []vector
	at := mustTime(t, issuedAt)
	rfc := func(d time.Duration) string { return at.Add(d).UTC().Format(time.RFC3339Nano) }
	add := func(name string, raw []byte, verifier string, now time.Time, valid bool) {
		files[name+".json"] = raw
		vs = append(vs, vector{Case: name, File: name + ".json", Verifier: verifier, Now: now.UTC().Format(time.RFC3339Nano), Valid: valid})
	}
	g := baseGrant()
	valid := sign(t, priv, g)
	add("probe_grant", valid, "freigabe", at.Add(30*time.Second), true)
	vs = append(vs, vector{Case: "probe_grant_at_limit", File: "probe_grant.json", Verifier: "freigabe", Now: rfc(MaxAge), Valid: true})
	vs = append(vs, vector{Case: "probe_grant_expired", File: "probe_grant.json", Verifier: "freigabe", Now: rfc(MaxAge + time.Second), Valid: false})
	vs = append(vs, vector{Case: "probe_grant_future_one_minute", File: "probe_grant.json", Verifier: "freigabe", Now: rfc(-time.Minute), Valid: true})
	vs = append(vs, vector{Case: "probe_grant_future_over_two_minutes", File: "probe_grant.json", Verifier: "freigabe", Now: rfc(-2*time.Minute - time.Second), Valid: false})
	vs = append(vs, vector{Case: "probe_grant_as_list", File: "probe_grant.json", Verifier: "liste", Now: rfc(30 * time.Second), Valid: false})
	gl := g
	gl.Libs = ""
	add("probe_grant_libs_empty", sign(t, priv, gl), "freigabe", at.Add(30*time.Second), true)
	list := sign(t, priv, storagepins.Manifest{Purpose: storagepins.Purpose, Version: 1, Source: "speicher", Seq: 1, IssuedAt: issuedAt, Pins: []storagepins.Pin{}})
	add("probe_grant_list_as_grant", list, "freigabe", at.Add(30*time.Second), false)
	add("probe_grant_list_valid", list, "liste", at.Add(30*time.Second), true)
	wp := g
	wp.Purpose = storagepins.Purpose
	add("probe_grant_wrong_purpose", sign(t, priv, wp), "freigabe", at.Add(30*time.Second), false)
	wn := g
	wn.Name = "probe_other"
	add("probe_grant_name_mismatch", sign(t, priv, wn), "freigabe", at.Add(30*time.Second), false)
	wr := g
	wr.RunID = "nope"
	add("probe_grant_bad_run_id", sign(t, priv, wr), "freigabe", at.Add(30*time.Second), false)
	add("probe_grant_foreign_key", sign(t, otherKey(), g), "freigabe", at.Add(30*time.Second), false)
	var env map[string]json.RawMessage
	if e := json.Unmarshal(valid, &env); e != nil {
		t.Fatal(e)
	}
	tamperedPayload := bytes.Replace(valid, []byte(g.RunID), []byte("1b1e4c8a-6f2d-4b7e-9a31-2c5d7e8f9a10"), 1)
	add("probe_grant_tampered_payload", tamperedPayload, "freigabe", at.Add(30*time.Second), false)
	zero, _ := json.Marshal(storagepins.Signed{Manifest: env["manifest"], Sig: base64.StdEncoding.EncodeToString(make([]byte, 64))})
	add("probe_grant_tampered_signature", append(zero, '\n'), "freigabe", at.Add(30*time.Second), false)
	m := map[string]any{}
	b, _ := json.Marshal(g)
	_ = json.Unmarshal(b, &m)
	extra := map[string]any{"extra": 1}
	alias := map[string]any{"Zweck": storagepins.ProbePurpose}
	for k, v := range m {
		extra[k] = v
		if k != "zweck" {
			alias[k] = v
		}
	}
	add("probe_grant_field_extra", sign(t, priv, extra), "freigabe", at.Add(30*time.Second), false)
	add("probe_grant_field_Zweck", sign(t, priv, alias), "freigabe", at.Add(30*time.Second), false)
	dup := strings.Replace(string(canonicalOf(t, g)), `"run_id":"`+g.RunID+`"`, `"run_id":"`+g.RunID+`","run_id":"`+g.RunID+`"`, 1)
	add("probe_grant_duplicate_key", signRaw(t, priv, []byte(dup)), "freigabe", at.Add(30*time.Second), false)
	return files, vs
}

func canonicalOf(t *testing.T, g Grant) []byte {
	t.Helper()
	raw, _ := json.Marshal(g)
	c, e := gitobjects.Canonical(raw)
	if e != nil {
		t.Fatal(e)
	}
	return c
}

func TestGoldenVectorsAreCommittedAndDeterministic(t *testing.T) {
	files, vs := goldenFiles(t)
	exp, e := json.MarshalIndent(vs, "", "  ")
	if e != nil {
		t.Fatal(e)
	}
	files["probe_grant_expectations.json"] = append(exp, '\n')
	if os.Getenv("JNPT_UPDATE_GOLDEN") == "1" {
		var lines []string
		order := []string{}
		for n := range files {
			order = append(order, n)
		}
		sort.Strings(order)
		for _, n := range order {
			if e := os.WriteFile(filepath.Join(goldenDir, n), files[n], 0o644); e != nil {
				t.Fatal(e)
			}
		}
		for _, n := range append(order, "probe_grant_test-key.pub", "probe_grant_test-seed.txt") {
			b, e := os.ReadFile(filepath.Join(goldenDir, n))
			if e != nil {
				t.Fatal(e)
			}
			h := sha256.Sum256(b)
			lines = append(lines, hex.EncodeToString(h[:])+"  "+n)
		}
		if e := os.WriteFile(filepath.Join(goldenDir, "probe_grant_SHA256SUMS"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); e != nil {
			t.Fatal(e)
		}
	}
	for n, want := range files {
		got, e := os.ReadFile(filepath.Join(goldenDir, n))
		if e != nil {
			t.Fatal(n, e)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from the deterministic regeneration (JNPT_UPDATE_GOLDEN=1 go test ./internal/probegrant)", n)
		}
	}
	sumFile, e := os.ReadFile(filepath.Join(goldenDir, "probe_grant_SHA256SUMS"))
	if e != nil {
		t.Fatal(e)
	}
	f := strings.Fields(string(sumFile))
	if len(f) != 2*(len(files)+2) {
		t.Fatalf("SHA256SUMS covers %d files, want %d", len(f)/2, len(files)+2)
	}
	for i := 0; i < len(f); i += 2 {
		b, e := os.ReadFile(filepath.Join(goldenDir, f[i+1]))
		if e != nil {
			t.Fatal(e)
		}
		if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != f[i] {
			t.Errorf("checksum %s", f[i+1])
		}
	}
}

func TestGoldenVectorsVerify(t *testing.T) {
	raw, e := os.ReadFile(filepath.Join(goldenDir, "probe_grant_expectations.json"))
	if e != nil {
		t.Fatal(e)
	}
	var vs []vector
	if e = json.Unmarshal(raw, &vs); e != nil || len(vs) < 18 {
		t.Fatalf("expectations: %v (%d)", e, len(vs))
	}
	keyText, e := os.ReadFile(filepath.Join(goldenDir, "probe_grant_test-key.pub"))
	if e != nil {
		t.Fatal(e)
	}
	pubBytes, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(keyText)))
	if e != nil || !bytes.Equal(pubBytes, testPrivate().Public().(ed25519.PublicKey)) {
		t.Fatal("test key file does not match the documented seed")
	}
	for _, v := range vs {
		t.Run(v.Case, func(t *testing.T) {
			b, e := os.ReadFile(filepath.Join(goldenDir, v.File))
			if e != nil {
				t.Fatal(e)
			}
			now := mustTime(t, v.Now)
			var err error
			switch v.Verifier {
			case "freigabe":
				_, err = Verify(b, pubBytes, now)
			case "liste":
				_, _, err = storagepins.Verify(b, pubBytes, 0, time.Time{}, now)
			default:
				t.Fatal("verifier", v.Verifier)
			}
			if (err == nil) != v.Valid {
				t.Fatalf("valid=%v: %v", v.Valid, err)
			}
		})
	}
}
