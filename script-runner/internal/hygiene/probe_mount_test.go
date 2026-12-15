package hygiene

import (
	"os"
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

func TestProbeKeyExceptionIsExactlyOneFileReadOnlyForTheMediator(t *testing.T) {
	deployFinding := func(svc, mount string) bool {
		return slices.Contains(CheckCompose(composeWithExtraMount(t, svc, mount)), svc+": Deploy-Key eingehängt")
	}
	// Der Auslieferungsstand hat die Ausnahme schon; die Zusatzzeilen hängen weitere Mounts an.
	for _, tc := range []struct {
		name, svc, mount string
		finding          bool
	}{
		{"exakte Datei, nur lesend", mediator, probeKeyHostPath + ":" + probeKeyTarget + ":ro", false},
		{"nicht read-only", mediator, probeKeyHostPath + ":/etc/p", true},
		{"rw", mediator, probeKeyHostPath + ":/etc/p:rw", true},
		{"anderes Ziel als das ausgelieferte", mediator, probeKeyHostPath + ":/x:ro", true},
		{"runner-pins.pub", mediator, gitKeyDir + "/runner-pins.pub:/etc/p:ro", true},
		{"Deploy-Key", mediator, gitKeyDir + "/runtime-key:/etc/p:ro", true},
		{"Deploy-Key-Ordner", mediator, gitKeyDir + ":/etc/p:ro", true},
		{"Eltern des Schlüsselordners", mediator, "/run/jnpt/plugins:/etc/p:ro", true},
		{"Pfadumweg zu runner-pins.pub", mediator, probeKeyHostPath + "/../runner-pins.pub:/etc/p:ro", true},
		{"Punktsegment", mediator, gitKeyDir + "/./probe-grant.pub:/etc/p:ro", true},
		{"Nachbardatei", mediator, probeKeyHostPath + ".bak:/etc/p:ro", true},
		{"Variable", mediator, "${PROBE_KEY}:/etc/p:ro", true},
		{"Sandbox", sandbox, probeKeyHostPath + ":/etc/p:ro", true},
		{"Init", initializer, probeKeyHostPath + ":/etc/p:ro", true},
		{"Abholer sieht den Ordner ohnehin", fetcher, probeKeyHostPath + ":/etc/p:ro", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := deployFinding(tc.svc, tc.mount); got != tc.finding {
				t.Fatalf("finding=%v, want %v", got, tc.finding)
			}
		})
	}
}

func TestShippedComposeMountsProbeKeyAsOneReadOnlyFile(t *testing.T) {
	var c compose
	d := yaml.NewDecoder(strings.NewReader(readCompose(t)))
	if err := d.Decode(&c); err != nil {
		t.Fatal(err)
	}
	var found []string
	for name, s := range c.Services {
		for _, m := range s.Volumes {
			if strings.Contains(m, "probe-grant.pub") {
				found = append(found, name+"|"+m)
			}
		}
	}
	want := mediator + "|" + probeKeyHostPath + ":" + probeKeyTarget + ":ro"
	if !slices.Equal(found, []string{want}) {
		t.Fatalf("probe key mounts %v, want exactly %q", found, want)
	}
	// Kein Mount enthält runner-pins.pub oder den Schlüsselordner des Abholers außer beim Abholer.
	for name, s := range c.Services {
		for _, m := range s.Volumes {
			if strings.Contains(m, "runner-pins.pub") {
				t.Fatalf("%s mounts runner-pins.pub: %s", name, m)
			}
		}
	}
	if v := CheckCompose([]byte(readCompose(t))); len(v) != 0 {
		t.Fatal(v)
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
