// Package hygiene prüft die Compose des Läufers gegen Vertrag §6, die
// SEC-Zeile 3 und die Compose-Hygiene der Plugins (JanuaPort/januaport#885).
// Ein Wächter für Tests und die Selbstprüfung des Generators (`compose`,
// JanuaPort/januaport#2346); die Regeln sind unabhängig von ihm formuliert.
package hygiene

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// DeniedSyscalls ist die SEC-Liste plus die Ergänzungen aus P0 (Messkommentar
// §1): Sie steht als ausdrückliche EPERM-Regel am Anfang des Profils.
var DeniedSyscalls = []string{
	"ptrace", "process_vm_readv", "process_vm_writev", "unshare", "mount", "umount2",
	"keyctl", "add_key", "request_key", "bpf", "userfaultfd", "perf_event_open",
	"io_uring_setup", "io_uring_enter", "io_uring_register", "setns", "pivot_root",
}

const (
	projectName = "jnpt-plugin-script-runner"
	mediator    = "script-runner"
	sandbox     = "script-runner-sandbox"
	fetcher     = "script-runner-fetcher"
	initializer = "script-runner-init"
	apphost     = "script-runner-apphost"
	socketMount = "sockets:/run/script-runner"
	plaetzeEnv  = "JNPT_SCRIPT_RUNNER_PLAETZE"
	speicherEnv = "JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ"
	// sandboxSwitch ist das einzige Argument des Sandbox-Befehls (SEC T1): Der Wert aus der
	// .env darf nur über den Unterbefehl `sandbox` wirken, der genau go und rs kennt.
	sandboxSwitch = "${JNPT_SANDBOX_WAECHTER:-go}"
	// libsMount ist der Volume mit den entpackten Python-Bibliotheken (#1041):
	// beim vermittler beschreibbar, in jeder Sandbox read-only — der EINE
	// zusätzliche Mount einer Sandbox. Nur der kurzlebige Init sieht ihn ebenfalls voll.
	libsMount = "libs:/libs"
	keyDir    = "/run/jnpt/plugins/script-runner"
	gitKeyDir = "/run/jnpt/plugins/script-runner-git"

	// pluginNet ist das interne Netz der Kern-Compose (internal: true,
	// JanuaPort/januaport#1069): dort hängen nur Gateway und vermittler.
	pluginNet  = "jnpt_plugins"
	gatewayNet = "jnpt_default"
)

// mediatorHealthcheck ist der Healthcheck des vermittlers ohne neuen Code:
// Python des Images gegen /healthz im Container. Der Aktuator liest ihn mit
// HEALTH_DOCKER=1, weil es keinen Host-Port mehr gibt.
var mediatorHealthcheck = []string{"CMD", "python3", "-I", "-c",
	"import urllib.request; urllib.request.urlopen('http://127.0.0.1:8091/healthz', timeout=3)"}

type compose struct {
	Name     string             `yaml:"name"`
	Services map[string]service `yaml:"services"`
	Volumes  map[string]volume  `yaml:"volumes"`
	Networks map[string]network `yaml:"networks"`
}

// service kennt genau die Schlüssel, die die ausgelieferte Compose nutzt,
// dazu die gefährlichen, die checkCommon ausdrücklich verbietet. Alles andere
// weist KnownFields ab (deny by default).
type service struct {
	Profiles    []string          `yaml:"profiles"`
	Image       string            `yaml:"image"`
	Environment map[string]string `yaml:"environment"`
	DependsOn   dependencies      `yaml:"depends_on"`
	Command     []string          `yaml:"command"`
	User        string            `yaml:"user"`
	Privileged  bool              `yaml:"privileged"`
	CapAdd      []string          `yaml:"cap_add"`
	CapDrop     []string          `yaml:"cap_drop"`
	SecurityOpt []string          `yaml:"security_opt"`
	ReadOnly    bool              `yaml:"read_only"`
	NetworkMode string            `yaml:"network_mode"`
	Networks    []string          `yaml:"networks"`
	Ipc         string            `yaml:"ipc"`
	Pid         string            `yaml:"pid"`
	PidsLimit   int               `yaml:"pids_limit"`
	MemLimit    string            `yaml:"mem_limit"`
	MemswapLim  string            `yaml:"memswap_limit"`
	Cpus        float64           `yaml:"cpus"`
	CPUShares   int               `yaml:"cpu_shares"`
	OomScoreAdj int               `yaml:"oom_score_adj"`
	Runtime     string            `yaml:"runtime"`
	Restart     string            `yaml:"restart"`
	Tmpfs       []string          `yaml:"tmpfs"`
	Volumes     mounts            `yaml:"volumes"`
	Ports       []string          `yaml:"ports"`
	Healthcheck *healthcheck      `yaml:"healthcheck"`
	Devices     []string          `yaml:"devices"`
	VolumesFrom []string          `yaml:"volumes_from"`
	UsernsMode  string            `yaml:"userns_mode"`
	Uts         string            `yaml:"uts"`
	Cgroup      string            `yaml:"cgroup"`
	Sysctls     any               `yaml:"sysctls"`
	ExtraHosts  any               `yaml:"extra_hosts"`
}

// mounts accepts the long-form volume mount: it hides staging (#1096) and gives
// each sandbox only its own socket folder (#2321).
// Its own decoder keeps KnownFields: node.Decode would silently accept keys.
type mounts []string

func (ms *mounts) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.SequenceNode {
		return fmt.Errorf("mounts: keine Liste")
	}
	for _, n := range node.Content {
		// Die Plätze 2 bis 8 übernehmen den libs-Mount per Alias (#2321).
		if n.Kind == yaml.AliasNode {
			n = n.Alias
		}
		if n.Kind == yaml.ScalarNode && n.Tag == "!!str" {
			*ms = append(*ms, n.Value)
			continue
		}
		var m struct {
			Type     string `yaml:"type"`
			Source   string `yaml:"source"`
			Target   string `yaml:"target"`
			ReadOnly bool   `yaml:"read_only"`
			Volume   struct {
				Subpath string `yaml:"subpath"`
				NoCopy  bool   `yaml:"nocopy"`
			} `yaml:"volume"`
		}
		b, err := yaml.Marshal(n)
		if err != nil {
			return err
		}
		d := yaml.NewDecoder(bytes.NewReader(b))
		d.KnownFields(true)
		if err := d.Decode(&m); err != nil {
			return err
		}
		if m.Type != "volume" {
			return fmt.Errorf("mounts: nur die Volume-Langform ist erlaubt")
		}
		v := m.Source + ":" + m.Target
		if m.ReadOnly {
			v += ":ro"
		}
		v += ":subpath=" + m.Volume.Subpath
		if m.Volume.NoCopy {
			v += ":nocopy"
		}
		*ms = append(*ms, v)
	}
	return nil
}

// dependencies accepts Compose's list and condition map while preserving
// deny-by-default decoding (in particular, no required:false dependency).
type dependencies map[string]string

func (ds *dependencies) UnmarshalYAML(node *yaml.Node) error {
	*ds = dependencies{}
	if node.Kind == yaml.SequenceNode {
		var names []string
		if err := node.Decode(&names); err != nil {
			return err
		}
		for _, name := range names {
			(*ds)[name] = "service_started"
		}
		return nil
	}
	var opts map[string]struct {
		Condition string `yaml:"condition"`
	}
	b, err := yaml.Marshal(node)
	if err != nil {
		return err
	}
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(&opts); err != nil {
		return err
	}
	for name, opt := range opts {
		(*ds)[name] = opt.Condition
	}
	return nil
}

type healthcheck struct {
	Test     []string `yaml:"test"`
	Interval string   `yaml:"interval"`
	Timeout  string   `yaml:"timeout"`
	Retries  int      `yaml:"retries"`
}

type volume struct {
	Name     string `yaml:"name"`
	External bool   `yaml:"external"`
}

type network struct {
	Name     string `yaml:"name"`
	External bool   `yaml:"external"`
}

// CheckCompose liefert alle Verstöße; leer heißt sauber.
func CheckCompose(src []byte) []string {
	var c compose
	dec := yaml.NewDecoder(bytes.NewReader(src))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return []string{"unbekannter Schlüssel oder kein gültiges YAML: " + err.Error()}
	}
	var v []string
	add := func(f string, a ...any) { v = append(v, fmt.Sprintf(f, a...)) }
	if c.Name != projectName {
		add("Projektname %q, want %q", c.Name, projectName)
	}
	for name, vol := range c.Volumes {
		if vol.Name != "" || vol.External {
			add("Volume %s mit eigenem Namen oder external", name)
		}
	}
	if n := c.Networks["plugins"]; !n.External || n.Name != pluginNet {
		add("Netz plugins ist nicht das externe %s", pluginNet)
	}
	if _, ok := c.Volumes["libs"]; !ok {
		add("Volume libs fehlt")
	}
	plaetze, ok := plaetzeOf(c.Services[mediator])
	if !ok {
		add("%s: %s ist nicht fest 1 bis %d", mediator, plaetzeEnv, contract.MaxPlaetze)
	}
	speicher, ok := speicherOf(c.Services[mediator])
	if !ok {
		add("%s: %s ist nicht 512, 1024 oder 2048", mediator, speicherEnv)
	}
	for _, want := range []string{mediator, fetcher, initializer, apphost} {
		if _, ok := c.Services[want]; !ok {
			add("Dienst %s fehlt", want)
		}
	}
	for name, s := range c.Services {
		if strings.HasPrefix(name, sandbox) && !istPlatz(name, plaetze) {
			add("%s: Sandbox ohne Platz (%s=%d)", name, plaetzeEnv, plaetze)
		}
		v = append(v, checkCommon(name, s)...)
		if name != fetcher && name != apphost {
			v = append(v, checkNoEgress(name, s, c.Networks)...)
		}
		if name != apphost {
			for _, net := range s.Networks {
				if net == "jnpt_apps" || c.Networks[net].Name == "jnpt_apps" {
					add("%s: Läufer am Apps-Netz", name)
				}
			}
		}
	}
	v = append(v, checkMediator(c.Services[mediator], c.Networks, plaetze)...)
	for n := 1; n <= plaetze; n++ {
		s, ok := c.Services[sandboxName(n)]
		if !ok {
			add("Dienst %s fehlt", sandboxName(n))
			continue
		}
		v = append(v, checkSandbox(n, plaetze, speicher, s)...)
	}
	v = append(v, checkFetcher(c.Services[fetcher], c.Networks)...)
	v = append(v, checkInit(c.Services[initializer], plaetze)...)
	v = append(v, checkApphost(c.Services[apphost], c.Networks)...)
	return v
}

// plaetzeOf liest die Betriebsart des vermittlers: fest 1 bis contract.MaxPlaetze, nie
// aus der .env. Ungültig heißt ein Platz, damit die übrigen Regeln weiter gelten.
func plaetzeOf(s service) (int, bool) {
	value := s.Environment[plaetzeEnv]
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > contract.MaxPlaetze || strconv.Itoa(n) != value {
		return 1, false
	}
	return n, true
}

// speicherOf liest den Speicher je Platz beim vermittler: fehlt die Angabe,
// gilt die Vorgabe, sonst nur ein Wert der Liste.
func speicherOf(s service) (int, bool) {
	value, ok := s.Environment[speicherEnv]
	if !ok {
		return contract.DefaultSpeicherMiB, true
	}
	if n, ok := contract.ParseSpeicher(value); ok {
		return n, true
	}
	return contract.DefaultSpeicherMiB, false
}

// sandboxName: Platz 1 behält den Namen ohne Nummer.
func sandboxName(n int) string {
	if n == 1 {
		return sandbox
	}
	return sandbox + "-" + strconv.Itoa(n)
}

// istPlatz: name ist der Dienst eines der Plätze 1 bis plaetze.
func istPlatz(name string, plaetze int) bool {
	if name == sandbox {
		return true
	}
	n, err := strconv.Atoi(strings.TrimPrefix(name, sandbox+"-"))
	return err == nil && n >= 2 && n <= plaetze && sandboxName(n) == name
}

// sandboxUID: jede Sandbox hat eine eigene UID aus einem zusammenhängenden
// Bereich, der die reservierten 65532 bis 65535 nicht berührt (SEC N1, #2346).
func sandboxUID(n int) string { return strconv.Itoa(64000 + n) }

// cpuShares: alle Plätze zusammen höchstens 4096, je Platz höchstens 512,
// damit das Gateway unter Volllast antwortet (SEC N3, #2346). Unter cgroup v2
// wiegen kleine Werte mehr (SEC A1, doc/plaetze.md).
func cpuShares(plaetze int) int { return min(512, max(2, 4096/plaetze)) }

func checkApphost(s service, nets map[string]network) []string {
	var v []string
	add := func(s string) { v = append(v, "apphost: "+s) }
	if !slices.Equal(s.Networks, []string{"jnpt_apps"}) || s.NetworkMode != "" || nets["jnpt_apps"].Name != "jnpt_apps" || !nets["jnpt_apps"].External {
		add("Netze müssen genau {jnpt_apps} sein")
	}
	if !slices.Equal(s.Command, []string{"apphost"}) || !slices.Equal(s.Profiles, []string{"apps"}) {
		add("Unterbefehl/Profil")
	}
	if s.User != "65532:65532" {
		add("UID")
	}
	if s.Environment["GODEBUG"] != "multipathtcp=0" {
		add("MPTCP muss abgeschaltet sein")
	}
	if !slices.Equal([]string(s.Volumes), []string{"/run/jnpt/plugins/apphost:/run/secrets/jnpt:ro"}) || len(s.Tmpfs) != 0 {
		add("einziger Mount muss der Schlüsselordner read-only sein")
	}
	return v
}

// isPluginNet: Nur das externe jnpt_plugins ist ein Netz ohne Ausgang. Ein
// eigenes Netz des Projekts, das implizite Projekt-Default und jedes andere
// externe Netz gelten als Netz mit Ausgang (#1069).
func isPluginNet(key string, nets map[string]network) bool {
	n, ok := nets[key]
	return ok && n.External && n.Name == pluginNet
}

// checkNoEgress: Ausgang hat nur der abholer. Jeder andere Dienst hat kein Netz
// (network_mode: none) oder hängt ausschließlich an jnpt_plugins. Ohne
// Netzliste hinge er am Projekt-Default — mit Ausgang.
func checkNoEgress(name string, s service, nets map[string]network) []string {
	if s.NetworkMode == "none" && len(s.Networks) == 0 {
		return nil
	}
	if s.NetworkMode != "" || len(s.Networks) == 0 {
		return []string{name + ": hängt an einem Netz mit Ausgang (nur der abholer darf das)"}
	}
	var v []string
	for _, key := range s.Networks {
		if !isPluginNet(key, nets) {
			v = append(v, fmt.Sprintf("%s: Netz %s hat Ausgang (nur der abholer darf das)", name, key))
		}
	}
	return v
}

// memLimitForm lässt nur eine Zahl mit m oder g zu: "0", "unlimited" oder eine
// Zahl ohne Einheit begrenzen nichts oder etwas anderes als gedacht.
var memLimitForm = regexp.MustCompile(`^[1-9][0-9]*[mg]$`)

// checkResourceLimits verlangt für jeden Dienst Speicher- und Prozessgrenze
// (JanuaPort/januaport#1785). Die Höhe prüft nur die Sandbox (checkSandbox);
// die Werte der anderen Dienste begründet die Compose.
func checkResourceLimits(name string, s service) []string {
	var v []string
	switch {
	case s.MemLimit == "":
		v = append(v, name+": mem_limit fehlt")
	case !memLimitForm.MatchString(s.MemLimit):
		v = append(v, fmt.Sprintf("%s: mem_limit %q ist keine Zahl mit m oder g", name, s.MemLimit))
	}
	switch {
	case s.PidsLimit == 0:
		v = append(v, name+": pids_limit fehlt")
	case s.PidsLimit < 0:
		v = append(v, fmt.Sprintf("%s: pids_limit %d ist unbegrenzt", name, s.PidsLimit))
	}
	return v
}

// checkCommon gilt für jeden Dienst (SEC-Zeile 3, #885-Hygiene).
func checkCommon(name string, s service) []string {
	isSandbox := istPlatz(name, contract.MaxPlaetze)
	var v []string
	add := func(f string, a ...any) { v = append(v, name+": "+fmt.Sprintf(f, a...)) }
	if !slices.Contains(s.SecurityOpt, "no-new-privileges:true") {
		add("no-new-privileges fehlt")
	}
	for _, o := range s.SecurityOpt {
		if strings.Contains(o, "unconfined") || strings.HasPrefix(o, "label=disable") || strings.HasPrefix(o, "systempaths") {
			add("security_opt %q", o)
		}
	}
	if s.Privileged {
		add("privileged")
	}
	if len(s.CapAdd) > 0 {
		add("cap_add")
	}
	if !slices.Equal(s.CapDrop, []string{"ALL"}) {
		add("cap_drop ist nicht [ALL]")
	}
	if !s.ReadOnly {
		add("read_only fehlt")
	}
	if s.NetworkMode == "host" || sharesNamespace(s.NetworkMode) {
		add("network_mode %q", s.NetworkMode)
	}
	if s.Ipc == "host" || s.Ipc == "shareable" || sharesNamespace(s.Ipc) {
		add("ipc %q", s.Ipc)
	}
	for key, val := range map[string]string{"pid": s.Pid, "userns_mode": s.UsernsMode, "uts": s.Uts, "cgroup": s.Cgroup} {
		if val == "host" || sharesNamespace(val) {
			add("%s %q", key, val)
		}
	}
	if len(s.VolumesFrom) > 0 {
		add("volumes_from")
	}
	v = append(v, checkResourceLimits(name, s)...)
	if !isSandbox && (s.CPUShares != 0 || s.OomScoreAdj != 0) {
		add("cpu_shares/oom_score_adj (nur die Sandboxen treten zurück)")
	}
	if len(s.Devices) > 0 {
		add("devices")
	}
	if s.Sysctls != nil {
		add("sysctls")
	}
	if s.ExtraHosts != nil {
		add("extra_hosts")
	}
	if !strings.HasPrefix(s.Image, "${JNPT_SCRIPT_RUNNER_IMAGE:?") {
		add("Image nicht aus JNPT_SCRIPT_RUNNER_IMAGE")
	}
	for _, m := range s.Volumes {
		if name != apphost && exposesKey(m, "/run/jnpt/plugins/apphost") {
			add("Apphost-Schlüsselordner eingehängt")
		}
		if strings.Contains(m, "docker.sock") {
			add("docker.sock eingehängt")
		}
		if name != mediator && exposesKey(m, keyDir) {
			add("Schlüsselordner des vermittlers eingehängt")
		}
		if name != mediator && !isSandbox && name != initializer && (strings.HasPrefix(m, "libs:") || strings.Contains(m, ":/libs")) {
			add("libs eingehängt (nur vermittler, Sandbox und Init)")
		}
		if name != mediator && !isSandbox && name != initializer && strings.HasPrefix(m, "sockets:") {
			add("Socket-Volume eingehängt (nur vermittler, Sandbox und Init)")
		}
		if name != fetcher && exposesKey(m, gitKeyDir) {
			add("Deploy-Key eingehängt")
		}
	}
	// #1069: Ein veröffentlichter Port eines Containers, der nur im internen
	// Netz hängt, ist nicht erreichbar, und jeder andere Port wäre ein Weg
	// von außen hinein. Deshalb keiner.
	for _, p := range s.Ports {
		add("Host-Port %q (keine Host-Ports erlaubt)", p)
	}
	return v
}

// exposesKey compares Linux host path components. Parent mounts expose the
// key directory too; child mounts may expose an individual key (SEC B3/H6).
// Unknown bind sources, including Windows drives, fail closed; checkCommon
// exempts each key's owner.
func exposesKey(mount, protected string) bool {
	source, rest, ok := strings.Cut(mount, ":")
	// Do not interpolate using the test process's environment. In particular,
	// ${VAR:-default} contains a colon before the actual mount separator.
	if strings.Contains(source, "$") {
		return true
	}
	if !ok {
		return false
	}
	if len(source) == 1 && ((source[0] >= 'a' && source[0] <= 'z') || (source[0] >= 'A' && source[0] <= 'Z')) &&
		(strings.HasPrefix(rest, "\\") || strings.HasPrefix(rest, "/")) {
		// The first colon belongs to a Windows drive, not a named volume.
		// This host path cannot be resolved safely here (also C:/target).
		return true
	}
	if !path.IsAbs(source) {
		if strings.HasPrefix(source, "./") && !strings.Contains(source, "\\") && !slices.Contains(strings.Split(source, "/"), "..") {
			// A project-local path cannot leave the documented installation
			// directory. Preserve such mounts (e.g. ./seccomp) without using cwd.
			source = path.Join("/opt/jnpt/plugins/script-runner", source)
		} else {
			// Plain names are named volumes, not host paths. Everything that
			// denotes a relative/home path remains unresolved and is a finding.
			return strings.ContainsAny(source, "/\\") || strings.HasPrefix(source, ".") || strings.HasPrefix(source, "~")
		}
	}
	source = path.Clean(source)
	return pathContains(source, protected) || pathContains(protected, source)
}

func pathContains(parent, child string) bool {
	for {
		if parent == child {
			return true
		}
		if child == "/" {
			return false
		}
		child = path.Dir(child)
	}
}

func checkMediator(s service, nets map[string]network, plaetze int) []string {
	var v []string
	// SEC N2 (#2346): Der vermittler hält je Lauf Daten, seine Grenze wächst
	// ab neun Plätzen; bis acht gelten 1536m und 600MiB.
	mem, golimit := fmt.Sprintf("%dm", max(1536, 512+128*plaetze)), fmt.Sprintf("%dMiB", max(600, 75*plaetze))
	if s.MemLimit != mem || s.Environment["GOMEMLIMIT"] != golimit {
		v = append(v, fmt.Sprintf("script-runner: mem_limit/GOMEMLIMIT %s/%s, want %s/%s", s.MemLimit, s.Environment["GOMEMLIMIT"], mem, golimit))
	}
	ok := len(s.DependsOn) == plaetze+1 && s.DependsOn[fetcher] == "service_started"
	for n := 1; n <= plaetze; n++ {
		ok = ok && s.DependsOn[sandboxName(n)] == "service_started"
	}
	if !ok {
		v = append(v, "script-runner: Abhängigkeit von allen Sandboxen und dem abholer fehlt")
	}
	if len(s.Networks) != 1 || !isPluginNet(s.Networks[0], nets) {
		v = append(v, "script-runner: nicht genau im externen Netz "+pluginNet)
	}
	if !slices.Contains(s.Volumes, libsMount) {
		v = append(v, "script-runner: libs nicht beschreibbar als "+libsMount)
	}
	if !slices.Contains(s.Volumes, keyDir+":"+keyDir+":ro") {
		v = append(v, "script-runner: Schlüsselordner nicht read-only eingehängt")
	}
	if h := s.Healthcheck; h == nil || !slices.Equal(h.Test, mediatorHealthcheck) || h.Interval != "10s" {
		v = append(v, "script-runner: Healthcheck nicht python3 gegen 127.0.0.1:8091/healthz alle 10s")
	}
	return v
}

// checkSandbox ist Vertrag §6 Zeile für Zeile, je Platz einzeln (#2321): UID,
// tmpfs und Socket-Ordner gehören genau zu diesem Platz. Ein gemeinsamer
// Socket-Ordner ließe eine freie Sandbox den Auftrag einer anderen holen.
func checkSandbox(platz, plaetze, speicher int, s service) []string {
	var v []string
	name, uid := sandboxName(platz), sandboxUID(platz)
	add := func(f string, a ...any) { v = append(v, name+": "+fmt.Sprintf(f, a...)) }
	if !slices.Equal(s.Command, []string{"sandbox", sandboxSwitch}) && !slices.Equal(s.Command, []string{"guard"}) {
		add("Befehl %q: erlaubt ist nur [sandbox %s] oder [guard]", s.Command, sandboxSwitch)
	}
	if len(s.DependsOn) != 1 || s.DependsOn[initializer] != "service_completed_successfully" {
		add("Init muss erfolgreich beendet sein")
	}
	if s.NetworkMode != "none" || len(s.Networks) > 0 {
		add("network_mode ist nicht none")
	}
	if s.Ipc != "none" {
		add("ipc ist nicht none")
	}
	if s.PidsLimit != 128 {
		add("pids_limit %d, want 128", s.PidsLimit)
	}
	cpus, work, _ := contract.Speicherstufe(speicher)
	if mem := fmt.Sprintf("%dm", speicher); s.MemLimit != mem || s.MemswapLim != mem || s.Cpus != float64(cpus) {
		add("Grenzen nicht %s/%s/%d CPU", mem, mem, cpus)
	}
	if s.User != uid+":"+uid {
		add("user %q, want %s:%s", s.User, uid, uid)
	}
	// Vorrang fürs Gateway: weniger als der Standard 1024, und der Kernel
	// beendet bei Speichermangel zuerst eine Sandbox.
	if want := cpuShares(plaetze); s.CPUShares != want {
		add("cpu_shares %d, want %d", s.CPUShares, want)
	}
	if s.OomScoreAdj <= 0 || s.OomScoreAdj > 1000 {
		add("oom_score_adj %d, want 1 bis 1000", s.OomScoreAdj)
	}
	if s.Restart != "always" {
		add("restart %q", s.Restart)
	}
	if s.Runtime != "${JNPT_SCRIPT_RUNNER_RUNTIME:-runc}" {
		add("runtime %q", s.Runtime)
	}
	if !slices.Contains(s.SecurityOpt, "seccomp=./seccomp/jnpt-sandbox-seccomp.json") {
		add("Seccomp-Profil fehlt")
	}
	opts := "noexec,nosuid,nodev,uid=" + uid + ",gid=" + uid + ",mode=0700"
	if !slices.Equal(s.Tmpfs, []string{fmt.Sprintf("/work:size=%dm,", work) + opts, "/tmp:size=16m," + opts}) {
		add("tmpfs nicht nach Vertrag §6")
	}
	want := []string{
		socketMount + ":ro:subpath=platz-" + strconv.Itoa(platz) + ":nocopy",
		libsMount + ":ro:subpath=ready:nocopy",
	}
	if !slices.Equal(s.Volumes, want) {
		add("Mounts %v, want genau den eigenen Socket-Ordner und libs, beide read-only", s.Volumes)
	}
	return v
}

func checkInit(s service, plaetze int) []string {
	var v []string
	add := func(text string) { v = append(v, initializer+": "+text) }
	if s.NetworkMode != "none" || len(s.Networks) != 0 {
		add("kein Netz erlaubt")
	}
	if s.User != "65532:65532" {
		add("user ist nicht 65532:65532")
	}
	if !slices.Equal(s.Command, []string{"init-libs"}) {
		add("Befehl ist nicht init-libs")
	}
	if s.Restart != "no" {
		add("Init darf nicht neu starten")
	}
	if !slices.Equal(s.Volumes, []string{libsMount, socketMount}) {
		add("nur die vollen libs- und Socket-Mounts sind erlaubt, kein Store/Schlüssel")
	}
	if !slices.Equal(s.SecurityOpt, []string{"no-new-privileges:true"}) {
		add("security_opt nicht wie ausgeliefert")
	}
	if len(s.Environment) != 1 || s.Environment[plaetzeEnv] != strconv.Itoa(plaetze) {
		add("Environment ist nicht genau " + plaetzeEnv + " wie beim vermittler")
	}
	if len(s.Tmpfs) != 0 || len(s.DependsOn) != 0 || s.Healthcheck != nil {
		add("Init trägt zusätzliche Laufzeit-Konfiguration")
	}
	return v
}

// checkFetcher: Der abholer braucht Ausgang zum Git-Anbieter, aber keinen Weg
// zum Gateway — weder über jnpt_plugins noch über jnpt_default.
func checkFetcher(s service, nets map[string]network) []string {
	var v []string
	if s.NetworkMode != "" {
		v = append(v, "script-runner-fetcher: eigener network_mode")
	}
	for _, key := range s.Networks {
		if n, ok := nets[key]; ok && n.External && (n.Name == pluginNet || n.Name == gatewayNet) {
			v = append(v, "script-runner-fetcher: im Netz "+n.Name+" (Weg zum Gateway)")
		}
	}
	if !slices.Contains(s.Volumes, gitKeyDir+":"+gitKeyDir+":ro") {
		v = append(v, "script-runner-fetcher: Deploy-Key-Ordner nicht read-only eingehängt")
	}
	return v
}

// sharesNamespace erkennt beide Formen, mit denen Compose den Namensraum eines
// anderen Containers oder Dienstes übernimmt: container:<name> und
// service:<name>.
func sharesNamespace(v string) bool {
	return strings.HasPrefix(v, "container:") || strings.HasPrefix(v, "service:")
}
