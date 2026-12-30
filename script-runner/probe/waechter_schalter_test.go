//go:build docker

package probe

// Sonden zum Wächter-Schalter (JanuaPort/januaport#1923, S1; SEC-Auflagen T1,
// T2, T5). Der Wächter der Sandbox kommt aus JNPT_SANDBOX_WAECHTER (go|rs).
// Der CI-Job probes läuft als Matrix über beide Werte, alle Sonden gegen
// beide Wächter; die Sonden hier prüfen zusätzlich den Schalter selbst.
//
// Neue Sonden beginnen mit waechterBereit(t): Sie hängen nicht von der
// Reihenfolge der Alt-Sonden ab (Lehre aus S0).

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	umgebungWaechter = "JNPT_SANDBOX_WAECHTER"
	// Frist, in der eine abgewiesene Sandbox mehrfach neu gestartet sein muss.
	schalterBeobachtung = 20 * time.Second
)

var (
	projektSchalter = prefix + "-sw"
	projektT2       = prefix + "-t2"
	// registriertRe holt die Werte, die der Wächter in hello meldet, aus der
	// Zeile des vermittlers (ohne die je Instanz neue Kennung).
	registriertRe = regexp.MustCompile(`isolation=(\S+) seccomp=(\S+) profile=(\S+) usable=(\S+)`)
)

// T1: Der Unterbefehl `sandbox` nimmt genau go oder rs. Jeder andere Wert aus
// der .env, auch der Name einer anderen gültigen Rolle, startet nichts: Keine
// Sandbox meldet sich, und der Aufruf endet mit refused/state.
func TestWaechterS1SchalterNimmtNurGoUndRs(t *testing.T) {
	waechterBereit(t)
	for _, tc := range []struct {
		wert        string
		registriert bool
	}{
		{"rs", true}, {"go", true},
		{"unbekannt", false}, {"mediator", false}, {"apphost", false},
	} {
		t.Run(tc.wert, func(t *testing.T) {
			t.Setenv(umgebungWaechter, tc.wert)
			beobachte := time.Duration(0)
			if !tc.registriert {
				beobachte = schalterBeobachtung
			}
			st := starteEigenenStack(t, projektSchalter+"-"+tc.wert, mainFiles, 90*time.Second, beobachte)
			if tc.registriert {
				m := registriertRe.FindStringSubmatch(st.registrierung)
				if m == nil || m[3] != "jnpt" || m[4] != "true" {
					t.Fatalf("Sandbox mit %s nicht bedient: %q", tc.wert, st.registrierung)
				}
				t.Logf("Schalter %s: %s", tc.wert, st.registrierung)
				return
			}
			if st.registrierung != "" {
				t.Fatalf("Sandbox mit %s hat sich registriert: %s", tc.wert, st.registrierung)
			}
			sandboxLog, _ := run("docker", "logs", projektSchalter+"-"+tc.wert+"-script-runner-sandbox-1")
			if !strings.Contains(sandboxLog, "sandbox:") {
				t.Errorf("Sandbox endet ohne ihre Meldung:\n%s", sandboxLog)
			}
			var m map[string]any
			deadline := time.Now().Add(30 * time.Second)
			for time.Now().Before(deadline) {
				_, got, err := tryCall(projektSchalter+"-"+tc.wert, "quick", nil)
				if err == nil {
					m = got
					if m["end"] == "refused" {
						break
					}
				}
				time.Sleep(time.Second)
			}
			if m["end"] != "refused" || m["detail"] != "state" {
				t.Fatalf("Aufruf: %v/%v, want refused/state", m["end"], m["detail"])
			}
			t.Logf("Schalter %s: keine Sandbox, Aufruf %v/%v", tc.wert, m["end"], m["detail"])
		})
	}
}

// T2: hello sagt die Wahrheit, bei beiden Wächtern. Ohne unser Profil
// (Docker-Standard, unconfined) weist der vermittler ab und es läuft kein Job;
// mit unserem Profil melden beide Wächter dieselben Werte für isolation,
// seccomp und profile.
func TestWaechterT2HelloUndAbweisungBeiderWaechter(t *testing.T) {
	waechterBereit(t)
	profile := []struct {
		name       string
		files      []string
		abgewiesen bool
	}{
		{"eigenes", mainFiles, false},
		{"docker-standard", dpFiles, true},
		{"unconfined", ucFiles, true},
	}
	for _, p := range profile {
		t.Run(p.name, func(t *testing.T) {
			werte := map[string]string{}
			for _, wert := range []string{"go", "rs"} {
				t.Run(wert, func(t *testing.T) {
					t.Setenv(umgebungWaechter, wert)
					proj := projektT2 + "-" + p.name + "-" + wert
					st := starteEigenenStack(t, proj, p.files, 60*time.Second, 0)
					m := registriertRe.FindStringSubmatch(st.registrierung)
					if m == nil {
						t.Fatalf("keine Registrierung: %q", st.registrierung)
					}
					if usable := m[4] == "true"; usable == p.abgewiesen {
						t.Errorf("usable = %v bei abgewiesen = %v", usable, p.abgewiesen)
					}
					if p.abgewiesen && m[3] == "jnpt" {
						t.Errorf("profile = jnpt ohne unser Profil: %q", st.registrierung)
					}
					if !p.abgewiesen && (m[3] != "jnpt" || m[2] != "2") {
						t.Errorf("mit unserem Profil: profile=%s seccomp=%s", m[3], m[2])
					}
					if p.abgewiesen {
						if !strings.Contains(st.meta, `"isolation":"invalid"`) || st.tools != 0 {
							t.Errorf("nicht fail-closed: tools=%d %s", st.tools, st.meta)
						}
						if _, got, err := tryCall(proj, "quick", nil); err != nil || got["end"] != "refused" || got["detail"] != "state" {
							t.Errorf("Aufruf ohne unser Profil: %v (Fehler %v), want refused/state", got, err)
						}
					}
					werte[wert] = fmt.Sprintf("isolation=%s seccomp=%s profile=%s", m[1], m[2], m[3])
					t.Logf("T2 %s/%s: %s", p.name, wert, werte[wert])
				})
			}
			if werte["go"] != werte["rs"] {
				t.Errorf("hello unterscheidet sich: go {%s} rs {%s}", werte["go"], werte["rs"])
			}
		})
	}
}

// T5: Zwischen exec und Signal-Setup des Rust-Wächters hat PID 1 keinen
// Handler; ein SIGTERM von außen geht dort verloren (#1785, wie SIG_IGN). W7
// deckt das Fenster, indem `docker stop` unmittelbar nach dem Start kommt,
// vor hello: Erwartet wird ein Ende binnen der Docker-Frist, kein hängender
// Container und danach eine grüne Instanz. Der Abstand zwischen Start und Stop
// wird gestaffelt, damit das Fenster zumindest nahe getroffen wird.
func TestWaechterT5DockerStopDirektNachDemStart(t *testing.T) {
	waechterBereit(t)
	nurPlatz1(t)
	const frist = 3 // Sekunden, docker stop -t
	name := project + sandboxContainer
	defer func() { _, _ = run("docker", "start", name) }() // docker stop startet nicht neu
	must(t, "docker", "stop", "-t", "1", name)
	for _, abstand := range []time.Duration{0, 5 * time.Millisecond, 25 * time.Millisecond, 100 * time.Millisecond, 400 * time.Millisecond} {
		must(t, "docker", "start", name)
		time.Sleep(abstand)
		t0 := time.Now()
		out, err := run("docker", "stop", "-t", fmt.Sprint(frist), name)
		dauer := time.Since(t0)
		if err != nil {
			t.Fatalf("docker stop nach %v: %v\n%s", abstand, err, out)
		}
		t.Logf("T5: docker stop -t %d, %v nach dem Start: %.1f s", frist, abstand, dauer.Seconds())
		if dauer > (frist+5)*time.Second {
			t.Errorf("docker stop dauerte %v, Docker-Frist %d s", dauer, frist)
		}
		if state := strings.TrimSpace(must(t, "docker", "inspect", "-f", "{{.State.Status}}", name)); state != "exited" {
			t.Errorf("Container-Zustand %q nach Stop (Abstand %v), want exited", state, abstand)
		}
	}
	regs := len(instanceRegistrations(t))
	must(t, "docker", "start", name)
	neueInstanzBinnen(t, regs, waechterPlatzFrei)
	if _, m := callReady(t, "quick", nil); m["end"] != "ok" {
		t.Fatalf("Lauf nach dem Neustart: %v", m["end"])
	}
}
