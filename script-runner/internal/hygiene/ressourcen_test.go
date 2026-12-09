package hygiene

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Ressourcengrenzen je Dienst (JanuaPort/januaport#1785): Ohne mem_limit und
// pids_limit nimmt ein hängender oder missbrauchter Dienst dem ganzen Host den
// Speicher oder die Prozesstabelle. Pflicht ist beides in jeder ausgelieferten
// Compose, nicht nur in der Sandbox.

const ebicsComposePath = "../../../ebics-abholer/docker-compose.ebics-abholer.yml"

var memLimitRe = regexp.MustCompile(`^[1-9][0-9]*[mg]$`)

func parseYAML(t *testing.T, src string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func servicesOf(t *testing.T, doc map[string]any) map[string]map[string]any {
	t.Helper()
	raw, ok := doc["services"].(map[string]any)
	if !ok {
		t.Fatal("keine services")
	}
	out := map[string]map[string]any{}
	for name, v := range raw {
		out[name], ok = v.(map[string]any)
		if !ok {
			t.Fatalf("Dienst %s ist kein Objekt", name)
		}
	}
	return out
}

func TestEveryShippedServiceHasResourceLimits(t *testing.T) {
	files := map[string]string{
		"script-runner/docker-compose.yml":     readFile(t, composePath),
		"box/docker-compose.box.yml":           readFile(t, boxComposePath),
		"box/docker-compose.script-runner.yml": readFile(t, boxRunnerCompose),
		"ebics-abholer/docker-compose.*.yml":   readFile(t, ebicsComposePath),
	}
	for file, src := range files {
		for name, svc := range servicesOf(t, parseYAML(t, src)) {
			t.Run(file+"/"+name, func(t *testing.T) {
				mem, _ := svc["mem_limit"].(string)
				if !memLimitRe.MatchString(mem) {
					t.Errorf("mem_limit %v: erwartet Zahl mit m oder g", svc["mem_limit"])
				}
				pids, _ := svc["pids_limit"].(int)
				if pids < 1 {
					t.Errorf("pids_limit %v: erwartet eine positive Zahl", svc["pids_limit"])
				}
			})
		}
	}
}

// mitDienst schreibt die Compose neu, nachdem f den Dienst verändert hat.
func mitDienst(t *testing.T, src, name string, f func(map[string]any)) []byte {
	t.Helper()
	doc := parseYAML(t, src)
	svc := servicesOf(t, doc)[name]
	f(svc)
	out, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCheckComposeNamesMissingResourceLimit(t *testing.T) {
	base := readCompose(t)
	for name := range servicesOf(t, parseYAML(t, base)) {
		for _, key := range []string{"mem_limit", "pids_limit"} {
			t.Run(name+"/"+key, func(t *testing.T) {
				v := CheckCompose(mitDienst(t, base, name, func(s map[string]any) { delete(s, key) }))
				if !slices.ContainsFunc(v, func(m string) bool {
					return strings.HasPrefix(m, name+":") && strings.Contains(m, key+" fehlt")
				}) {
					t.Fatalf("fehlendes %s nicht erkannt: %v", key, v)
				}
			})
		}
	}
}

func TestCheckComposeRejectsUnlimitedResources(t *testing.T) {
	base := readCompose(t)
	for _, tt := range []struct {
		key string
		val any
	}{
		{"mem_limit", "0"}, {"mem_limit", "unlimited"}, {"mem_limit", "512"}, {"mem_limit", "-1"},
		{"pids_limit", -1}, {"pids_limit", 0},
	} {
		t.Run(fmt.Sprintf("%s=%v", tt.key, tt.val), func(t *testing.T) {
			v := CheckCompose(mitDienst(t, base, "script-runner-fetcher", func(s map[string]any) { s[tt.key] = tt.val }))
			if !slices.ContainsFunc(v, func(m string) bool {
				return strings.HasPrefix(m, "script-runner-fetcher:") && strings.Contains(m, tt.key)
			}) {
				t.Fatalf("%s=%v nicht erkannt: %v", tt.key, tt.val, v)
			}
		})
	}
}
