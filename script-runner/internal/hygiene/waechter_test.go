package hygiene

import (
	"regexp"
	"strings"
	"testing"
)

// R5 (SEC-Planprüfung #1922): Das Rust-Gerüst waechter-rs/ bleibt wirkungslos,
// bis S1 (#1923) es ausdrücklich anbindet. Image und Build-Kontext enthalten
// nichts davon.
func TestR5RustScaffoldNeverReachesImage(t *testing.T) {
	dockerfile := readFile(t, "../../Dockerfile")
	if strings.Contains(dockerfile, "waechter-rs") {
		t.Error("Dockerfile nennt waechter-rs")
	}
	// Erlaubt sind genau diese Quellen der COPY-Zeilen aus dem Build-Kontext.
	erlaubt := map[string]bool{"go.mod": true, "go.sum": true, "main.go": true, "internal": true, "sandbox/bootstrap.py": true}
	for _, line := range strings.Split(dockerfile, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "COPY" || strings.HasPrefix(f[1], "--from=") {
			continue
		}
		for _, src := range f[1 : len(f)-1] {
			if !erlaubt[src] {
				t.Errorf("COPY aus dem Build-Kontext: %q ist nicht erlaubt", src)
			}
		}
	}
	ignore := strings.Split(readFile(t, "../../.dockerignore"), "\n")
	found := false
	for _, l := range ignore {
		if strings.TrimSpace(l) == "waechter-rs" {
			found = true
		}
	}
	if !found {
		t.Error(".dockerignore schließt waechter-rs nicht aus")
	}
	if strings.Contains(readCompose(t), "waechter-rs") {
		t.Error("Compose nennt waechter-rs")
	}
}

// R2: Die Docker-Sonden W1 bis W8 laufen tatsächlich in der Pipeline: Der Job
// probes ruft probe/run.sh ohne Filter, run.sh startet alle Tests mit dem
// Tag docker, und es gibt je Sonde einen TestWaechter*.
func TestR2WaechterProbesRunInCI(t *testing.T) {
	w := readWorkflow(t, workflowDir+"script-runner.yml")
	probes, ok := w.Jobs["probes"]
	if !ok {
		t.Fatal("Job probes fehlt")
	}
	called := false
	for _, step := range probes.Steps {
		if strings.Contains(step.Run, "probe/run.sh") {
			called = true
			if regexp.MustCompile(`\s-run\s`).MatchString(step.Run) {
				t.Errorf("probes filtert mit -run: %q", step.Run)
			}
		}
	}
	if !called {
		t.Error("Job probes ruft probe/run.sh nicht auf")
	}
	runSh := readFile(t, "../../probe/run.sh")
	if !regexp.MustCompile(`go test -tags docker [^\n]*"\$@" \./probe/`).MatchString(runSh) || strings.Contains(runSh, "-run ") {
		t.Error("run.sh startet nicht alle Docker-Sonden (go test -tags docker … \"$@\" ./probe/)")
	}
	src := readFile(t, "../../probe/waechter_test.go")
	if !strings.HasPrefix(src, "//go:build docker") {
		t.Error("waechter_test.go ohne Build-Tag docker")
	}
	for _, name := range []string{"W1", "W2", "W3", "W4", "W5", "W6", "W7", "W8"} {
		re := regexp.MustCompile(`(?m)^func TestWaechter` + name + `\w+\(t \*testing\.T\) \{\n((?:.*\n)*?)\}\n`)
		m := re.FindStringSubmatch(src)
		if m == nil {
			t.Errorf("Sonde TestWaechter%s… fehlt", name)
			continue
		}
		// Die Sonden dürfen nicht von der Reihenfolge der Alt-Sonden abhängen:
		// Die letzte Alt-Sonde startet vermittler und Abholer neu (CI-Lauf 49252340536).
		if !strings.HasPrefix(m[1], "\twaechterBereit(t)\n") {
			t.Errorf("TestWaechter%s… wartet nicht zuerst mit waechterBereit(t) auf den Stack", name)
		}
	}
}

// R1: Der Protokolltest läuft in der Pipeline mit gebautem Binary; ohne die
// Variable würde er dort fehlschlagen (CI=true), und beide Workflows, die
// `go test ./...` fahren, setzen sie.
func TestR1ProtocolTestHasBinaryInEveryGoTestJob(t *testing.T) {
	for _, f := range []string{"script-runner.yml", "script-runner-release.yml"} {
		w := readWorkflow(t, workflowDir+f)
		unit := w.Jobs["unit"]
		var gebaut, getestet bool
		for _, step := range unit.Steps {
			if strings.Contains(step.Run, "go build") && strings.Contains(step.Run, "script-runner") && strings.Contains(step.Run, "-o ") {
				gebaut = true
			}
			if strings.Contains(step.Run, "go test") && strings.Contains(step.Run, "./...") {
				getestet = step.Env["JNPT_GUARD_BIN"] != "" && step.Env["JNPT_GUARD_ARGS"] == "guard"
			}
		}
		if !gebaut || !getestet {
			t.Errorf("%s: unit baut das Binary (%v) und setzt JNPT_GUARD_BIN/JNPT_GUARD_ARGS für go test (%v) nicht", f, gebaut, getestet)
		}
	}
}

// R4: Lieferkette des Rust-Gerüsts genau gepinnt.
func TestR4RustSupplyChainPinned(t *testing.T) {
	rs := "../../waechter-rs/"
	toolchain := readFile(t, rs+"rust-toolchain.toml")
	if !regexp.MustCompile(`(?m)^channel = "\d+\.\d+\.\d+"$`).MatchString(toolchain) {
		t.Errorf("rust-toolchain.toml ohne exakte Version: %q", toolchain)
	}
	cargo := readFile(t, rs+"Cargo.toml")
	for _, want := range []string{`edition = "2024"`, "overflow-checks = true", `panic = "abort"`, "[profile.release]"} {
		if !strings.Contains(cargo, want) {
			t.Errorf("Cargo.toml ohne %q", want)
		}
	}
	if strings.Contains(cargo, "[dependencies]") && regexp.MustCompile(`(?s)\[dependencies\]\s*\n\s*\S`).MatchString(cargo) {
		t.Error("Cargo.toml hat Abhängigkeiten, das Gerüst bleibt leer")
	}
	if !strings.Contains(readFile(t, rs+"Cargo.lock"), "waechter-rs") {
		t.Error("Cargo.lock nicht eingecheckt")
	}
	deny := readFile(t, rs+"deny.toml")
	for _, want := range []string{`unknown-registry = "deny"`, `unknown-git = "deny"`, `yanked = "deny"`, "allow-registry", "crates.io"} {
		if !strings.Contains(deny, want) {
			t.Errorf("deny.toml ohne %q", want)
		}
	}
	for _, copyleft := range []string{"GPL", "AGPL", "LGPL", "MPL", "EUPL"} {
		for _, line := range strings.Split(deny, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "#") && strings.Contains(line, `"`+copyleft) {
				t.Errorf("deny.toml erlaubt Copyleft: %q", line)
			}
		}
	}

	w := readWorkflow(t, workflowDir+"script-runner.yml")
	job, ok := w.Jobs["rust"]
	if !ok {
		t.Fatal("Job rust fehlt")
	}
	text := job.text()
	for _, want := range []string{
		"cargo fmt --check",
		"cargo clippy --locked --all-targets -- -D warnings",
		"cargo test --locked",
		"cargo deny --locked check",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Job rust ohne %q", want)
		}
	}
	if !regexp.MustCompile(`cargo install cargo-deny --locked --version \d+\.\d+\.\d+`).MatchString(text) {
		t.Error("cargo-deny nicht mit exakter Version installiert")
	}
	for _, step := range job.Steps {
		if step.Uses != "" && !regexp.MustCompile(`@[0-9a-f]{40}( |$)`).MatchString(step.Uses) {
			t.Errorf("Action nicht per Commit-SHA gepinnt: %s", step.Uses)
		}
		for _, cmd := range strings.Split(step.Run, "\n") {
			if strings.Contains(cmd, "cargo ") && !strings.Contains(cmd, "--locked") && !strings.Contains(cmd, "cargo fmt") && !strings.Contains(cmd, "cargo --version") {
				t.Errorf("cargo-Aufruf ohne --locked: %q", cmd)
			}
		}
	}
}
