package storagepins

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
)

// Probelauf (#1839, SEC L2): Liste und Freigabe teilen sich eine Prüffunktion.
// Die Zwecke trennen die Domänen in beide Richtungen. probeDoc ist ein
// Platzhalter für die Freigabe; das echte Schema liegt in internal/probegrant.
type probeDoc struct {
	Purpose string `json:"zweck"`
	Version int    `json:"version"`
	Run     string `json:"run_id"`
}

func (d probeDoc) Zweck() string { return d.Purpose }

func signDoc(t *testing.T, key ed25519.PrivateKey, doc any) []byte {
	t.Helper()
	raw, e := json.Marshal(doc)
	if e != nil {
		t.Fatal(e)
	}
	raw, e = gitobjects.Canonical(raw)
	if e != nil {
		t.Fatal(e)
	}
	out, e := json.Marshal(Signed{Manifest: raw, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw))})
	if e != nil {
		t.Fatal(e)
	}
	return out
}

func TestVerifyDocumentIsTheOneVerifierForBothPurposes(t *testing.T) {
	p, k := testKey(t)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	grant := signDoc(t, k, probeDoc{Purpose: ProbePurpose, Version: 1, Run: "r"})
	list := signList(t, k, 1, now)

	var d probeDoc
	if _, e := VerifyDocument(grant, p, ProbePurpose, &d); e != nil || d.Run != "r" {
		t.Fatalf("grant as grant: %v %+v", e, d)
	}
	var m Manifest
	if _, e := VerifyDocument(list, p, Purpose, &m); e != nil || m.Seq != 1 {
		t.Fatalf("list as list: %v", e)
	}
	// Liste ≠ Freigabe und Freigabe ≠ Liste, auch bei gültiger Signatur.
	for name, tc := range map[string]struct {
		raw     []byte
		purpose string
		doc     Document
	}{
		"list_as_grant_schema":   {list, ProbePurpose, &probeDoc{}},
		"list_as_grant_purpose":  {list, ProbePurpose, &Manifest{}},
		"grant_as_list_schema":   {grant, Purpose, &Manifest{}},
		"grant_as_list_purpose":  {grant, Purpose, &probeDoc{}},
		"grant_checked_as_other": {grant, "skriptlaeufer-probe.v2", &probeDoc{}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := VerifyDocument(tc.raw, p, tc.purpose, tc.doc); e == nil {
				t.Fatal("domain confusion accepted")
			}
		})
	}
	if _, _, e := Verify(grant, p, 0, time.Time{}, now); e == nil {
		t.Fatal("grant accepted as pin list")
	}
}

func TestVerifyDocumentRejectsUnknownPurpose(t *testing.T) {
	p, k := testKey(t)
	// Gültig signiert und in sich stimmig, aber der Zweck ist nicht freigegeben.
	raw := signDoc(t, k, probeDoc{Purpose: "skriptlaeufer-irgendwas.v1", Version: 1, Run: "r"})
	if _, e := VerifyDocument(raw, p, "skriptlaeufer-irgendwas.v1", &probeDoc{}); e == nil {
		t.Fatal("unknown purpose accepted")
	}
	if _, e := VerifyDocument(raw, p, "", &probeDoc{}); e == nil {
		t.Fatal("empty purpose accepted")
	}
}

func TestVerifyDocumentStrictSchemaAndSignature(t *testing.T) {
	p, k := testKey(t)
	other, _ := testKey(t)
	good := signDoc(t, k, probeDoc{Purpose: ProbePurpose, Version: 1, Run: "r"})
	var env Signed
	_ = json.Unmarshal(good, &env)
	mutate := func(f func(*Signed)) []byte {
		s := env
		f(&s)
		b, _ := json.Marshal(s)
		return b
	}
	for name, tc := range map[string]struct {
		raw []byte
		key ed25519.PublicKey
	}{
		"foreign_key":       {good, other},
		"tampered_manifest": {mutate(func(s *Signed) { s.Manifest = []byte(`{"run_id":"x","version":1,"zweck":"` + ProbePurpose + `"}`) }), p},
		"tampered_sig":      {mutate(func(s *Signed) { s.Sig = base64.StdEncoding.EncodeToString(make([]byte, 64)) }), p},
		"extra_field":       {signDoc(t, k, map[string]any{"zweck": ProbePurpose, "version": 1, "run_id": "r", "x": 1}), p},
		"case_alias":        {signDoc(t, k, map[string]any{"Zweck": ProbePurpose, "version": 1, "run_id": "r"}), p},
		"missing_field":     {signDoc(t, k, map[string]any{"zweck": ProbePurpose, "version": 1}), p},
		"null_field":        {signDoc(t, k, map[string]any{"zweck": ProbePurpose, "version": 1, "run_id": nil}), p},
		"garbage":           {[]byte("secret-canary"), p},
		"small_order_key":   {good, make(ed25519.PublicKey, 32)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := VerifyDocument(tc.raw, tc.key, ProbePurpose, &probeDoc{}); e == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestProbeNamesAreReservedInLists(t *testing.T) {
	p, k := testKey(t)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for name, reserved := range map[string]bool{
		"probe_a1":      true,
		"probe_":        true,
		"test_0123abcd": true,
		"test_0123abcg": false,
		"probe":         false,
		"probes_a":      false,
		"demo":          false,
	} {
		m := Manifest{Purpose: Purpose, Version: 1, Source: "speicher", Seq: 1, IssuedAt: now.Format(time.RFC3339),
			Pins: []Pin{{Name: name, Commit: "b91ade017420fb8a50c4da7162fc30882502e2ff67bf5deb7ef2e98519647c8e", Path: "scripts/demo", Algo: "sha256"}}}
		_, _, e := Verify(signDoc(t, k, m), p, 0, time.Time{}, now)
		if (e != nil) != reserved {
			t.Errorf("pin %q: reserved=%v, err=%v", name, reserved, e)
		}
	}
}

func TestProbeKeyFixtureIsNeverATrustAnchor(t *testing.T) {
	// Der öffentliche Probe-Testschlüssel (contract/golden/probe_grant_test-key.pub)
	// ist wie der S4b-Testschlüssel nie ein Produktionsanker.
	b := readGolden(t, "../probe_grant_test-key.pub")
	path := t.TempDir() + "/probe-grant.pub"
	if e := os.WriteFile(path, b, 0o600); e != nil {
		t.Fatal(e)
	}
	if _, e := LoadKey(path); e == nil {
		t.Fatal("probe fixture key accepted as trust anchor")
	}
}
