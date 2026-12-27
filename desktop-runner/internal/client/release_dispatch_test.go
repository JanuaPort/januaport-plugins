package client

import (
	"gopkg.in/yaml.v3"
	"os"
	"regexp"
	"strings"
	"testing"
)

func loadWorkflow(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile("../../../.github/workflows/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var w map[string]any
	if err := yaml.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

// #1682: Dispatch-Weg. Der Tag-Job prüft und legt den Tag an, der Bau läuft unverändert im Tag-Lauf.
func TestReleaseDispatchWeg(t *testing.T) {
	w := loadWorkflow(t, "desktop-runner-release.yml")
	on := w["on"].(map[string]any)
	tags := on["push"].(map[string]any)["tags"].([]any)
	if len(tags) != 1 || tags[0] != "desktop-runner-v*" {
		t.Fatal("Tag-Auslöser bleibt")
	}
	inputs := on["workflow_dispatch"].(map[string]any)["inputs"].(map[string]any)
	if len(inputs) != 2 || inputs["version"].(map[string]any)["required"] != true || inputs["ref"].(map[string]any)["default"] != "main" {
		t.Fatal("Eingaben version (Pflicht) und ref (Standard main)")
	}
	if p := w["permissions"].(map[string]any); len(p) != 1 || p["contents"] != "read" {
		t.Fatal("Workflow-Rechte bleiben contents: read")
	}
	jobs := w["jobs"].(map[string]any)
	for _, job := range []string{"build", "sign"} {
		if p, ok := jobs[job].(map[string]any)["permissions"].(map[string]any); ok && (p["contents"] == "write" || p["actions"] == "write") {
			t.Fatal("Schreibrecht nur im Tag- und Publish-Job:", job)
		}
	}
	tests := jobs["tests"].(map[string]any)
	if iff, _ := tests["if"].(string); !strings.Contains(iff, "github.ref_type == 'tag'") {
		t.Fatal("Bau nur am Tag: beide Auslöser laufen durch denselben Bau-Pfad")
	}
	tag := jobs["tag"].(map[string]any)
	if p := tag["permissions"].(map[string]any); len(p) != 2 || p["contents"] != "write" || p["actions"] != "write" {
		t.Fatal("Tag-Job: genau contents und actions write")
	}
	if iff, _ := tag["if"].(string); !strings.Contains(iff, "workflow_dispatch") {
		t.Fatal("Tag-Job nur beim Dispatch")
	}
	steps := tag["steps"].([]any)
	if run, _ := steps[0].(map[string]any)["run"].(string); !strings.Contains(run, "refs/heads/main") {
		t.Fatal("erster Schritt: nur von main aus, bevor Code aus dem Zweig läuft")
	}
	var script string
	var env map[string]any
	for _, raw := range steps {
		s := raw.(map[string]any)
		if run, ok := s["run"].(string); ok {
			if strings.Contains(run, "${{") {
				t.Fatal("L1: Ausdruck im run-Block")
			}
			if strings.Contains(run, "release-tag-check.sh") {
				script = run
				env = s["env"].(map[string]any)
			}
		}
	}
	for _, v := range []string{`release-tag-check.sh "$INPUT_VERSION" "$INPUT_REF"`, "desktop-runner/CHANGELOG.md", "tag -a --cleanup=verbatim -F", "refs/tags/", "gh workflow run desktop-runner-release.yml --ref"} {
		if !strings.Contains(script, v) {
			t.Fatal("Tag-Schritt:", v)
		}
	}
	if env["INPUT_VERSION"] != "${{ inputs.version }}" || env["INPUT_REF"] != "${{ inputs.ref }}" {
		t.Fatal("L1: Eingaben nur über env")
	}
	if strings.Index(script, "tag -a") > strings.Index(script, " push ") || strings.Index(script, " push ") > strings.Index(script, "gh workflow run") {
		t.Fatal("Reihenfolge: Tag anlegen, pushen, Bau starten")
	}
	for _, verboten := range []string{"tag -f", "--force", "push -f", "--delete", "tag -d"} {
		if strings.Contains(script, verboten) {
			t.Fatal("Tags werden nie überschrieben oder gelöscht:", verboten)
		}
	}
	publish := ""
	for _, raw := range jobs["publish"].(map[string]any)["steps"].([]any) {
		if with, ok := raw.(map[string]any)["with"].(map[string]any); ok {
			if s, ok := with["script"].(string); ok {
				publish = s
			}
		}
	}
	for _, v := range []string{"prerelease: true", `make_latest: "false"`} {
		if !strings.Contains(publish, v) {
			t.Fatal("Pre-Release ist Standard:", v)
		}
	}
	if strings.Contains(publish, `make_latest: "true"`) || strings.Contains(publish, "prerelease: false") {
		t.Fatal("Latest hebt nur der Promote-Workflow")
	}
}

// #1682: Auf Latest heben ist ein eigener Workflow mit PO-Freigabe als Pflicht-Eingabe.
func TestPromoteWorkflow(t *testing.T) {
	w := loadWorkflow(t, "desktop-runner-promote.yml")
	on := w["on"].(map[string]any)
	if len(on) != 1 {
		t.Fatal("Promote ausschließlich per Dispatch")
	}
	inputs := on["workflow_dispatch"].(map[string]any)["inputs"].(map[string]any)
	if len(inputs) != 2 || inputs["version"].(map[string]any)["required"] != true || inputs["po_freigabe"].(map[string]any)["required"] != true {
		t.Fatal("Pflicht-Eingaben version und po_freigabe")
	}
	if p := w["permissions"].(map[string]any); len(p) != 1 || p["contents"] != "read" {
		t.Fatal("Workflow-Rechte contents: read")
	}
	jobs := w["jobs"].(map[string]any)
	if len(jobs) != 1 {
		t.Fatal("ein Job")
	}
	job := jobs["promote"].(map[string]any)
	if p := job["permissions"].(map[string]any); len(p) != 2 || p["contents"] != "write" || p["attestations"] != "read" {
		t.Fatal("Promote-Job: genau contents write und attestations read")
	}
	if job["environment"] != nil {
		t.Fatal("PO-Entscheid: keine GitHub-Environment, die Freigabe ist das PO-Ja im Thread")
	}
	if iff, _ := job["if"].(string); !strings.Contains(iff, "refs/heads/main") {
		t.Fatal("Promote nur von main aus")
	}
	runs := ""
	for _, raw := range job["steps"].([]any) {
		s := raw.(map[string]any)
		if uses, ok := s["uses"].(string); ok {
			if !regexp.MustCompile(`^[\w/-]+@[0-9a-f]{40}$`).MatchString(uses) {
				t.Fatal("ungepinnte Action", uses)
			}
			continue
		}
		run := s["run"].(string)
		if strings.Contains(run, "${{") {
			t.Fatal("L1: Ausdruck im run-Block")
		}
		runs += run
		if strings.Contains(run, "release-promote-check.sh") {
			env := s["env"].(map[string]any)
			if env["INPUT_VERSION"] != "${{ inputs.version }}" || env["INPUT_PO_FREIGABE"] != "${{ inputs.po_freigabe }}" {
				t.Fatal("L1: Eingaben nur über env")
			}
		}
	}
	for _, v := range []string{"release-promote-check.sh tag", "release-promote-check.sh vorab", "release-promote-check.sh notiz", "release-promote-check.sh nachher", "prerelease=false", "make_latest=true", "GITHUB_STEP_SUMMARY"} {
		if !strings.Contains(runs, v) {
			t.Fatal("Promote-Schritt:", v)
		}
	}
	if strings.Index(runs, "release-promote-check.sh vorab") > strings.Index(runs, "make_latest=true") {
		t.Fatal("erst prüfen, dann heben")
	}
	// JanuaPort/januaport#2163: vor dem Heben die Dateien laden, Summen und Herkunft prüfen; danach vergleichen.
	heben := strings.Index(runs, "make_latest=true")
	for _, v := range []string{"gh release download", "-p desktop-runner.exe", "-p jnpt-bedienfeld.exe", "-p JanuaPort-Setup.exe", "-p SHA256SUMS", "-p provenance.jsonl",
		"release-promote-check.sh summen", "release-promote-check.sh exe", "for name in $exe", "gh attestation verify",
		"--repo JanuaPort/januaport-plugins", "--signer-workflow JanuaPort/januaport-plugins/.github/workflows/desktop-runner-release.yml",
		`--source-ref "refs/tags/$tag"`} {
		if i := strings.Index(runs, v); i < 0 || i > heben {
			t.Fatal("vor dem Heben:", v)
		}
	}
	if strings.Index(runs, "release-promote-check.sh nachher") < heben {
		t.Fatal("nach dem Heben die Dateien von latest vergleichen")
	}
}
