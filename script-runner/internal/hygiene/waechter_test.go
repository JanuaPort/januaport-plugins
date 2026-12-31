package hygiene

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// dockerStage ist ein Abschnitt des Dockerfiles ab einer FROM-Zeile; Zeilen
// mit Fortsetzung sind zusammengezogen, Kommentare entfernt.
type dockerStage struct {
	name  string
	from  string
	lines []string
}

func dockerStages(t *testing.T) []dockerStage {
	t.Helper()
	text := strings.ReplaceAll(readFile(t, "../../Dockerfile"), "\\\n", " ")
	var stages []dockerStage
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if strings.EqualFold(f[0], "FROM") {
			st := dockerStage{from: f[1]}
			if len(f) >= 4 && strings.EqualFold(f[2], "AS") {
				st.name = f[3]
			}
			stages = append(stages, st)
			continue
		}
		if len(stages) == 0 {
			t.Fatalf("Anweisung vor der ersten FROM-Zeile: %q", line)
		}
		stages[len(stages)-1].lines = append(stages[len(stages)-1].lines, line)
	}
	return stages
}

func rustStage(t *testing.T) (dockerStage, dockerStage) {
	t.Helper()
	stages := dockerStages(t)
	if len(stages) != 3 {
		t.Fatalf("%d Stages im Dockerfile, erwartet Go-Bau, Rust-Bau und Laufzeit", len(stages))
	}
	return stages[1], stages[2]
}

// R5 (SEC-Planprüfung #1922, angepasst für S1 #1923): Aus waechter-rs/ gelangt
// genau eine Datei ins Image, /usr/local/bin/jnpt-waechter aus dem Rust-Stage,
// 0755. Quellen und Bauordner bleiben im Bau-Stage.
func TestR5RustWaechterReachesImageAsExactlyOneFile(t *testing.T) {
	rust, final := rustStage(t)
	if rust.name == "" {
		t.Fatal("Rust-Stage ohne Namen")
	}
	// Erlaubt sind genau diese Quellen der COPY-Zeilen aus dem Build-Kontext.
	erlaubt := map[string]bool{
		"go.mod": true, "go.sum": true, "main.go": true, "sandbox.go": true, "internal": true, "sandbox/bootstrap.py": true,
		// compose.go und seine eingebettete Vorlage (#2346).
		"compose.go": true, "docker-compose.yml": true,
		"waechter-rs/Cargo.toml": true, "waechter-rs/Cargo.lock": true, "waechter-rs/rust-toolchain.toml": true, "waechter-rs/src": true,
	}
	for _, st := range dockerStages(t) {
		for _, line := range st.lines {
			f := strings.Fields(line)
			if len(f) < 3 || f[0] != "COPY" {
				continue
			}
			var srcs []string
			fromStage := false
			for _, a := range f[1 : len(f)-1] {
				if strings.HasPrefix(a, "--from=") {
					fromStage = true
				} else if !strings.HasPrefix(a, "--") {
					srcs = append(srcs, a)
				}
			}
			if fromStage {
				continue
			}
			for _, src := range srcs {
				if !erlaubt[src] {
					t.Errorf("COPY aus dem Build-Kontext: %q ist nicht erlaubt", src)
				}
				if strings.HasPrefix(src, "waechter-rs") && st.name != rust.name {
					t.Errorf("waechter-rs-Quelle %q außerhalb des Rust-Stages", src)
				}
			}
		}
	}
	var kopien []string
	for _, st := range dockerStages(t) {
		for _, line := range st.lines {
			if strings.HasPrefix(line, "COPY") && strings.Contains(line, "--from="+rust.name) {
				kopien = append(kopien, line)
				if st.name != final.name {
					t.Errorf("Kopie aus dem Rust-Stage im Stage %q", st.name)
				}
			}
		}
	}
	if len(kopien) != 1 {
		t.Fatalf("%d Kopien aus dem Rust-Stage, erwartet genau 1: %q", len(kopien), kopien)
	}
	f := strings.Fields(kopien[0])
	slices.Sort(f[1:3])
	want := []string{"COPY", "--chmod=0755", "--from=" + rust.name, "/out/jnpt-waechter", "/usr/local/bin/jnpt-waechter"}
	if !slices.Equal(f, want) {
		t.Errorf("Kopie = %q, erwartet %q", kopien[0], strings.Join(want, " "))
	}
	for _, line := range final.lines {
		if strings.Contains(line, "waechter-rs") || strings.Contains(line, "cargo") {
			t.Errorf("Laufzeit-Stage nennt den Rust-Bau: %q", line)
		}
	}
	ignore := strings.Split(readFile(t, "../../.dockerignore"), "\n")
	var ganz, target bool
	for _, l := range ignore {
		switch strings.TrimSpace(l) {
		case "waechter-rs":
			ganz = true
		case "waechter-rs/target":
			target = true
		}
	}
	if ganz || !target {
		t.Errorf(".dockerignore: waechter-rs ganz ausgeschlossen (%v) oder waechter-rs/target nicht (%v)", ganz, !target)
	}
	if strings.Contains(readCompose(t), "waechter-rs") {
		t.Error("Compose nennt waechter-rs")
	}
}

// T4 (SEC-Planprüfung #1923): Der Rust-Stage baut gepinnt, gesperrt und
// reproduzierbar.
func TestT4RustStageBuildIsPinnedAndLocked(t *testing.T) {
	rust, _ := rustStage(t)
	m := regexp.MustCompile(`^rust:(\d+\.\d+\.\d+)@sha256:[0-9a-f]{64}$`).FindStringSubmatch(rust.from)
	if m == nil {
		t.Fatalf("Rust-Stage nicht per Version und Index-Digest gepinnt: %q", rust.from)
	}
	toolchain := readFile(t, "../../waechter-rs/rust-toolchain.toml")
	if !strings.Contains(toolchain, `channel = "`+m[1]+`"`) {
		t.Errorf("Rust-Stage %s weicht von rust-toolchain.toml ab", m[1])
	}
	text := strings.Join(rust.lines, "\n")
	for _, want := range []string{"cargo build", "--locked", "--release", "--remap-path-prefix", "RUSTUP_TOOLCHAIN=" + m[1],
		"x86_64-unknown-linux-musl", "aarch64-unknown-linux-musl", "/out/jnpt-waechter"} {
		if !strings.Contains(text, want) {
			t.Errorf("Rust-Stage ohne %q", want)
		}
	}
	cargo := readFile(t, "../../waechter-rs/Cargo.toml")
	if !strings.Contains(cargo, `strip = "symbols"`) || !strings.Contains(cargo, `name = "jnpt-waechter"`) {
		t.Error("Cargo.toml ohne strip = \"symbols\" oder Binary jnpt-waechter")
	}
	deny := readFile(t, "../../waechter-rs/deny.toml")
	for _, want := range []string{`multiple-versions = "deny"`, "x86_64-unknown-linux-musl", "aarch64-unknown-linux-musl"} {
		if !strings.Contains(deny, want) {
			t.Errorf("deny.toml ohne %q", want)
		}
	}
}

// S1: genau serde, serde_json und libc; keine async-Laufzeit.
func TestS1RustDependenciesAreExactlyThree(t *testing.T) {
	cargo := readFile(t, "../../waechter-rs/Cargo.toml")
	_, rest, ok := strings.Cut(cargo, "[dependencies]")
	if !ok {
		t.Fatal("Cargo.toml ohne [dependencies]")
	}
	rest, _, _ = strings.Cut(rest, "\n[")
	var got []string
	for _, l := range strings.Split(rest, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, _, _ := strings.Cut(l, " ")
		got = append(got, k)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"libc", "serde", "serde_json"}) {
		t.Errorf("Abhängigkeiten %v, erwartet libc, serde, serde_json", got)
	}
	lock := readFile(t, "../../waechter-rs/Cargo.lock")
	for _, verboten := range []string{"tokio", "async-std", "futures", "mio", "smol"} {
		if strings.Contains(lock, `name = "`+verboten+`"`) {
			t.Errorf("Cargo.lock enthält %s", verboten)
		}
	}
}

// T6: Jedes unsafe trägt einen SAFETY-Kommentar (clippy prüft es ebenfalls),
// und der Körper von pre_exec besteht nur aus Syscalls: keine Allokation, kein
// Lock, keine Ausgabe.
func TestT6UnsafeIsDocumentedAndPreExecIsSyscallsOnly(t *testing.T) {
	files, err := filepath.Glob("../../waechter-rs/src/*.rs")
	if err != nil || len(files) == 0 {
		t.Fatalf("keine Rust-Quellen: %v", err)
	}
	unsafeRe := regexp.MustCompile(`\bunsafe\b`)
	n := 0
	for _, f := range files {
		lines := strings.Split(readFile(t, f), "\n")
		for i, l := range lines {
			code, _, _ := strings.Cut(l, "//")
			if !unsafeRe.MatchString(code) {
				continue
			}
			n++
			ok := strings.Contains(l, "SAFETY:")
			for j := max(0, i-4); j < i; j++ {
				if strings.Contains(lines[j], "SAFETY:") {
					ok = true
				}
			}
			if !ok {
				t.Errorf("%s:%d: unsafe ohne SAFETY-Kommentar", f, i+1)
			}
		}
	}
	if n == 0 {
		t.Error("kein unsafe gefunden: Wächter ohne Syscalls?")
	}
	sys := readFile(t, "../../waechter-rs/src/system.rs")
	_, body, ok := strings.Cut(sys, "pub fn kind_vorbereiten(")
	if !ok {
		t.Fatal("system.rs ohne kind_vorbereiten")
	}
	body, _, _ = strings.Cut(body, "\n}\n")
	for _, verboten := range []string{"println!", "eprintln!", "format!", "vec!", "String", "Vec", "Box", "Mutex", "to_string", "collect", "clone", "std::fs", "thread"} {
		if strings.Contains(body, verboten) {
			t.Errorf("kind_vorbereiten (läuft zwischen fork und exec) enthält %q", verboten)
		}
	}
	for _, want := range []string{"libc::sigaction", "libc::sigprocmask", "libc::dup2", "libc::fcntl"} {
		if !strings.Contains(body, want) {
			t.Errorf("kind_vorbereiten ohne %s", want)
		}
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
	if !strings.Contains(runSh, `-e JNPT_SANDBOX_WAECHTER="${JNPT_SANDBOX_WAECHTER:-go}"`) {
		t.Error("run.sh reicht JNPT_SANDBOX_WAECHTER nicht an den Sonden-Läufer durch")
	}
	// S1 (#1923): auch die Sonden zu Schalter, T2 und T5 warten zuerst auf den Stack.
	schalter := readFile(t, "../../probe/waechter_schalter_test.go")
	if !strings.HasPrefix(schalter, "//go:build docker") {
		t.Error("waechter_schalter_test.go ohne Build-Tag docker")
	}
	for _, name := range []string{"TestWaechterS1Schalter", "TestWaechterT2Hello", "TestWaechterT5DockerStop"} {
		re := regexp.MustCompile(`(?m)^func ` + name + `\w+\(t \*testing\.T\) \{\n((?:.*\n)*?)\}\n`)
		m := re.FindStringSubmatch(schalter)
		if m == nil {
			t.Errorf("Sonde %s… fehlt", name)
		} else if !strings.HasPrefix(m[1], "\twaechterBereit(t)\n") {
			t.Errorf("%s… wartet nicht zuerst mit waechterBereit(t) auf den Stack", name)
		}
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

// R1 (angepasst für S1 #1923): Der Protokolltest läuft in der Pipeline mit
// gebautem Binary, und zwar als Matrix über beide Wächter: Go (`script-runner
// guard`) und Rust (`jnpt-waechter`, ohne Argumente). Ohne die Variable würde er
// dort fehlschlagen (CI=true); beide Workflows, die `go test ./...` fahren, setzen sie.
func TestR1ProtocolTestHasBinaryInEveryGoTestJob(t *testing.T) {
	for _, f := range []string{"script-runner.yml", "script-runner-release.yml"} {
		w := readWorkflow(t, workflowDir+f)
		unit := w.Jobs["unit"]
		got := map[string]map[string]string{}
		for _, inc := range unit.Strategy.Matrix.Include {
			got[inc["waechter"]] = inc
		}
		if len(got) != 2 || got["go"]["bin"] != "script-runner" || got["go"]["args"] != "guard" ||
			got["rs"]["bin"] != "jnpt-waechter" || got["rs"]["args"] != "" {
			t.Errorf("%s: unit-Matrix %v, erwartet go (script-runner, guard) und rs (jnpt-waechter, ohne Argumente)", f, unit.Strategy.Matrix.Include)
		}
		if unit.Strategy.FailFast == nil || *unit.Strategy.FailFast {
			t.Errorf("%s: unit-Matrix ohne fail-fast: false", f)
		}
		var goBuild, rsBuild, getestet bool
		for _, step := range unit.Steps {
			if strings.Contains(step.Run, "go build") && strings.Contains(step.Run, "script-runner") && strings.Contains(step.Run, "-o ") {
				goBuild = true
			}
			if strings.Contains(step.Run, "cargo build --release --locked") && strings.Contains(step.If, "matrix.waechter == 'rs'") &&
				strings.Contains(step.Run, "x86_64-unknown-linux-musl") && strings.Contains(step.Run, "jnpt-waechter") {
				rsBuild = true
			}
			if strings.Contains(step.Run, "go test") && strings.Contains(step.Run, "./...") {
				getestet = step.Env["JNPT_GUARD_BIN"] == "${{ runner.temp }}/${{ matrix.bin }}" && step.Env["JNPT_GUARD_ARGS"] == "${{ matrix.args }}"
			}
		}
		if !goBuild || !rsBuild || !getestet {
			t.Errorf("%s: unit baut das Go-Binary (%v), das Rust-Binary als musl (%v) und setzt JNPT_GUARD_BIN/JNPT_GUARD_ARGS aus der Matrix für go test (%v) nicht", f, goBuild, rsBuild, getestet)
		}
	}
}

// S1 (#1923): Die Docker-Sonden laufen als Matrix gegen beide Wächter, in der
// CI und in der Release-Strecke; JNPT_SANDBOX_WAECHTER kommt aus der Matrix.
func TestS1ProbesRunAgainstBothGuards(t *testing.T) {
	for _, f := range []string{"script-runner.yml", "script-runner-release.yml"} {
		probes := readWorkflow(t, workflowDir+f).Jobs["probes"]
		if !slices.Equal(probes.Strategy.Matrix.Waechter, []string{"go", "rs"}) {
			t.Errorf("%s: probes-Matrix %v, erwartet [go rs]", f, probes.Strategy.Matrix.Waechter)
		}
		if probes.Strategy.FailFast == nil || *probes.Strategy.FailFast {
			t.Errorf("%s: probes-Matrix ohne fail-fast: false", f)
		}
		if !strings.Contains(probes.text(), "JNPT_SANDBOX_WAECHTER=${{ matrix.waechter }}") {
			t.Errorf("%s: probes reicht JNPT_SANDBOX_WAECHTER nicht aus der Matrix durch", f)
		}
	}
}

// T4: Die Release-Strecke fährt vor dem Bauen dieselben Rust-Prüfungen wie die
// CI, auf dem getaggten Stand, mit exakt gepinnten Werkzeugen.
func TestT4ReleaseRunsRustChecksBeforeBuild(t *testing.T) {
	w := readWorkflow(t, releaseWorkflow)
	unit := w.Jobs["unit"]
	if !slices.Equal(w.Jobs["build"].needs(), []string{"unit"}) {
		t.Fatal("build wartet nicht auf unit")
	}
	for _, want := range []string{
		"cargo fmt --check",
		"cargo clippy --locked --all-targets -- -D warnings -D clippy::undocumented_unsafe_blocks",
		"cargo test --locked",
		"cargo deny --locked check",
	} {
		found := false
		for _, step := range unit.Steps {
			if strings.Contains(step.Run, want) && strings.Contains(step.If, "matrix.waechter == 'rs'") {
				found = true
			}
		}
		if !found {
			t.Errorf("Release-unit ohne Schritt für die Matrixzelle rs mit %q", want)
		}
	}
	if !regexp.MustCompile(`cargo install cargo-deny --locked --version \d+\.\d+\.\d+`).MatchString(unit.text()) {
		t.Error("Release-unit: cargo-deny nicht mit exakter Version installiert")
	}
	if !strings.Contains(unit.text(), "rustc --version") {
		t.Error("Release-unit prüft die Toolchain-Version nicht gegen rust-toolchain.toml")
	}
	for _, step := range unit.Steps {
		for _, cmd := range strings.Split(step.Run, "\n") {
			if strings.Contains(cmd, "cargo ") && !strings.Contains(cmd, "--locked") && !strings.Contains(cmd, "cargo fmt") {
				t.Errorf("Release-unit: cargo-Aufruf ohne --locked: %q", cmd)
			}
		}
	}
}

// T1 und T3 (SEC-Planprüfung #1923): Der Sandbox-Dienst startet über den
// Unterbefehl `sandbox` mit genau diesem Wert; ein anderer Unterbefehl aus der
// .env wäre eine fremde Rolle in der Sandbox. Beide Compose-Dateien tragen die
// Form (die Box-Kopie ist byte-gleich), die Standardstellung ist go.
const sandboxBefehl = `    command: ["sandbox", "${JNPT_SANDBOX_WAECHTER:-go}"]` + "\n"

func TestT1SandboxCommandIsTheSwitchFormInBothComposeFiles(t *testing.T) {
	for name, quelle := range map[string]string{"script-runner/docker-compose.yml": readCompose(t), "box/docker-compose.script-runner.yml": readFile(t, boxRunnerCompose)} {
		if strings.Count(quelle, sandboxBefehl) != 1 {
			t.Errorf("%s: Sandbox-Befehl nicht genau %q", name, strings.TrimSpace(sandboxBefehl))
		}
		if strings.Contains(quelle, `["guard"]`) || strings.Contains(quelle, "guard-rs") {
			t.Errorf("%s: nennt noch guard", name)
		}
	}
}

func TestT1CheckComposeRestrictsSandboxCommand(t *testing.T) {
	base := readCompose(t)
	if !strings.Contains(base, sandboxBefehl) {
		t.Fatal("Testfehler: Anker für den Sandbox-Befehl fehlt")
	}
	for _, tc := range []struct {
		befehl  string
		erlaubt bool
	}{
		{`["sandbox", "${JNPT_SANDBOX_WAECHTER:-go}"]`, true},
		{`["guard"]`, true},
		{`["${JNPT_SANDBOX_WAECHTER:-guard}"]`, false},
		{`["sandbox", "${JNPT_SANDBOX_WAECHTER:-rs}"]`, false},
		{`["sandbox", "${JNPT_SANDBOX_WAECHTER}"]`, false},
		{`["sandbox", "go"]`, false},
		{`["sandbox", "rs"]`, false},
		{`["sandbox"]`, false},
		{`["mediator"]`, false},
		{`["apphost"]`, false},
		{`["guard-rs"]`, false},
		{`["sandbox", "${JNPT_SANDBOX_WAECHTER:-go}", "extra"]`, false},
		{`["guard", "--x"]`, false},
	} {
		t.Run(tc.befehl, func(t *testing.T) {
			v := CheckCompose([]byte(strings.Replace(base, sandboxBefehl, "    command: "+tc.befehl+"\n", 1)))
			if tc.erlaubt && len(v) != 0 {
				t.Fatalf("zu Unrecht abgewiesen: %v", v)
			}
			if !tc.erlaubt && len(v) == 0 {
				t.Fatal("nicht erkannt")
			}
		})
	}
}

// S1: Der Standard bleibt go, der Schalter steht dokumentiert in .env.example
// (nur als Kommentar, rs ist eine Vorschau bis zur SEC-Abnahme), im
// Betreiber-README, im Changelog, im Vertrag und im Box-Modulvertrag.
func TestS1SwitchIsDocumentedAndDefaultStaysGo(t *testing.T) {
	kv, comments := readKeyValues(t, "../../deploy/.env.example")
	if _, aktiv := kv["JNPT_SANDBOX_WAECHTER"]; aktiv {
		t.Error(".env.example setzt JNPT_SANDBOX_WAECHTER aktiv; der Standard bleibt go (nur Kommentar)")
	}
	if !slices.ContainsFunc(comments, func(c string) bool { return strings.Contains(c, "JNPT_SANDBOX_WAECHTER=rs") }) {
		t.Error(".env.example ohne Kommentarzeile #JNPT_SANDBOX_WAECHTER=rs")
	}
	if !slices.ContainsFunc(comments, func(c string) bool { return strings.Contains(c, "Vorschau") }) {
		t.Error(".env.example nennt rs nicht als Vorschau")
	}
	for _, f := range []string{"../../README.md", "../../CHANGELOG.md", "../../contract/waechter.md", "../../../box/CLAUDE.md"} {
		if !strings.Contains(readFile(t, f), "JNPT_SANDBOX_WAECHTER") {
			t.Errorf("%s nennt JNPT_SANDBOX_WAECHTER nicht", f)
		}
	}
	if !strings.Contains(readFile(t, "../../README.md"), "Vorschau") {
		t.Error("README nennt rs nicht als Vorschau bis zur SEC-Abnahme")
	}
	if !strings.Contains(readFile(t, "../../../ARCHITEKTUR.md"), "jnpt-waechter") {
		t.Error("ARCHITEKTUR.md-Katalogzeile nennt den Rust-Wächter nicht")
	}
}

// R4: Lieferkette des Rust-Wächters genau gepinnt (Abhängigkeiten: TestS1RustDependenciesAreExactlyThree).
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
		"cargo clippy --locked --all-targets -- -D warnings -D clippy::undocumented_unsafe_blocks",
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

// Jede Produktiv-Go-Datei im Modulwurzelordner muss im Build-Stage ankommen; sonst
// baut `go build` im Image nicht (CI-Lauf 49273400813: sandbox.go fehlte, #1923).
func TestRootGoFilesReachBuildStage(t *testing.T) {
	dateien, err := filepath.Glob(filepath.Join("..", "..", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	kopiert := map[string]bool{}
	for _, st := range dockerStages(t) {
		for _, line := range st.lines {
			f := strings.Fields(line)
			if len(f) >= 3 && f[0] == "COPY" {
				for _, a := range f[1 : len(f)-1] {
					kopiert[a] = true
				}
			}
		}
	}
	for _, d := range dateien {
		name := filepath.Base(d)
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		if !kopiert[name] {
			t.Errorf("%s fehlt in den COPY-Zeilen des Dockerfiles", name)
		}
	}
}
