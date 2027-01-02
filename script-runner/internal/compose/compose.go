// Package compose erzeugt die Compose des Skript-Läufers für n Plätze
// (JanuaPort/januaport#2346). Vorlage ist die ausgelieferte Datei; ersetzt
// wird nur, was von n abhängt. Die Ausgabe bestimmt, was Docker auf dem
// Rechner startet (SEC N6): Sie entsteht allein aus Vorlage und Zahl und
// besteht vorher internal/hygiene.
package compose

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/hygiene"
)

const mib = 1 << 20

// auto rechnet vorsichtig (SEC N5): abzug ist für Gateway, Abholer, Sockel des
// vermittlers und Reserve (je 512 MiB), jePlatz für ein laufendes Skript
// (sein Speicher je Platz), den Anteil des vermittlers, die ruhende Sandbox (gemessen rund
// 10 MiB) und das Gateway, das je gleichzeitigem Lauf rund 10 MiB braucht
// (doc/plaetze.md).
const (
	abzug        = 2048 * mib
	ruhend       = 16 * mib
	gatewayJeRun = 10 * mib
)

// jePlatz ist der Arbeitsspeicher eines laufenden Skripts samt allem, was es
// mitbringt.
func jePlatz(speicher int) int64 {
	return int64(speicher)*mib + contract.VermittlerJePlatz + ruhend + gatewayJeRun
}

// Prozesse und Threads (SEC N4): je Platz sein pids_limit, dazu eine Reserve
// für den Rechner und die übrigen Dienste.
const (
	pidsJePlatz = 128
	pidsRechner = 4096
	// pidMaxVorsichtig ist der Kernel-Standard. Ab 6.14 ist pid_max je
	// PID-Namensraum, der Container sieht den Wert des Rechners nicht.
	pidMaxVorsichtig = 32768
)

// Rechner ist, was der Generator aus /proc liest; 0 oder "" heißt unlesbar.
type Rechner struct {
	MemTotal           int64
	PidMax, ThreadsMax int64
	Kernel             string
}

// Lies liest den Rechner aus dem proc-Verzeichnis (im Container die Werte des
// Rechners, außer pid_max ab Kernel 6.14).
func Lies(proc string) Rechner {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(proc, name))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	zahl := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		return n
	}
	r := Rechner{
		PidMax:     zahl(read("sys/kernel/pid_max")),
		ThreadsMax: zahl(read("sys/kernel/threads-max")),
		Kernel:     read("sys/kernel/osrelease"),
	}
	for line := range strings.Lines(read("meminfo")) {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == "MemTotal:" && f[2] == "kB" {
			if kb := zahl(f[1]); kb <= math.MaxInt64/1024 {
				r.MemTotal = kb * 1024
			}
		}
	}
	return r
}

// pidMaxSichtbar ist wahr, wenn der Kernel dem Container den pid_max des
// Rechners zeigt (vor 6.14). version ist "major.minor", leer wenn unlesbar.
func pidMaxSichtbar(kernel string) (sichtbar bool, version string) {
	major, rest, _ := strings.Cut(kernel, ".")
	minor := rest[:len(rest)-len(strings.TrimLeft(rest, "0123456789"))]
	a, errA := strconv.Atoi(major)
	b, errB := strconv.Atoi(minor)
	if errA != nil || errB != nil || a < 0 {
		return false, ""
	}
	return a < 6 || (a == 6 && b < 14), fmt.Sprintf("%d.%d", a, b)
}

// Wahl ist die Zahl der Plätze samt Rechnung für den Kopf der Datei.
type Wahl struct {
	Plaetze int
	// Speicher ist das mem_limit je Platz in MiB; 0 heißt 512.
	Speicher int
	Kopf     []string
	// Hinweise gehen zusätzlich auf stderr.
	Hinweise []string
}

// Waehle nimmt "auto" oder genau eine Zahl von 1 bis contract.MaxPlaetze,
// dazu den Speicher je Platz in MiB.
func Waehle(wunsch string, speicher int, r Rechner) (Wahl, error) {
	sichtbar, version := pidMaxSichtbar(r.Kernel)
	if wunsch == "auto" {
		w := auto(r, speicher, sichtbar, version)
		w.speicherHinweis(r.MemTotal)
		return w, nil
	}
	n, err := strconv.Atoi(wunsch)
	if err != nil || n < 1 || n > contract.MaxPlaetze || strconv.Itoa(n) != wunsch {
		return Wahl{}, fmt.Errorf("--plaetze nimmt auto oder eine Zahl von 1 bis %d", contract.MaxPlaetze)
	}
	grenze := prozessgrenze(r.PidMax, r.ThreadsMax)
	if n > erlaubt(grenze) {
		if grenze == 0 {
			return Wahl{}, errors.New("pid_max oder threads-max nicht lesbar: nur --plaetze 1")
		}
		return Wahl{}, fmt.Errorf("%d Plätze brauchen kernel.pid_max und kernel.threads-max ab %d, dieser Rechner erlaubt %d (höchstens %d Plätze)",
			n, pidNoetig(n), grenze, erlaubt(grenze))
	}
	if err := passtInDenSpeicher(n, speicher, r.MemTotal); err != nil {
		return Wahl{}, err
	}
	w := Wahl{Plaetze: n, Speicher: speicher}
	w.add("Plätze: %d (ausdrücklich, --plaetze %d).", n, n)
	w.pidHinweis()
	w.speicherHinweis(r.MemTotal)
	return w, nil
}

// passtInDenSpeicher weist mit großen Plätzen eine ausdrückliche Zahl ab, die
// der Arbeitsspeicher nicht trägt; ohne lesbaren Wert gilt ein Platz. Mit der
// Vorgabe bleibt die Zahl die Entscheidung des Betreibers.
func passtInDenSpeicher(n, speicher int, memTotal int64) error {
	if speicher == contract.DefaultSpeicherMiB || n == 1 {
		return nil
	}
	if memTotal == 0 {
		return fmt.Errorf("MemTotal nicht lesbar: mit --speicher-je-platz %d nur --plaetze 1", speicher)
	}
	if hoechstens := int(max((memTotal-abzug)/jePlatz(speicher), 1)); n > hoechstens {
		return fmt.Errorf("%d Plätze mit je %d MiB trägt der Arbeitsspeicher dieses Rechners nicht (%.1f GiB): höchstens %d Plätze. Weniger Plätze oder weniger Speicher je Platz wählen",
			n, speicher, float64(memTotal)/(1<<30), hoechstens)
	}
	return nil
}

// speicherHinweis nennt, was größere Plätze zusätzlich verlangen.
func (w *Wahl) speicherHinweis(memTotal int64) {
	if w.Speicher == contract.DefaultSpeicherMiB {
		return
	}
	w.warne("Speicher je Platz: %d MiB. Nötig: mindestens 2 CPU-Kerne, sonst startet Docker die Sandbox nicht.", w.Speicher)
	if memTotal > 0 && memTotal-abzug < jePlatz(w.Speicher) {
		w.warne("Der Arbeitsspeicher reicht rechnerisch nicht einmal für einen Platz dieser Größe.")
	}
}

func auto(r Rechner, speicher int, sichtbar bool, version string) Wahl {
	w := Wahl{Speicher: speicher}
	n := 1
	if r.MemTotal > 0 {
		n = int(min(max((r.MemTotal-abzug)/jePlatz(speicher), 1), contract.MaxPlaetze))
	}
	grenzePid := r.PidMax
	if !sichtbar && grenzePid > pidMaxVorsichtig {
		grenzePid = pidMaxVorsichtig
	}
	grenze := prozessgrenze(grenzePid, r.ThreadsMax)
	gesenkt := n > erlaubt(grenze)
	n = min(n, erlaubt(grenze))
	w.Plaetze = n

	if r.MemTotal > 0 {
		w.add("Plätze: %d (auto). Rechnung: (%.1f GiB Arbeitsspeicher - %d MiB für Gateway, Abholer,", n, float64(r.MemTotal)/(1<<30), abzug/mib)
		w.add("Sockel des vermittlers und Reserve) / %d MiB je Platz (Skript %d, vermittler %d, ruhende Sandbox %d,",
			jePlatz(speicher)/mib, speicher, contract.VermittlerJePlatz/mib, ruhend/mib)
		w.add("Gateway %d je gleichzeitigem Lauf).", gatewayJeRun/mib)
	} else {
		w.warne("Plätze: %d (auto). MemTotal nicht lesbar; mehr mit --plaetze <n>.", n)
	}
	switch {
	case !sichtbar && version != "":
		w.add("Kernel %s: pid_max des Rechners ist im Container nicht sichtbar (ab 6.14), gerechnet mit %d.", version, pidMaxVorsichtig)
	case !sichtbar:
		w.add("Kernel unbekannt: gerechnet mit pid_max %d (ab 6.14 zeigt der Container den Wert nicht).", pidMaxVorsichtig)
	}
	switch {
	case grenze == 0:
		w.warne("pid_max oder threads-max nicht lesbar: 1 Platz.")
	case gesenkt:
		w.warne("Auf %d gesenkt: Prozessgrenze %d (je Platz %d, %d für den Rechner).", n, grenze, pidsJePlatz, pidsRechner)
	}
	w.pidHinweis()
	return w
}

// prozessgrenze ist die kleinere der beiden Grenzen; 0, wenn eine fehlt.
func prozessgrenze(pidMax, threadsMax int64) int64 {
	return min(pidMax, threadsMax)
}

// erlaubt ist die höchste Zahl der Plätze, mindestens 1.
func erlaubt(grenze int64) int {
	return int(max(min((grenze-pidsRechner)/pidsJePlatz, contract.MaxPlaetze), 1))
}

func pidNoetig(n int) int { return n*pidsJePlatz + pidsRechner }

func (w *Wahl) add(f string, a ...any) { w.Kopf = append(w.Kopf, fmt.Sprintf(f, a...)) }

func (w *Wahl) warne(f string, a ...any) {
	w.add(f, a...)
	w.Hinweise = append(w.Hinweise, fmt.Sprintf(f, a...))
}

func (w *Wahl) pidHinweis() {
	w.warne("Nötig: kernel.pid_max ab %d; vor dem Ersetzen auf dem Rechner prüfen: sysctl -n kernel.pid_max", pidNoetig(w.Plaetze))
}

// MemLimit, GoMemLimit und CPUShares sind die Werte, die von n abhängen
// (SEC N2, N3). internal/hygiene rechnet sie unabhängig nach.
//
// Unter acht Plätzen bleibt die Grenze bei der von acht: Schon ein großes
// Ergebnis braucht mehr als 768m (gemessen bei 1 und 2 Plätzen).
func MemLimit(n int) string {
	return fmt.Sprintf("%dm", 512+max(n, contract.PlaetzeImSockel)*(contract.VermittlerJePlatz/mib))
}

// GoMemLimit wächst wie mem_limit.
func GoMemLimit(n int) string { return fmt.Sprintf("%dMiB", max(600, 75*n)) }

// CPUShares: alle Plätze zusammen höchstens 4096, je Platz höchstens 512. Unter
// cgroup v2 wiegen kleine Werte mehr (SEC A1, doc/plaetze.md).
func CPUShares(n int) int { return min(512, max(2, 4096/n)) }

// UID je Platz: ein zusammenhängender Bereich unter 65532 (SEC N1).
func UID(platz int) int { return 64000 + platz }

const (
	ersterPlatz = "  script-runner-sandbox-2:\n"
	abholer     = "  script-runner-fetcher:\n"
	depsAnfang  = "    depends_on:\n      - script-runner-sandbox\n"
	depsEnde    = "      - script-runner-fetcher\n"
)

// Erzeuge setzt die Zahl und den Speicher der Plätze in die Vorlage und stellt die Rechnung als
// Kommentar davor. Fehlt eine Stelle oder verletzt das Ergebnis die Hygiene,
// gibt es nichts aus.
func Erzeuge(vorlage []byte, w Wahl) ([]byte, error) {
	n := w.Plaetze
	if n < 1 || n > contract.MaxPlaetze {
		return nil, fmt.Errorf("die Plätze liegen nicht in 1..%d", contract.MaxPlaetze)
	}
	speicher := w.Speicher
	if speicher == 0 {
		speicher = contract.DefaultSpeicherMiB
	}
	cpus, work, ok := contract.Speicherstufe(speicher)
	if !ok {
		return nil, fmt.Errorf("der Speicher je Platz %d MiB steht nicht in der Liste", speicher)
	}
	e := ersetzer{s: string(vorlage)}
	e.genau("# Plätze in dieser Datei: 8\n", fmt.Sprintf("# Plätze in dieser Datei: %d\n", n), 1)
	e.genau("    mem_limit: 1536m\n", "    mem_limit: "+MemLimit(n)+"\n", 1)
	golimit := "      GOMEMLIMIT: " + GoMemLimit(n) + "\n"
	if speicher != contract.DefaultSpeicherMiB {
		golimit += fmt.Sprintf("      JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ: \"%d\"\n", speicher)
		e.genau("    mem_limit: 512m\n    memswap_limit: 512m\n    cpus: 1\n",
			fmt.Sprintf("    mem_limit: %[1]dm\n    memswap_limit: %[1]dm\n    cpus: %[2]d\n", speicher, cpus), 1)
	}
	e.genau("      GOMEMLIMIT: 600MiB\n", golimit, 1)
	e.genau("      JNPT_SCRIPT_RUNNER_PLAETZE: \"8\"\n", fmt.Sprintf("      JNPT_SCRIPT_RUNNER_PLAETZE: \"%d\"\n", n), 2)
	e.genau("    cpu_shares: 512\n", fmt.Sprintf("    cpu_shares: %d\n", CPUShares(n)), 1)

	var deps, dienste strings.Builder
	for i := 2; i <= n; i++ {
		fmt.Fprintf(&deps, "      - script-runner-sandbox-%d\n", i)
		dienste.WriteString(dienst(i))
	}
	e.abschnitt(depsAnfang, depsEnde, depsAnfang+deps.String())
	e.abschnitt(ersterPlatz, abholer, dienste.String())
	if speicher != contract.DefaultSpeicherMiB {
		e.genau("/work:size=64m,", fmt.Sprintf("/work:size=%dm,", work), n)
	}
	if e.err != nil {
		return nil, e.err
	}

	var out bytes.Buffer
	out.WriteString("# Erzeugt mit `script-runner compose` (JanuaPort/januaport#2346). Nicht von Hand\n# ändern, sondern neu erzeugen (README, „Zahl der Plätze“).\n")
	for _, z := range w.Kopf {
		fmt.Fprintf(&out, "# %s\n", z)
	}
	out.WriteString(e.s)
	if v := hygiene.CheckCompose(out.Bytes()); len(v) != 0 {
		return nil, fmt.Errorf("erzeugte Compose verletzt die Hygiene, nichts ausgegeben: %s", strings.Join(v[:min(len(v), 5)], "; "))
	}
	return out.Bytes(), nil
}

// dienst ist der Sandbox-Dienst für Platz i ab 2, in der Form der Vorlage.
func dienst(i int) string {
	uid := UID(i)
	return fmt.Sprintf(`  script-runner-sandbox-%[1]d:
    <<: *sandbox
    user: "%[2]d:%[2]d"
    tmpfs:
      - /work:size=64m,noexec,nosuid,nodev,uid=%[2]d,gid=%[2]d,mode=0700
      - /tmp:size=16m,noexec,nosuid,nodev,uid=%[2]d,gid=%[2]d,mode=0700
    volumes:
      - type: volume
        source: sockets
        target: /run/script-runner
        read_only: true
        volume: {subpath: platz-%[1]d, nocopy: true}
      - *bibliotheken

`, i, uid)
}

// ersetzer verlangt jede Stelle genau so oft, wie die Vorlage sie trägt.
type ersetzer struct {
	s   string
	err error
}

func (e *ersetzer) genau(alt, neu string, anzahl int) {
	if e.err != nil {
		return
	}
	if strings.Count(e.s, alt) != anzahl {
		e.err = fmt.Errorf("die Vorlage passt nicht: %q steht nicht %d-mal darin", strings.TrimSpace(alt), anzahl)
		return
	}
	e.s = strings.ReplaceAll(e.s, alt, neu)
}

// abschnitt ersetzt vom einmaligen anfang (eingeschlossen) bis vor das nächste
// ende.
func (e *ersetzer) abschnitt(anfang, ende, neu string) {
	if e.err != nil {
		return
	}
	i := strings.Index(e.s, anfang)
	j := -1
	if i >= 0 && strings.Count(e.s, anfang) == 1 {
		j = strings.Index(e.s[i+len(anfang):], ende)
	}
	if j < 0 {
		e.err = fmt.Errorf("die Vorlage passt nicht: Abschnitt %q bis %q fehlt", strings.TrimSpace(anfang), strings.TrimSpace(ende))
		return
	}
	e.s = e.s[:i] + neu + e.s[i+len(anfang)+j:]
}
