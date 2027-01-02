package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/januaport/januaport-plugins/script-runner/internal/hygiene"
)

// JanuaPort/januaport#2346 P1: `script-runner compose` schreibt die vollständige
// Compose für n Plätze nach stdout (SEC-Auflagen N1 bis N6).

const (
	gib = 1 << 20 // in kB, wie /proc/meminfo
	mib = 1 << 10
)

// rechner sind die Dateien, die der Generator aus /proc liest; leer heißt:
// die Datei fehlt.
type rechner struct {
	memKB                      int64
	pidMax, threadsMax, kernel string
}

// alterKernel zeigt dem Container den pid_max des Rechners (vor 6.14).
var alterKernel = rechner{memKB: 16473212, pidMax: "4194304", threadsMax: "4000000", kernel: "6.8.0-45-generic"}

func (r rechner) mit(memKB int64) rechner { r.memKB = memKB; return r }

func (r rechner) proc(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		if content == "" {
			return
		}
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if r.memKB > 0 {
		write("meminfo", fmt.Sprintf("MemTotal:       %d kB\nMemFree:          1000 kB\nMemAvailable:     2000 kB", r.memKB))
	}
	write("sys/kernel/pid_max", r.pidMax)
	write("sys/kernel/threads-max", r.threadsMax)
	write("sys/kernel/osrelease", r.kernel)
	return dir
}

func erzeuge(t *testing.T, r rechner, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = runCompose(args, r.proc(t), &out, &errOut)
	return out.String(), errOut.String(), code
}

func ausgeliefert(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// kopf sind die Kommentarzeilen, die der Generator vor die Vorlage stellt.
func kopf(t *testing.T, out string) string {
	t.Helper()
	i := strings.Index(out, "\n# Skript-Läufer")
	if i < 0 {
		t.Fatalf("Vorlage fehlt:\n%.400s", out)
	}
	k := out[:i+1]
	for line := range strings.Lines(k) {
		if !strings.HasPrefix(line, "#") {
			t.Fatalf("Zeile vor der Vorlage ist kein Kommentar: %q", line)
		}
	}
	return k
}

// Die ausgelieferte Datei ist `--plaetze 8`: alles außer der Rechnung oben
// byte-gleich.
func TestComposeAchtIstDieAusgelieferteDatei(t *testing.T) {
	out, stderr, code := erzeuge(t, alterKernel, "--plaetze", "8")
	if code != 0 {
		t.Fatalf("Exit %d: %s", code, stderr)
	}
	k := kopf(t, out)
	if got := out[len(k):]; got != ausgeliefert(t) {
		t.Fatalf("weicht von docker-compose.yml ab:\n%s", ersteAbweichung(got, ausgeliefert(t)))
	}
	if !strings.Contains(k, "Plätze: 8 ") {
		t.Errorf("Kopf ohne Zahl: %q", k)
	}
}

func ersteAbweichung(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(al), len(bl)) {
		if al[i] != bl[i] {
			return fmt.Sprintf("Zeile %d: %q, ausgeliefert %q", i+1, al[i], bl[i])
		}
	}
	return fmt.Sprintf("Länge %d, ausgeliefert %d Zeilen", len(al), len(bl))
}

// Jede erzeugte Datei besteht die Compose-Hygiene; die Werte je Platz sind hier
// von Hand gerechnet, nicht aus dem Generator übernommen. Unter acht Plätzen
// bleibt die Grenze des vermittlers bei der von acht: Ein einziges großes
// Ergebnis braucht schon mehr als 768m (Sonde bei einem und zwei Plätzen).
func TestComposeJeZahlDerPlaetze(t *testing.T) {
	for _, tt := range []struct {
		n                 int
		memLimit, goLimit string
		cpuShares         int
	}{
		{1, "1536m", "600MiB", 512},
		{3, "1536m", "600MiB", 512},
		{8, "1536m", "600MiB", 512},
		{9, "1664m", "675MiB", 455},
		{16, "2560m", "1200MiB", 256},
		{100, "13312m", "7500MiB", 40},
		{1000, "128512m", "75000MiB", 4},
	} {
		t.Run(strconv.Itoa(tt.n), func(t *testing.T) {
			out, stderr, code := erzeuge(t, alterKernel, "--plaetze", strconv.Itoa(tt.n))
			if code != 0 {
				t.Fatalf("Exit %d: %s", code, stderr)
			}
			if v := hygiene.CheckCompose([]byte(out)); len(v) != 0 {
				t.Fatalf("Hygiene: %d Verstöße, erste: %v", len(v), v[:min(len(v), 5)])
			}
			pruefeDienste(t, out, tt.n, tt.memLimit, tt.goLimit, tt.cpuShares)
		})
	}
}

type dienst struct {
	User         string            `yaml:"user"`
	Tmpfs        []string          `yaml:"tmpfs"`
	CPUShares    int               `yaml:"cpu_shares"`
	Cpus         int               `yaml:"cpus"`
	MemLimit     string            `yaml:"mem_limit"`
	MemswapLimit string            `yaml:"memswap_limit"`
	Environment  map[string]string `yaml:"environment"`
	DependsOn    any               `yaml:"depends_on"`
}

func dienste(t *testing.T, out string) map[string]dienst {
	t.Helper()
	var doc struct {
		Services map[string]dienst `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Services
}

// pruefeDienste belegt N1 (UID), N2 (Grenze des vermittlers) und N3 (CPU) und
// dass die Zahl an allen Stellen dieselbe ist.
func pruefeDienste(t *testing.T, out string, n int, memLimit, goLimit string, cpuShares int) {
	t.Helper()
	ss := dienste(t, out)
	sandboxen := 0
	for name := range ss {
		if strings.HasPrefix(name, "script-runner-sandbox") {
			sandboxen++
		}
	}
	if sandboxen != n {
		t.Fatalf("%d Sandboxen, want %d", sandboxen, n)
	}
	m := ss["script-runner"]
	if m.MemLimit != memLimit || m.Environment["GOMEMLIMIT"] != goLimit {
		t.Errorf("vermittler %s/%s, want %s/%s", m.MemLimit, m.Environment["GOMEMLIMIT"], memLimit, goLimit)
	}
	for _, s := range []string{"script-runner", "script-runner-init"} {
		if got := ss[s].Environment["JNPT_SCRIPT_RUNNER_PLAETZE"]; got != strconv.Itoa(n) {
			t.Errorf("%s: PLAETZE %q", s, got)
		}
	}
	if deps, _ := m.DependsOn.([]any); len(deps) != n+1 {
		t.Errorf("depends_on: %d, want %d", len(deps), n+1)
	}
	uids := map[int]bool{}
	for i := 1; i <= n; i++ {
		name := "script-runner-sandbox"
		if i > 1 {
			name += "-" + strconv.Itoa(i)
		}
		s := ss[name]
		uid := 64000 + i
		if uid >= 65532 || uids[uid] {
			t.Fatalf("%s: UID %d reserviert oder doppelt", name, uid)
		}
		uids[uid] = true
		if want := fmt.Sprintf("%d:%d", uid, uid); s.User != want {
			t.Fatalf("%s: user %q, want %s", name, s.User, want)
		}
		for _, tmp := range s.Tmpfs {
			if !strings.Contains(tmp, fmt.Sprintf(",uid=%d,gid=%d,", uid, uid)) {
				t.Fatalf("%s: tmpfs %q", name, tmp)
			}
		}
		if len(s.Tmpfs) != 2 || s.CPUShares != cpuShares {
			t.Fatalf("%s: %d tmpfs, cpu_shares %d, want %d", name, len(s.Tmpfs), s.CPUShares, cpuShares)
		}
	}
}

// N6.3: Eingaben sind nur auto oder 1 bis 1000; alles andere endet mit Exit 1
// und schreibt nichts nach stdout.
func TestComposeUngueltigeEingabe(t *testing.T) {
	for _, args := range [][]string{
		{"--plaetze", "0"}, {"--plaetze", "1001"}, {"--plaetze", "-1"}, {"--plaetze", "+3"},
		{"--plaetze", "03"}, {"--plaetze", " 3"}, {"--plaetze", "3 "}, {"--plaetze", ""},
		{"--plaetze", "acht"}, {"--plaetze", "AUTO"}, {"--plaetze", "99999999999999999999"},
		{"--plaetze"}, {"--box"}, {"--plaetze", "8", "9"}, {"8"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr, code := erzeuge(t, alterKernel, args...)
			if code != 1 || out != "" || stderr == "" {
				t.Fatalf("Exit %d, stdout %d Byte, stderr %q", code, len(out), stderr)
			}
		})
	}
}

// N6.3: Nichts aus der Umgebung landet in der Datei.
func TestComposeOhneUmgebung(t *testing.T) {
	ohne, _, _ := erzeuge(t, alterKernel, "--plaetze", "3")
	t.Setenv("JNPT_SCRIPT_RUNNER_PLAETZE", "5")
	t.Setenv("JNPT_SCRIPT_RUNNER_IMAGE", "evil/image")
	t.Setenv("JNPT_SANDBOX_WAECHTER", "rs")
	mit, _, code := erzeuge(t, alterKernel, "--plaetze", "3")
	if code != 0 || mit == "" || mit != ohne {
		t.Fatalf("Exit %d, Ausgabe hängt an der Umgebung", code)
	}
}

// zahl der erzeugten Plätze aus der Datei selbst.
func plaetzeIn(t *testing.T, out string) int {
	t.Helper()
	n, err := strconv.Atoi(dienste(t, out)["script-runner"].Environment["JNPT_SCRIPT_RUNNER_PLAETZE"])
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// N5: auto = (MemTotal - 2048 MiB) / 666 MiB, mindestens 1, höchstens 1000.
// 2048 MiB: Gateway, Abholer, Sockel des vermittlers, Reserve je 512. 666 MiB
// je Platz: Skript 512, Anteil des vermittlers 128, ruhende Sandbox 16, Gateway
// je gleichzeitigem Lauf 10.
func TestComposeAuto(t *testing.T) {
	for _, tt := range []struct {
		name  string
		memKB int64
		want  int
	}{
		{"Messrechner 15,7 GiB", 16473212, 21},
		{"1 GiB", gib, 1},
		{"2 GiB", 2 * gib, 1},
		{"4 GiB", 4 * gib, 3},
		{"genau fünf", (2048 + 5*666) * mib, 5},
		{"ein kB unter fünf", (2048+5*666)*mib - 1, 4},
		{"8 GiB", 8 * gib, 9},
		{"32 GiB", 32 * gib, 46},
		{"1 TiB", 1024 * gib, 1000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, args := range [][]string{nil, {"--plaetze", "auto"}} {
				out, stderr, code := erzeuge(t, alterKernel.mit(tt.memKB), args...)
				if code != 0 {
					t.Fatalf("Exit %d: %s", code, stderr)
				}
				if n := plaetzeIn(t, out); n != tt.want {
					t.Fatalf("%v: %d Plätze, want %d", args, n, tt.want)
				}
				if k := kopf(t, out); !strings.Contains(k, fmt.Sprintf("Plätze: %d ", tt.want)) || !strings.Contains(k, "666 MiB") || !strings.Contains(k, "Gateway 10") {
					t.Errorf("Rechnung fehlt im Kopf: %q", k)
				}
			}
		})
	}
}

// N5: Ist MemTotal unlesbar, entsteht ein Platz, mit Hinweis.
func TestComposeAutoOhneMemTotal(t *testing.T) {
	out, stderr, code := erzeuge(t, alterKernel.mit(0))
	if code != 0 || plaetzeIn(t, out) != 1 {
		t.Fatalf("Exit %d, %s", code, stderr)
	}
	if !strings.Contains(stderr, "MemTotal") || !strings.Contains(kopf(t, out), "MemTotal nicht lesbar") {
		t.Errorf("kein Hinweis: %q", stderr)
	}
}

// N4: je Platz 128 Prozesse und Threads, dazu 4096 für den Rechner. Geprüft
// gegen pid_max und threads-max.
func TestComposeProzessgrenze(t *testing.T) {
	klein := rechner{memKB: 1024 * gib, pidMax: "32768", threadsMax: "128533", kernel: "6.8.0"}
	wenigThreads := rechner{memKB: 1024 * gib, pidMax: "4194304", threadsMax: "20000", kernel: "6.8.0"}
	for _, tt := range []struct {
		name string
		r    rechner
		auto int
		noch string // größte ausdrücklich erlaubte Zahl
		zu   string
	}{
		{"pid_max 32768", klein, 224, "224", "225"},
		{"threads-max 20000", wenigThreads, 124, "124", "125"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, stderr, code := erzeuge(t, tt.r)
			if code != 0 || plaetzeIn(t, out) != tt.auto {
				t.Fatalf("auto: Exit %d, %s", code, stderr)
			}
			if k := kopf(t, out); !strings.Contains(k, "gesenkt") {
				t.Errorf("Senkung nicht im Kopf: %q", k)
			}
			if _, stderr, code := erzeuge(t, tt.r, "--plaetze", tt.noch); code != 0 {
				t.Fatalf("--plaetze %s: %s", tt.noch, stderr)
			}
			out, stderr, code = erzeuge(t, tt.r, "--plaetze", tt.zu)
			if code != 1 || out != "" || !strings.Contains(stderr, "pid_max") {
				t.Fatalf("--plaetze %s: Exit %d, %d Byte, %q", tt.zu, code, len(out), stderr)
			}
		})
	}
}

// Ab Kernel 6.14 ist pid_max je PID-Namensraum: Der Container sieht den Wert
// des Rechners nicht. auto rechnet dann mit 32768; nur eine ausdrückliche Zahl
// geht darüber, und der nötige Wert steht im Kopf und auf stderr.
func TestComposePidMaxUnsichtbar(t *testing.T) {
	neu := rechner{memKB: 1024 * gib, pidMax: "4194304", threadsMax: "4000000"}
	for _, kernel := range []string{"6.14.0", "6.18.44-fc-v5796", "7.0.1", "", "unbekannt"} {
		t.Run("Kernel "+kernel, func(t *testing.T) {
			r := neu
			r.kernel = kernel
			out, stderr, code := erzeuge(t, r)
			if code != 0 || plaetzeIn(t, out) != 224 {
				t.Fatalf("auto: Exit %d, %s", code, stderr)
			}
			if k := kopf(t, out); !strings.Contains(k, "32768") || !strings.Contains(k, "6.14") {
				t.Errorf("Lücke nicht im Kopf: %q", k)
			}
			out, stderr, code = erzeuge(t, r, "--plaetze", "500")
			if code != 0 || plaetzeIn(t, out) != 500 {
				t.Fatalf("500: Exit %d, %s", code, stderr)
			}
			// 500 * 128 + 4096
			if !strings.Contains(kopf(t, out), "68096") || !strings.Contains(stderr, "68096") || !strings.Contains(stderr, "sysctl") {
				t.Errorf("nötiger pid_max fehlt: %q", stderr)
			}
		})
	}
	t.Run("Kernel 6.13 zeigt den Rechner", func(t *testing.T) {
		r := neu
		r.kernel = "6.13.9"
		out, stderr, code := erzeuge(t, r)
		if code != 0 || plaetzeIn(t, out) != 1000 {
			t.Fatalf("Exit %d, %s", code, stderr)
		}
	})
}

// Ohne lesbare Grenzen gilt vorsichtig ein Platz.
func TestComposeOhneProzessgrenze(t *testing.T) {
	for name, r := range map[string]rechner{
		"pid_max fehlt":     {memKB: 64 * gib, threadsMax: "100000", kernel: "6.8.0"},
		"threads-max fehlt": {memKB: 64 * gib, pidMax: "4194304", kernel: "6.8.0"},
		"pid_max Unsinn":    {memKB: 64 * gib, pidMax: "viel", threadsMax: "100000", kernel: "6.8.0"},
	} {
		t.Run(name, func(t *testing.T) {
			out, stderr, code := erzeuge(t, r)
			if code != 0 || plaetzeIn(t, out) != 1 {
				t.Fatalf("auto: Exit %d, %s", code, stderr)
			}
			out, stderr, code = erzeuge(t, r, "--plaetze", "2")
			if code != 1 || out != "" || !strings.Contains(stderr, "nicht lesbar") {
				t.Fatalf("2: Exit %d, %q", code, stderr)
			}
		})
	}
}

// JanuaPort/januaport#2378: Speicher je Platz aus einer festen Liste. Ohne
// Angabe (und mit 512) ist die Ausgabe dieselbe wie zuvor.
func TestComposeSpeicherJePlatzOhneAngabeByteGleich(t *testing.T) {
	for _, args := range [][]string{nil, {"--plaetze", "8"}, {"--plaetze", "3"}} {
		ohne, _, code := erzeuge(t, alterKernel, args...)
		mit, stderr, codeMit := erzeuge(t, alterKernel, append([]string{"--speicher-je-platz", "512"}, args...)...)
		if code != 0 || codeMit != 0 || ohne != mit {
			t.Fatalf("%v: Exit %d/%d, %s", args, code, codeMit, stderr)
		}
	}
}

// Je Stufe feste CPU und Arbeitsplatz an jedem Platz; alle übrigen Schranken
// bleiben (die Hygiene prüft sie weiter).
func TestComposeSpeicherJePlatzStufen(t *testing.T) {
	grosserRechner := alterKernel.mit(64 * gib)
	for _, tt := range []struct {
		wahl, mem, work string
		cpus            int
	}{{"1024", "1024m", "128m", 2}, {"2048", "2048m", "256m", 2}} {
		t.Run(tt.wahl, func(t *testing.T) {
			out, stderr, code := erzeuge(t, grosserRechner, "--speicher-je-platz", tt.wahl, "--plaetze", "9")
			if code != 0 {
				t.Fatalf("Exit %d: %s", code, stderr)
			}
			if v := hygiene.CheckCompose([]byte(out)); len(v) != 0 {
				t.Fatalf("Hygiene: %v", v[:min(len(v), 5)])
			}
			pruefeDienste(t, out, 9, "1664m", "675MiB", 455)
			ss := dienste(t, out)
			for i := 1; i <= 9; i++ {
				name := "script-runner-sandbox"
				if i > 1 {
					name += "-" + strconv.Itoa(i)
				}
				s := ss[name]
				if s.MemLimit != tt.mem || s.MemswapLimit != tt.mem || s.Cpus != tt.cpus {
					t.Fatalf("%s: %s/%s/%d CPU", name, s.MemLimit, s.MemswapLimit, s.Cpus)
				}
				if !strings.HasPrefix(s.Tmpfs[0], "/work:size="+tt.work+",noexec,") || !strings.HasPrefix(s.Tmpfs[1], "/tmp:size=16m,noexec,") {
					t.Fatalf("%s: tmpfs %v", name, s.Tmpfs)
				}
			}
			if got := ss["script-runner"].Environment["JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ"]; got != tt.wahl {
				t.Errorf("vermittler: Speicher je Platz %q", got)
			}
			if !strings.Contains(stderr, "2 CPU-Kerne") {
				t.Errorf("Hinweis auf die CPU-Kerne fehlt: %q", stderr)
			}
		})
	}
}

// auto rechnet mit dem gewählten Speicher: (MemTotal - 2048 MiB) / (Speicher +
// 128 + 16 + 10).
func TestComposeSpeicherAuto(t *testing.T) {
	for _, tt := range []struct {
		wahl, jePlatz string
		want          int
	}{{"1024", "1178 MiB", 11}, {"2048", "2202 MiB", 6}} {
		out, stderr, code := erzeuge(t, alterKernel, "--speicher-je-platz", tt.wahl)
		if code != 0 || plaetzeIn(t, out) != tt.want {
			t.Fatalf("%s: Exit %d, %s", tt.wahl, code, stderr)
		}
		if k := kopf(t, out); !strings.Contains(k, tt.jePlatz) || !strings.Contains(k, "Skript "+tt.wahl) {
			t.Errorf("Rechnung fehlt im Kopf: %q", k)
		}
	}
}

// Ausdrücklich mehr Plätze, als der Arbeitsspeicher mit großen Plätzen trägt,
// werden abgewiesen; stdout bleibt leer.
func TestComposeSpeicherZuVielePlaetze(t *testing.T) {
	for _, tt := range []struct {
		wahl, geht, zu, hoechstens string
	}{{"1024", "11", "12", "höchstens 11 Plätze"}, {"2048", "6", "7", "höchstens 6 Plätze"}} {
		if _, stderr, code := erzeuge(t, alterKernel, "--speicher-je-platz", tt.wahl, "--plaetze", tt.geht); code != 0 {
			t.Fatalf("%s/%s: %s", tt.wahl, tt.geht, stderr)
		}
		out, stderr, code := erzeuge(t, alterKernel, "--speicher-je-platz", tt.wahl, "--plaetze", tt.zu)
		if code != 1 || out != "" || !strings.Contains(stderr, "Arbeitsspeicher") || !strings.Contains(stderr, tt.hoechstens) {
			t.Fatalf("%s/%s: Exit %d, %d Byte, %q", tt.wahl, tt.zu, code, len(out), stderr)
		}
	}
	unlesbar := alterKernel.mit(0)
	if _, stderr, code := erzeuge(t, unlesbar, "--speicher-je-platz", "2048", "--plaetze", "1"); code != 0 {
		t.Fatalf("ein Platz ohne MemTotal: %s", stderr)
	}
	out, stderr, code := erzeuge(t, unlesbar, "--speicher-je-platz", "2048", "--plaetze", "2")
	if code != 1 || out != "" || !strings.Contains(stderr, "MemTotal") {
		t.Fatalf("zwei Plätze ohne MemTotal: Exit %d, %q", code, stderr)
	}
}

// Nur die drei Werte, wörtlich.
func TestComposeSpeicherUngueltig(t *testing.T) {
	for _, wert := range []string{"", "0", "256", "768", "4096", "01024", " 1024", "1024m", "1g"} {
		out, stderr, code := erzeuge(t, alterKernel, "--speicher-je-platz", wert)
		if code != 1 || out != "" || !strings.Contains(stderr, "512, 1024 oder 2048") {
			t.Errorf("%q: Exit %d, %d Byte, %q", wert, code, len(out), stderr)
		}
	}
}
