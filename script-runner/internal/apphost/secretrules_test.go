package apphost

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Werte entstehen zur Laufzeit aus Teilen; kein geheimnisförmiges Literal im Repo.
func join(parts ...string) string { return strings.Join(parts, "") }

const (
	body48 = "Ab3dE6gH9jK2mN5pQ8sT1vW4yZ7bC0eF3hJ6kM9nP2rS5tU8"
	body43 = "Syn3ticTestWert0123456789ABCDEFGHIJKLMNOPQRS"
)

func TestSecretRulesIgnoreOrdinaryNames(t *testing.T) {
	for _, in := range []string{
		"mask-image", "task-list", "risk-level", "desk-top", "ask-me",
		".sk-loading-spinner-container",
		"--sk-loading-spinner-container-size:4px",
		"jnpt_app_config_loader_module",
		"jnpt.app.json",
		".icon{-webkit-mask-image:linear-gradient(#000,transparent);mask-image:none}",
		".task-list-item{list-style:none}.risk-level-high{color:#c00}.desk-top-nav{margin:0}",
		`<div class="sk-loading-spinner-container mask-image task-list risk-level desk-top ask-me"></div>`,
		`!function(e,t){"use strict";var n=e.ask-me||{};function r(e){return e.task-list?e.risk-level:t.desk-top}}(window,{});`,
		"const jnpt_app_config_loader_module = require('./sk-loading-spinner-container.js');",
	} {
		if rule, ok := scanSecret([]byte(in)); ok {
			t.Errorf("%q: Regel %s trifft", in, rule)
		}
	}
}

// A2: Ein Treffer ohne Ziffer und ohne Großbuchstaben ist ein Bezeichner, kein Schlüssel.
func TestSecretRulesNeedDigitOrUppercaseForNamedPrefixes(t *testing.T) {
	lower := "abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz"
	for name, in := range map[string]string{
		"openai": "sk-" + lower, "slack": join("xo", "xb-", lower[:20]), "jnpt": join("jn", "ptapp_", lower[:43]),
	} {
		if rule, ok := scanSecret([]byte(in)); ok {
			t.Errorf("%s: kleingeschriebener Treffer wurde gemeldet (%s)", name, rule)
		}
	}
	for name, in := range map[string]string{
		"openai-ziffer": "sk-" + lower + "7", "openai-gross": "sk-" + lower + "Q",
		"slack-ziffer": join("xo", "xb-", "abcdefghij3"), "jnpt-gross": join("jn", "ptapp_", lower[:30], "Q"),
	} {
		if _, ok := scanSecret([]byte(in)); !ok {
			t.Errorf("%s: echter Treffer fehlt", name)
		}
	}
}

func TestSecretRulesBoundaryInFront(t *testing.T) {
	for _, prefix := range []string{"a", "Z", "7", "_", "-", "disk-", "my_"} {
		for _, token := range []string{"sk-" + body48, join("AK", "IA", "SYNTH3TIC0123456"), join("gh", "p_", body43[:36]), join("xo", "xb-", "1234567890-Ab3dE"), join("jn", "pt_", body43)} {
			if rule, ok := scanSecret([]byte(prefix + token)); ok {
				t.Errorf("%q: trifft trotz Wortzeichen davor (%s)", prefix+token, rule)
			}
		}
	}
}

func TestSecretRulesMatchRealShapesInEveryContext(t *testing.T) {
	tokens := []struct{ rule, token string }{
		{"openai", "sk-" + body48},
		{"openai", "sk-proj-" + body48},
		{"openai", "sk-ant-api03-" + body48},
		{"aws", join("AK", "IA", "SYNTH3TIC0123456")},
		{"aws", join("AS", "IA", "SYNTH3TIC0123456")},
		{"github", join("gh", "p_", body43[:36])},
		{"github", join("gh", "s_", body43)},
		{"github", join("github", "_pat_", body43, "_", body43[:16])},
		{"slack", join("xo", "xb-", "1234567890-Ab3dE6gH9j")},
		{"slack", join("xo", "xp-", "1234567890-Ab3dE6gH9j")},
		{"jnpt", join("jn", "pt_", body43)},
		{"jnpt", join("jn", "ptapp_", body43)},
		{"jnpt", join("jn", "ptapphost_", body43)},
		{"pem_key", join("-----BEGIN ", "PRIVATE KEY-----")},
		{"pem_key", join("-----BEGIN RSA ", "PRIVATE KEY-----")},
		{"pem_cert", join("-----BEGIN ", "CERTIFICATE-----")},
	}
	contexts := map[string]string{
		"zeilenanfang": "", "nach newline": "x = 1\n", "nach doppeltem Anführungszeichen": `k="`,
		"nach Apostroph": "k='", "nach =": "KEY=", "nach :": "k:", "nach Leerzeichen": "token ", "nach Tab": "\t",
		"nach Klammer": "f(",
	}
	for _, tc := range tokens {
		for name, before := range contexts {
			rule, ok := scanSecret([]byte(before + tc.token + " tail"))
			if !ok || rule != tc.rule {
				t.Errorf("%s / %s: Regel %q (ok=%v), erwartet %s", tc.rule, name, rule, ok, tc.rule)
			}
		}
	}
}

func TestSecretRulesMinimumLengths(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		hit      bool
	}{
		{"openai 20", "sk-" + body48[:20], true},
		{"openai 19", "sk-" + body48[:19], false},
		{"aws 16", join("AK", "IA", "SYNTH3TIC0123456"), true},
		{"aws 15", join("AK", "IA", "SYNTH3TIC012345"), false},
		{"aws kleingeschrieben", join("AK", "IA", "abcdefghijklmnop"), false},
		{"github 36", join("gh", "p_", body43[:36]), true},
		{"github 35", join("gh", "p_", body43[:35]), false},
		{"github pat 60", join("github", "_pat_", body43, "_", body43[:16]), true},
		{"github pat 59", join("github", "_pat_", body43, "_", body43[:15]), false},
		{"slack 10", join("xo", "xb-", "123456789A"), true},
		{"slack 9", join("xo", "xb-", "12345678A"), false},
		{"jnpt 20", join("jn", "pt_", body43[:20]), true},
		{"jnpt 19", join("jn", "pt_", body43[:19]), false},
		{"pem public", join("-----BEGIN ", "PUBLIC KEY-----"), false},
	} {
		if _, ok := scanSecret([]byte(tc.in)); ok != tc.hit {
			t.Errorf("%s: Treffer %v, erwartet %v", tc.name, ok, tc.hit)
		}
	}
}

// Ein abgewiesener Kandidat darf einen echten Treffer weiter hinten nicht verdecken.
func TestSecretRulesRejectedCandidateDoesNotHideRealOne(t *testing.T) {
	in := ".sk-loading-spinner-container{} k='" + "sk-" + body48 + "'"
	if rule, ok := scanSecret([]byte(in)); !ok || rule != "openai" {
		t.Fatalf("Regel %q ok=%v", rule, ok)
	}
}

type goldenVector struct {
	Fall     string   `json:"fall"`
	Teile    []string `json:"eingabe_teile"`
	Erwartet *string  `json:"regel"`
}

func readGoldenVectors(t *testing.T) []goldenVector {
	t.Helper()
	b, e := os.ReadFile("../../contract/golden/app_geheimnisregeln.json")
	if e != nil {
		t.Fatal(e)
	}
	var doc struct {
		Format   string         `json:"format"`
		Version  int            `json:"version"`
		Vektoren []goldenVector `json:"vektoren"`
	}
	if e := json.Unmarshal(b, &doc); e != nil {
		t.Fatal(e)
	}
	if doc.Format != "app_geheimnisregeln" || doc.Version != 1 || len(doc.Vektoren) == 0 {
		t.Fatalf("Kopf der Golden-Datei: %q v%d, %d Vektoren", doc.Format, doc.Version, len(doc.Vektoren))
	}
	return doc.Vektoren
}

func TestSecretRulesGoldenVectors(t *testing.T) {
	seen := map[string]bool{}
	positive, negative := map[string]int{}, 0
	for _, v := range readGoldenVectors(t) {
		if v.Fall == "" || seen[v.Fall] {
			t.Fatalf("Fall fehlt oder doppelt: %q", v.Fall)
		}
		seen[v.Fall] = true
		rule, ok := scanSecret([]byte(join(v.Teile...)))
		switch {
		case v.Erwartet == nil && ok:
			t.Errorf("%s: Regel %s trifft, erwartet kein Treffer", v.Fall, rule)
		case v.Erwartet != nil && (!ok || rule != *v.Erwartet):
			t.Errorf("%s: Regel %q (ok=%v), erwartet %s", v.Fall, rule, ok, *v.Erwartet)
		}
		if v.Erwartet == nil {
			negative++
		} else {
			positive[*v.Erwartet]++
		}
	}
	// A1: Je Regel mindestens ein Positiv-Vektor, dazu Negativ-Vektoren.
	for _, name := range secretRuleNames() {
		if positive[name] == 0 {
			t.Errorf("Regel %s hat keinen Positiv-Vektor", name)
		}
	}
	if negative < 10 {
		t.Errorf("zu wenige Negativ-Vektoren: %d", negative)
	}
}

func TestSecretRuleNamesAreTheDocumentedSet(t *testing.T) {
	want := []string{"openai", "aws", "github", "slack", "jnpt", "pem_key", "pem_cert"}
	got := secretRuleNames()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Regelnamen %v, erwartet %v", got, want)
	}
}
