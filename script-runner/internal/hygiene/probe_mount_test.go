package hygiene

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Probelauf (#1839, SEC L1, L8): Der Vermittler bekommt GENAU EINE Ausnahme von
// B3, den öffentlichen Probe-Schlüssel als einzelne Datei, nur lesend. Der
// Pfadvergleich ist exakt; runner-pins.pub, der Deploy-Key und sein Ordner
// bleiben für den Vermittler gesperrt, und für jeden anderen Dienst bleibt
// auch probe-grant.pub gesperrt.

const probeKeyHostPath = gitKeyDir + "/probe-grant.pub"

// probeKeyLong baut die Langform eines Bind-Mounts (H3, SEC R4 P4): create_host_path false, damit Docker bei fehlender Datei keinen
// Ordner anlegt und der Start laut abbricht, statt still ohne Probe zu laufen. nil lässt den Schlüssel weg (Docker-Standard: anlegen).
func probeKeyLong(source, target string, readOnly bool, createHostPath *bool) map[string]any {
	m := map[string]any{"type": "bind", "source": source, "target": target, "read_only": readOnly}
	if createHostPath != nil {
		m["bind"] = map[string]any{"create_host_path": *createHostPath}
	}
	return m
}

func boolPtr(b bool) *bool { return &b }

func TestProbeKeyExceptionIsExactlyOneFileReadOnlyForTheMediator(t *testing.T) {
	deployFinding := func(svc string, mount any) bool {
		return slices.Contains(CheckCompose(composeWithExtraMount(t, svc, mount)), svc+": Deploy-Key eingehängt")
	}
	ok := func(svc string) any { return probeKeyLong(probeKeyHostPath, probeKeyTarget, true, boolPtr(false)) }
	// Der Auslieferungsstand hat die Ausnahme schon; die Zusatzzeilen hängen weitere Mounts an.
	for _, tc := range []struct {
		name, svc string
		mount     any
		finding   bool
	}{
		{"exakte Datei, Langform, nur lesend, ohne Anlegen", mediator, ok(mediator), false},
		{"kurze Schreibweise ist keine Ausnahme mehr", mediator, probeKeyHostPath + ":" + probeKeyTarget + ":ro", true},
		{"Langform ohne create_host_path", mediator, probeKeyLong(probeKeyHostPath, probeKeyTarget, true, nil), true},
		{"Langform mit create_host_path true", mediator, probeKeyLong(probeKeyHostPath, probeKeyTarget, true, boolPtr(true)), true},
		{"Langform nicht read-only", mediator, probeKeyLong(probeKeyHostPath, probeKeyTarget, false, boolPtr(false)), true},
		{"Langform anderes Ziel", mediator, probeKeyLong(probeKeyHostPath, "/x", true, boolPtr(false)), true},
		{"Langform runner-pins.pub", mediator, probeKeyLong(gitKeyDir+"/runner-pins.pub", probeKeyTarget, true, boolPtr(false)), true},
		{"Langform Deploy-Key", mediator, probeKeyLong(gitKeyDir+"/runtime-key", probeKeyTarget, true, boolPtr(false)), true},
		{"Langform Deploy-Key-Ordner", mediator, probeKeyLong(gitKeyDir, probeKeyTarget, true, boolPtr(false)), true},
		{"Langform Eltern des Schlüsselordners", mediator, probeKeyLong("/run/jnpt/plugins", probeKeyTarget, true, boolPtr(false)), true},
		{"Langform Pfadumweg zu runner-pins.pub", mediator, probeKeyLong(probeKeyHostPath+"/../runner-pins.pub", probeKeyTarget, true, boolPtr(false)), true},
		{"Langform Punktsegment", mediator, probeKeyLong(gitKeyDir+"/./probe-grant.pub", probeKeyTarget, true, boolPtr(false)), true},
		{"Langform Nachbardatei", mediator, probeKeyLong(probeKeyHostPath+".bak", probeKeyTarget, true, boolPtr(false)), true},
		{"Langform Variable", mediator, probeKeyLong("${PROBE_KEY}", probeKeyTarget, true, boolPtr(false)), true},
		{"Langform Sandbox", sandbox, ok(sandbox), true},
		{"Langform Init", initializer, ok(initializer), true},
		{"Abholer sieht den Ordner ohnehin", fetcher, probeKeyLong(probeKeyHostPath, "/etc/p", true, boolPtr(false)), false},
		{"nicht read-only (kurz)", mediator, probeKeyHostPath + ":/etc/p", true},
		{"rw (kurz)", mediator, probeKeyHostPath + ":/etc/p:rw", true},
		{"Deploy-Key (kurz)", mediator, gitKeyDir + "/runtime-key:/etc/p:ro", true},
		{"Deploy-Key-Ordner (kurz)", mediator, gitKeyDir + ":/etc/p:ro", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := deployFinding(tc.svc, tc.mount); got != tc.finding {
				t.Fatalf("finding=%v, want %v", got, tc.finding)
			}
		})
	}
}

// Die Langform kennt nur die Schlüssel, die die Compose braucht: ein weiterer Bind-Schlüssel (propagation, selinux, recursive)
// oder ein anderer Typ ist ein Verstoß (deny by default).
func TestBindLongFormKnowsOnlyTheNeededKeys(t *testing.T) {
	for _, tc := range []struct {
		name  string
		entry map[string]any
	}{
		{"propagation", map[string]any{"type": "bind", "source": probeKeyHostPath, "target": probeKeyTarget, "read_only": true,
			"bind": map[string]any{"create_host_path": false, "propagation": "shared"}}},
		{"selinux", map[string]any{"type": "bind", "source": probeKeyHostPath, "target": probeKeyTarget, "read_only": true,
			"bind": map[string]any{"create_host_path": false, "selinux": "z"}}},
		{"consistency", map[string]any{"type": "bind", "source": probeKeyHostPath, "target": probeKeyTarget, "read_only": true, "consistency": "cached",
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

func TestShippedComposeMountsProbeKeyAsOneReadOnlyFileWithoutCreatingIt(t *testing.T) {
	for name, src := range map[string]string{"script-runner/docker-compose.yml": readCompose(t), "box/docker-compose.script-runner.yml": readFile(t, boxRunnerCompose)} {
		t.Run(name, func(t *testing.T) {
			var raw struct {
				Services map[string]struct {
					Volumes []any `yaml:"volumes"`
				} `yaml:"services"`
			}
			if err := yaml.Unmarshal([]byte(src), &raw); err != nil {
				t.Fatal(err)
			}
			var found []any
			for svc, s := range raw.Services {
				for _, m := range s.Volumes {
					if strings.Contains(fmt.Sprint(m), "probe-grant") {
						found = append(found, svc, m)
					}
				}
			}
			want := []any{mediator, map[string]any{"type": "bind", "source": probeKeyHostPath, "target": probeKeyTarget, "read_only": true,
				"bind": map[string]any{"create_host_path": false}}}
			if !reflect.DeepEqual(found, want) {
				t.Fatalf("probe key mounts %v, want exactly %v", found, want)
			}
			// Kein Mount enthält runner-pins.pub.
			if strings.Contains(src, "runner-pins.pub:") {
				t.Fatal("runner-pins.pub eingehängt")
			}
			if v := CheckCompose([]byte(src)); len(v) != 0 {
				t.Fatal(v)
			}
		})
	}
}

// Die Test-Überlagerung der Docker-Sonden ersetzt nur die Quelle und bleibt in derselben Langform (sonst liefe die Sonde
// mit der Kurzform, die die Hygiene nicht mehr kennt).
func TestProbeOverlayKeepsLongForm(t *testing.T) {
	var raw struct {
		Services map[string]struct {
			Volumes []any `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(readFile(t, "../../probe/compose.probe.yml")), &raw); err != nil {
		t.Fatal(err)
	}
	var found []map[string]any
	for _, m := range raw.Services[mediator].Volumes {
		if mm, ok := m.(map[string]any); ok && mm["target"] == probeKeyTarget {
			found = append(found, mm)
		}
		if s, ok := m.(string); ok && strings.Contains(s, "probe-grant") {
			t.Fatalf("Kurzform in der Überlagerung: %s", s)
		}
	}
	if len(found) != 1 || found[0]["type"] != "bind" || found[0]["read_only"] != true {
		t.Fatalf("Überlagerung: %v", found)
	}
	if b, ok := found[0]["bind"].(map[string]any); !ok || b["create_host_path"] != false {
		t.Fatalf("Überlagerung ohne create_host_path false: %v", found[0])
	}
}

// Der Pfad, den der Vermittler liest, ist der Mount-Zielpfad der Compose.
func TestProbeKeyTargetMatchesMediatorConstant(t *testing.T) {
	b, err := os.ReadFile("../../main.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`probeKeyPath\s*=\s*"([^"]+)"`).FindSubmatch(b)
	if m == nil || string(m[1]) != probeKeyTarget {
		t.Fatalf("main.go probeKeyPath = %q, compose target %q", m, probeKeyTarget)
	}
}

func TestProbeKeyMountIsIdenticalInBoxCopy(t *testing.T) {
	if readFile(t, boxRunnerCompose) != readCompose(t) {
		t.Fatal("box runner compose differs")
	}
}
