package hygiene

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Probe-Schlüssel (#1839, #2110, SEC A5): Er liegt im Schlüsselordner des
// Vermittlers, den dieser schon nur lesend sieht. Aus dem Ordner des Deploy-Keys
// bekommt der Vermittler gar nichts, auch nicht die eine Datei von früher. Die
// Langform eines Bind-Mounts hat damit keinen Nutzer mehr.

const oldProbeKeyHostPath = gitKeyDir + "/probe-grant.pub"

// bindLong baut die Langform eines Bind-Mounts. nil lässt create_host_path weg.
func bindLong(source, target string, readOnly bool, createHostPath *bool) map[string]any {
	m := map[string]any{"type": "bind", "source": source, "target": target, "read_only": readOnly}
	if createHostPath != nil {
		m["bind"] = map[string]any{"create_host_path": *createHostPath}
	}
	return m
}

func boolPtr(b bool) *bool { return &b }

// mountLists liest die Mounts je Dienst, unverändert in Kurz- oder Langform.
func mountLists(t *testing.T, src string) map[string][]any {
	t.Helper()
	var raw struct {
		Services map[string]struct {
			Volumes []any `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(src), &raw); err != nil {
		t.Fatal(err)
	}
	out := map[string][]any{}
	for svc, s := range raw.Services {
		out[svc] = s.Volumes
	}
	return out
}

func composeFiles(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{"script-runner/docker-compose.yml": readCompose(t), "box/docker-compose.script-runner.yml": readFile(t, boxRunnerCompose)}
}

func TestNothingFromTheGitKeyDirectoryReachesTheMediator(t *testing.T) {
	const target = "/run/jnpt/probe-grant.pub"
	for name, src := range composeFiles(t) {
		for _, tc := range []struct {
			name, svc string
			mount     any
			finding   bool
		}{
			{"alte Langform", mediator, bindLong(oldProbeKeyHostPath, target, true, boolPtr(false)), true},
			{"Langform ohne create_host_path", mediator, bindLong(oldProbeKeyHostPath, target, true, nil), true},
			{"kurz, nur lesend", mediator, oldProbeKeyHostPath + ":" + target + ":ro", true},
			{"kurz, schreibbar", mediator, oldProbeKeyHostPath + ":/etc/p", true},
			{"runner-pins.pub", mediator, gitKeyDir + "/runner-pins.pub:/etc/p:ro", true},
			{"Deploy-Key", mediator, gitKeyDir + "/runtime-key:/etc/p:ro", true},
			{"Deploy-Key-Ordner", mediator, gitKeyDir + ":/etc/p:ro", true},
			{"Eltern des Schlüsselordners", mediator, "/run/jnpt/plugins:/etc/p:ro", true},
			{"Variable", mediator, "${PROBE_KEY}:/etc/p:ro", true},
			{"Sandbox", sandbox, oldProbeKeyHostPath + ":/etc/p:ro", true},
			{"Init", initializer, oldProbeKeyHostPath + ":/etc/p:ro", true},
			{"Abholer sieht den Ordner ohnehin", fetcher, oldProbeKeyHostPath + ":/etc/p:ro", false},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				var doc map[string]any
				if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
					t.Fatal(err)
				}
				service := doc["services"].(map[string]any)[tc.svc].(map[string]any)
				list, _ := service["volumes"].([]any)
				service["volumes"] = append(list, tc.mount)
				b, err := yaml.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				found := CheckCompose(b)
				// Kurzform: genau der Befund „Deploy-Key“. Langform: schon der Decoder weist sie ab.
				if _, short := tc.mount.(string); short {
					if got := slices.Contains(found, tc.svc+": Deploy-Key eingehängt"); got != tc.finding {
						t.Fatalf("finding=%v, want %v: %v", got, tc.finding, found)
					}
				} else if got := len(found) != 0; got != tc.finding {
					t.Fatalf("finding=%v, want %v: %v", got, tc.finding, found)
				}
			})
		}
	}
}

// Nur die Volume-Langform bleibt (#1096); jede Bind-Langform ist ein Verstoß (deny by default).
func TestOnlyTheVolumeLongFormIsKnown(t *testing.T) {
	for _, tc := range []struct {
		name  string
		entry map[string]any
	}{
		{"harmlose Bind-Langform", bindLong("./seccomp", "/x", true, nil)},
		{"Bind-Langform ohne Anlegen", bindLong("./seccomp", "/x", true, boolPtr(false))},
		{"Volume mit bind-Schlüssel", map[string]any{"type": "volume", "source": "libs", "target": "/x",
			"bind": map[string]any{"create_host_path": false}}},
		{"tmpfs", map[string]any{"type": "tmpfs", "target": "/x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if v := CheckCompose(composeWithExtraMount(t, mediator, tc.entry)); len(v) == 0 {
				t.Fatal("kein Verstoß")
			}
		})
	}
}

func TestShippedComposeHasNoProbeKeyMount(t *testing.T) {
	for name, src := range composeFiles(t) {
		t.Run(name, func(t *testing.T) {
			lists := mountLists(t, src)
			for svc, list := range lists {
				for _, m := range list {
					if s := fmt.Sprint(m); strings.Contains(s, "probe-grant") || strings.Contains(s, "runner-pins.pub") {
						t.Fatalf("%s mounts a single key file: %v", svc, m)
					}
				}
			}
			if !slices.Contains(lists[mediator], any(keyDir+":"+keyDir+":ro")) {
				t.Fatal("der Vermittler sieht seinen Schlüsselordner nicht nur lesend")
			}
			if v := CheckCompose([]byte(src)); len(v) != 0 {
				t.Fatal(v)
			}
		})
	}
}

// Auch die Sonden-Überlagerung und die Sonden kennen keine eigene Quelle mehr.
func TestProbeOverlayMountsNoProbeKeyFile(t *testing.T) {
	for _, path := range []string{"../../probe/compose.probe.yml", "../../probe/probe_test.go", "../../probe/probe_grant_test.go", "../../probe/run.sh"} {
		if strings.Contains(readFile(t, path), "P2_PROBE_KEY_FILE") {
			t.Fatalf("%s: P2_PROBE_KEY_FILE", path)
		}
	}
	for svc, list := range mountLists(t, readFile(t, "../../probe/compose.probe.yml")) {
		for _, m := range list {
			if strings.Contains(fmt.Sprint(m), "probe-grant") {
				t.Fatalf("%s: %v", svc, m)
			}
		}
	}
}

// Der Vermittler liest den Schlüssel aus seinem eigenen, ganz eingehängten
// Ordner: So kommt ein atomar ersetzter Schlüssel ohne Neustart an.
func TestProbeKeyPathIsInTheMediatorKeyFolder(t *testing.T) {
	b, err := os.ReadFile("../../main.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`probeKeyPath\s*=\s*"([^"]+)"`).FindSubmatch(b)
	if m == nil || string(m[1]) != keyDir+"/probe-grant.pub" {
		t.Fatalf("main.go probeKeyPath = %q, want %q", m, keyDir+"/probe-grant.pub")
	}
}

func TestProbeKeyMountIsIdenticalInBoxCopy(t *testing.T) {
	if readFile(t, boxRunnerCompose) != readCompose(t) {
		t.Fatal("box runner compose differs")
	}
}
