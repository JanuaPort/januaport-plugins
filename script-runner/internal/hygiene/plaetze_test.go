package hygiene

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// JanuaPort/januaport#2321 und #2346: jede Sandbox einzeln geprüft. Kein
// gemeinsamer Socket-Ordner, eigene UID je Platz, Anzahl gleich
// JNPT_SCRIPT_RUNNER_PLAETZE. Ausgeliefert sind 8 Plätze.

func platzName(n int) string {
	if n == 1 {
		return "script-runner-sandbox"
	}
	return fmt.Sprintf("script-runner-sandbox-%d", n)
}

// platzUID: ein zusammenhängender Bereich, der 65532 bis 65535 nicht berührt
// (SEC N1 zu #2346).
func platzUID(n int) int { return 64000 + n }

// mitPlaetzen schreibt die aufgelöste Compose neu, nachdem f sie verändert hat.
func mitPlaetzen(t *testing.T, f func(ss map[string]map[string]any)) []byte {
	t.Helper()
	doc := parseYAML(t, readCompose(t))
	ss := servicesOf(t, doc)
	f(ss)
	services := map[string]any{}
	for name, s := range ss {
		services[name] = s
	}
	doc["services"] = services
	out, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestShippedComposeHasEightSlots(t *testing.T) {
	ss := servicesOf(t, parseYAML(t, readCompose(t)))
	env, _ := ss["script-runner"]["environment"].(map[string]any)
	if env["JNPT_SCRIPT_RUNNER_PLAETZE"] != "8" {
		t.Fatalf("PLAETZE = %v", env["JNPT_SCRIPT_RUNNER_PLAETZE"])
	}
	for n := 1; n <= 8; n++ {
		s, ok := ss[platzName(n)]
		if !ok {
			t.Fatalf("%s fehlt", platzName(n))
		}
		if want := fmt.Sprintf("%d:%d", platzUID(n), platzUID(n)); s["user"] != want {
			t.Errorf("%s: user %v, want %s", platzName(n), s["user"], want)
		}
		if s["cpu_shares"] != 512 || s["oom_score_adj"] != 500 {
			t.Errorf("%s: cpu_shares %v, oom_score_adj %v", platzName(n), s["cpu_shares"], s["oom_score_adj"])
		}
	}
	// Die aufgelöste Fassung ist so sauber wie die ausgelieferte.
	if v := CheckCompose(mitPlaetzen(t, func(map[string]map[string]any) {})); len(v) != 0 {
		t.Fatalf("aufgelöste Compose: %v", v)
	}
}

// sockets ist der Socket-Mount (Langform) eines Dienstes; fehlt er, eine leere Karte.
func sockets(s map[string]any) map[string]any {
	list, _ := s["volumes"].([]any)
	if len(list) == 0 {
		return map[string]any{}
	}
	m, ok := list[0].(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return m
}

func subpath(s map[string]any) any {
	v, _ := sockets(s)["volume"].(map[string]any)
	return v["subpath"]
}

func TestEverySlotIsCheckedOnItsOwn(t *testing.T) {
	for n := 1; n <= 8; n++ {
		name := platzName(n)
		uid := platzUID(n)
		other := platzName(n%8 + 1)
		cases := map[string]func(s map[string]any, ss map[string]map[string]any){
			"Netz":         func(s map[string]any, _ map[string]map[string]any) { s["network_mode"] = "bridge" },
			"ipc":          func(s map[string]any, _ map[string]map[string]any) { delete(s, "ipc") },
			"Schreibrecht": func(s map[string]any, _ map[string]map[string]any) { s["read_only"] = false },
			"Speicher":     func(s map[string]any, _ map[string]map[string]any) { s["mem_limit"] = "1g" },
			"Swap":         func(s map[string]any, _ map[string]map[string]any) { delete(s, "memswap_limit") },
			"Seccomp": func(s map[string]any, _ map[string]map[string]any) {
				s["security_opt"] = []string{"no-new-privileges:true"}
			},
			"Befehl":        func(s map[string]any, _ map[string]map[string]any) { s["command"] = []string{"mediator"} },
			"Runtime":       func(s map[string]any, _ map[string]map[string]any) { s["runtime"] = "runc" },
			"kein Neustart": func(s map[string]any, _ map[string]map[string]any) { delete(s, "restart") },
			"PID geteilt":   func(s map[string]any, _ map[string]map[string]any) { s["pid"] = "service:" + other },
			"Schlüsselordner": func(s map[string]any, _ map[string]map[string]any) {
				s["volumes"] = append(s["volumes"].([]any), "/run/jnpt/plugins/script-runner:/k:ro")
			},
			"cpu_shares fehlt": func(s map[string]any, _ map[string]map[string]any) { delete(s, "cpu_shares") },
			"cpu_shares 1024":  func(s map[string]any, _ map[string]map[string]any) { s["cpu_shares"] = 1024 },
			"oom fehlt":        func(s map[string]any, _ map[string]map[string]any) { delete(s, "oom_score_adj") },
			"oom negativ":      func(s map[string]any, _ map[string]map[string]any) { s["oom_score_adj"] = -500 },
			"Dienst fehlt":     func(_ map[string]any, ss map[string]map[string]any) { delete(ss, name) },
			"gemeinsamer Socket-Ordner": func(s map[string]any, ss map[string]map[string]any) {
				sockets(s)["volume"] = map[string]any{"subpath": subpath(ss[other]), "nocopy": true}
			},
			"ganzes Socket-Volume": func(s map[string]any, _ map[string]map[string]any) {
				s["volumes"].([]any)[0] = "sockets:/run/script-runner:ro"
			},
			"Socket-Ordner rw": func(s map[string]any, _ map[string]map[string]any) { sockets(s)["read_only"] = false },
			"Socket anderswo":  func(s map[string]any, _ map[string]map[string]any) { sockets(s)["target"] = "/run/x" },
			"zweiter Socket": func(s map[string]any, ss map[string]map[string]any) {
				s["volumes"] = append(s["volumes"].([]any), sockets(ss[other]))
			},
			"libs fehlt": func(s map[string]any, _ map[string]map[string]any) { s["volumes"] = s["volumes"].([]any)[:1] },
			"UID doppelt": func(s map[string]any, ss map[string]map[string]any) {
				s["user"], s["tmpfs"] = ss[other]["user"], ss[other]["tmpfs"]
			},
			"UID aus #2321":  func(s map[string]any, _ map[string]map[string]any) { setUID(s, 65500+n) },
			"cpu_shares 256": func(s map[string]any, _ map[string]map[string]any) { s["cpu_shares"] = 256 },
			"UID des vermittlers": func(s map[string]any, _ map[string]map[string]any) {
				setUID(s, 65532)
			},
			"UID root": func(s map[string]any, _ map[string]map[string]any) { setUID(s, 0) },
			"UID und tmpfs uneins": func(s map[string]any, _ map[string]map[string]any) {
				s["user"] = fmt.Sprintf("%d:%d", uid-100, uid-100)
			},
		}
		for label, mutate := range cases {
			t.Run(name+"/"+label, func(t *testing.T) {
				if _, ok := servicesOf(t, parseYAML(t, readCompose(t)))[name]; !ok {
					t.Fatalf("%s fehlt in der Compose", name)
				}
				out := mitPlaetzen(t, func(ss map[string]map[string]any) { mutate(ss[name], ss) })
				if v := CheckCompose(out); len(v) == 0 {
					t.Fatal("nicht erkannt")
				}
			})
		}
	}
}

func setUID(s map[string]any, uid int) {
	s["user"] = fmt.Sprintf("%d:%d", uid, uid)
	var tmpfs []any
	for _, line := range s["tmpfs"].([]any) {
		l := regexp.MustCompile(`uid=\d+,gid=\d+`).ReplaceAllString(line.(string), fmt.Sprintf("uid=%d,gid=%d", uid, uid))
		tmpfs = append(tmpfs, l)
	}
	s["tmpfs"] = tmpfs
}

func setEnv(value string) func(map[string]map[string]any) {
	return func(ss map[string]map[string]any) {
		for _, name := range []string{"script-runner", "script-runner-init"} {
			env := ss[name]["environment"].(map[string]any)
			if value == "" {
				delete(env, "JNPT_SCRIPT_RUNNER_PLAETZE")
				continue
			}
			env["JNPT_SCRIPT_RUNNER_PLAETZE"] = value
		}
	}
}

func TestSlotCountMatchesMediator(t *testing.T) {
	cases := map[string]func(map[string]map[string]any){
		"Angabe fehlt": setEnv(""),
		"Angabe 7":     setEnv("7"),
		"Angabe 9":     setEnv("9"),
		"Angabe 0":     setEnv("0"),
		"aus der .env": setEnv("${JNPT_SCRIPT_RUNNER_PLAETZE:-8}"),
		"Init anders": func(ss map[string]map[string]any) {
			ss["script-runner-init"]["environment"].(map[string]any)["JNPT_SCRIPT_RUNNER_PLAETZE"] = "7"
		},
		"Init ohne Angabe": func(ss map[string]map[string]any) { delete(ss["script-runner-init"], "environment") },
		"Init ohne Sockets": func(ss map[string]map[string]any) {
			ss["script-runner-init"]["volumes"] = []string{"libs:/libs"}
		},
		"neunter Dienst": func(ss map[string]map[string]any) {
			b, err := yaml.Marshal(ss[platzName(8)])
			if err != nil {
				panic(err)
			}
			var s map[string]any
			if err := yaml.Unmarshal(b, &s); err != nil {
				panic(err)
			}
			setUID(s, 64009)
			sockets(s)["volume"] = map[string]any{"subpath": "platz-9", "nocopy": true}
			ss["script-runner-sandbox-9"] = s
		},
		"Sockets im abholer": func(ss map[string]map[string]any) {
			s := ss["script-runner-fetcher"]
			s["volumes"] = append(s["volumes"].([]any), "sockets:/run/script-runner:ro")
		},
		"cpu_shares am vermittler":  func(ss map[string]map[string]any) { ss["script-runner"]["cpu_shares"] = 2048 },
		"mem_limit ohne die Plätze": func(ss map[string]map[string]any) { ss["script-runner"]["mem_limit"] = "1g" },
		"GOMEMLIMIT ohne die Plätze": func(ss map[string]map[string]any) {
			ss["script-runner"]["environment"].(map[string]any)["GOMEMLIMIT"] = "400MiB"
		},
		"oom am vermittler": func(ss map[string]map[string]any) { ss["script-runner"]["oom_score_adj"] = -900 },
	}
	for n := 1; n <= 8; n++ {
		name := platzName(n)
		cases["vermittler wartet nicht auf "+name] = func(ss map[string]map[string]any) {
			deps := ss["script-runner"]["depends_on"].([]any)
			ss["script-runner"]["depends_on"] = slices.DeleteFunc(deps, func(v any) bool { return v == name })
		}
	}
	shipped := servicesOf(t, parseYAML(t, readCompose(t)))
	if _, ok := shipped["script-runner-init"]["environment"]; !ok || shipped[platzName(8)] == nil {
		t.Fatal("die Compose kennt noch keine acht Plätze")
	}
	for label, mutate := range cases {
		t.Run(label, func(t *testing.T) {
			if v := CheckCompose(mitPlaetzen(t, mutate)); len(v) == 0 {
				t.Fatal("nicht erkannt")
			}
		})
	}
}

// Jede UID hat im Image einen Nutzer mit Heimat /work, damit sich Skripte in
// jedem Platz gleich verhalten (pwd.getpwuid, ~). 65533 bleibt für die alte
// Compose mit neuem Image (SEC N1 zu #2346).
func TestDockerfileHasUserPerSlot(t *testing.T) {
	b, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "useradd -u 65533 -g 65533 -M -d /work ") {
		t.Error("kein Nutzer 65533 für die alte Compose")
	}
	bereich := fmt.Sprintf("for(u=%d;u<=%d;u++)", platzUID(1), platzUID(contract.MaxPlaetze))
	for _, datei := range []string{">> /etc/passwd", ">> /etc/group"} {
		if !regexp.MustCompile(regexp.QuoteMeta(bereich) + `[^\n]*` + datei).MatchString(s) {
			t.Errorf("keine Einträge %s für %s", datei, bereich)
		}
	}
	if !strings.Contains(s, "/work:/usr/sbin/nologin") {
		t.Error("Heimat /work ohne Login fehlt")
	}
}
