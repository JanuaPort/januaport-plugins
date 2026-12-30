//go:build docker

package probe

// Wächter-Sonden W1 bis W8 (JanuaPort/januaport#1922, S0; SEC R2, R3).
//
// Sie sind sprachneutral von außen formuliert: Das Skript misst, der Test
// vergleicht, was der vermittler als Ende-Klasse sieht. Sie halten das
// Verhalten des heutigen Go-Wächters fest und laufen in S1 (#1923)
// unverändert gegen den Rust-Wächter. Wo ein Wert nur gemessen wird, steht
// das am Test; die Messwerte stehen in contract/waechter.md.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Die feste Umgebungstabelle des Wächters (contract/waechter.md, A.2).
var waechterUmgebung = map[string]string{
	"PATH":                 "/usr/local/bin:/usr/bin:/bin",
	"HOME":                 "/work",
	"TMPDIR":               "/tmp",
	"LANG":                 "C.UTF-8",
	"OPENBLAS_NUM_THREADS": "1",
	"OMP_NUM_THREADS":      "1",
}

const (
	sandboxContainer = "-script-runner-sandbox-1"
	// waechterPlatzFrei: wie l1PlatzFrei: eine Instanz lebt höchstens 10,5 s ab
	// ihrem Start, der Neustart braucht 1 bis 3 s.
	waechterPlatzFrei = l1PlatzFrei
)

// waechterBereit wartet, bis der Stack wieder vollständig bedient: vermittler
// erreichbar, Sandbox registriert, alle Pins ready (waitAllReady). Die Sonden
// dürfen nicht von der Reihenfolge der Alt-Sonden abhängen: Die letzte davon
// (TestStorageReadyRunAndRevocationWithStoppedFetcher) stoppt vermittler und
// Abholer und startet sie im Cleanup nur an, ohne zu warten.
func waechterBereit(t *testing.T) {
	t.Helper()
	if err := waitAllReady(3 * time.Minute); err != nil {
		t.Fatalf("Stack nicht bereit: %v", err)
	}
}

// W1: genau die Dateideskriptoren 0, 1, 2 und 3.
func TestWaechterW1OffeneDateideskriptoren(t *testing.T) {
	waechterBereit(t)
	out := okJSON(t, "waechter_fds", nil)
	if fmt.Sprint(out["offen"]) != "[0 1 2 3]" {
		t.Errorf("offene fds = %v, want [0 1 2 3]", out["offen"])
	}
	arten, _ := out["arten"].(map[string]any)
	if arten["3"] != "socket" {
		t.Errorf("fd 3 ist %v, want socket (Kanal zum Wächter)", arten["3"])
	}
	if arten["2"] != "chr" || out["fd2"] != "/dev/null" {
		t.Errorf("fd 2 ist %v → %v, want /dev/null", arten["2"], out["fd2"])
	}
	t.Logf("W1: Arten %v (fd 0 und 1 nur gemessen)", arten)
}

// W2: Signalmaske leer, nichts vom Wächter ignoriert oder gefangen.
func TestWaechterW2SignaleImKind(t *testing.T) {
	waechterBereit(t)
	out := okJSON(t, "waechter_signale", nil)
	selbst, _ := out["selbst"].(map[string]any)
	kind, _ := out["kind"].(map[string]any)
	const leer = "0000000000000000"
	for _, k := range []string{"SigBlk", "SigIgn", "SigCgt"} {
		if kind[k] != leer {
			t.Errorf("Kindprozess: %s = %v, want %s", k, kind[k], leer)
		}
	}
	if selbst["SigBlk"] != leer {
		t.Errorf("Skript: SigBlk = %v, want leer", selbst["SigBlk"])
	}
	// Python ignoriert beim Start selbst SIGPIPE (Bit 12) und SIGXFSZ (Bit 24)
	// und fängt SIGINT: mehr darf im eigenen Status nicht stehen.
	if selbst["SigIgn"] != "0000000001001000" || selbst["SigCgt"] != "0000000000000002" {
		t.Errorf("Skript: SigIgn = %v, SigCgt = %v, want nur Python-eigene Signale", selbst["SigIgn"], selbst["SigCgt"])
	}
	t.Logf("W2: Skript %v, Kind %v", selbst, kind)
}

// W3: Umgebung genau gleich der Tabelle.
func TestWaechterW3Umgebung(t *testing.T) {
	waechterBereit(t)
	out := okJSON(t, "waechter_env", nil)
	got := map[string]string{}
	for k, v := range out {
		got[k], _ = v.(string)
	}
	if fmt.Sprint(got) != fmt.Sprint(waechterUmgebung) {
		t.Errorf("Umgebung = %v, Tabelle = %v", got, waechterUmgebung)
	}
}

// W4: 50 verwaiste Enkel enden sofort. Während des Laufs wird nur
// protokolliert (SEC F1: Ernten erst am Ende ist annehmbar); danach sieht die
// nächste Instanz weder Zombies noch fremde Prozesse.
func TestWaechterW4VerwaisteZombies(t *testing.T) {
	waechterBereit(t)
	out := okJSON(t, "waechter_zombies", map[string]any{"modus": "erzeugen"})
	t.Logf("W4: Zombies während des Laufs (nur Messwert, kein Soll): %v von %v", out["zombies_waehrend"], out["erzeugt"])
	next := okJSON(t, "waechter_zombies", map[string]any{"modus": "pruefen"})
	if next["zombies"] != float64(0) {
		t.Errorf("Zombies im nächsten Lauf: %v", next["zombies"])
	}
	if andere, _ := next["andere"].([]any); len(andere) != 0 {
		t.Errorf("fremde Prozesse im nächsten Lauf: %v", andere)
	}
}

// W5: Ende-Klassen. Ausgabe der Tabelle in contract/waechter.md, A.3.
func TestWaechterW5EndeKlassen(t *testing.T) {
	waechterBereit(t)
	for _, tc := range []struct{ modus, end, detail string }{
		{"exit0", "ok", ""},
		{"exit1", "error", "exit"},
		{"exit3", "error", "exit"},
		{"exit3_waisen", "error", "exit"},
		{"sigkill", "limit", "memory"},
		{"sigsegv", "error", "exit"},
	} {
		t.Run(tc.modus, func(t *testing.T) {
			_, m := callReady(t, "waechter_ende", map[string]any{"modus": tc.modus})
			detail, _ := m["detail"].(string)
			if m["end"] != tc.end || detail != tc.detail {
				t.Fatalf("Ende %v/%v, want %s/%s", m["end"], m["detail"], tc.end, tc.detail)
			}
		})
	}
}

// W6: abgeschnittener Rahmen auf fd 3. Der Lauf endet mit fester Klasse, die
// Instanz endet fristgerecht, der nächste Lauf ist grün.
func TestWaechterW6AbgeschnittenerRahmen(t *testing.T) {
	waechterBereit(t)
	nurPlatz1(t)
	for _, modus := range []string{"kopf", "koerper"} {
		t.Run(modus, func(t *testing.T) {
			regs := len(instanceRegistrations(t))
			_, m := callReady(t, "waechter_rahmen", map[string]any{"modus": modus})
			end := fmt.Sprintf("%v/%v", m["end"], m["detail"])
			t.Logf("W6 %s: Ende %s", modus, end)
			if !slices.Contains([]string{"ok/<nil>", "error/exit", "limit/sandbox_lost"}, end) {
				t.Fatalf("Ende %s liegt außerhalb der festen Klassen", end)
			}
			neueInstanzBinnen(t, regs, waechterPlatzFrei)
			if _, m := callReady(t, "quick", nil); m["end"] != "ok" {
				t.Fatalf("Folgelauf: %v", m["end"])
			}
		})
	}
}

// neueInstanzBinnen wartet, bis sich eine weitere Instanz registriert hat.
func neueInstanzBinnen(t *testing.T, vorher int, frist time.Duration) {
	t.Helper()
	start := time.Now()
	for time.Since(start) < frist {
		if len(instanceRegistrations(t)) > vorher {
			t.Logf("neue Instanz nach %.1f s", time.Since(start).Seconds())
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("keine neue Instanz binnen %v: die alte endet nicht fristgerecht", frist)
}

// W7: docker stop während eines Laufs. Der Wächter fängt SIGTERM ab (#1785),
// Docker wartet die Frist ab und tötet dann; der Container hängt nicht. Die
// Dauer wird nur nach oben begrenzt: ein Wächter, der früher endet, ist
// ebenso gültig.
func TestWaechterW7DockerStopWaehrendLauf(t *testing.T) {
	waechterBereit(t)
	nurPlatz1(t)
	const frist = 3 // Sekunden, docker stop -t
	name := project + sandboxContainer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ende := starteLangenLauf(t, ctx)
	defer func() { _, _ = run("docker", "start", name) }() // docker stop startet nicht neu

	t0 := time.Now()
	out, err := run("docker", "stop", "-t", fmt.Sprint(frist), name)
	dauer := time.Since(t0)
	if err != nil {
		t.Fatalf("docker stop: %v\n%s", err, out)
	}
	t.Logf("W7: docker stop -t %d dauerte %.1f s", frist, dauer.Seconds())
	if dauer > (frist+5)*time.Second {
		t.Errorf("docker stop dauerte %v, Docker-Frist %d s", dauer, frist)
	}
	state := strings.TrimSpace(must(t, "docker", "inspect", "-f", "{{.State.Status}}", name))
	if state != "exited" {
		t.Errorf("Container-Zustand %q, want exited", state)
	}
	select {
	case res := <-ende:
		if res.err != nil || res.end != "limit/sandbox_lost" {
			t.Errorf("Ende des unterbrochenen Laufs: %q (Fehler %v), want limit/sandbox_lost", res.end, res.err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("der unterbrochene Lauf endet nicht")
	}
	must(t, "docker", "start", name)
	if _, m := callReady(t, "quick", nil); m["end"] != "ok" {
		t.Fatalf("Lauf nach dem Neustart: %v", m["end"])
	}
}

// laufEnde ist das Ergebnis eines Laufs: "end/detail" oder ein Fehler des Aufrufs.
type laufEnde struct {
	end string
	err error
}

// starteLangenLauf startet waechter_halten und kehrt zurück, sobald das
// Skript läuft (sein innerer Aufruf erreichte das Gateway). Ein busy wird wie
// bei callReady wiederholt; jeder andere Ausgang vor dem inneren Aufruf, auch
// ein Fehler des Aufrufs selbst, bricht den Test sofort ab. Das Ende des
// Laufs kommt über den Kanal.
func starteLangenLauf(t *testing.T, ctx context.Context) <-chan laufEnde {
	t.Helper()
	deadline := time.Now().Add(l1WartenAufLauf)
	for time.Now().Before(deadline) {
		for len(gw.entered) > 0 {
			<-gw.entered
		}
		ende := make(chan laufEnde, 1)
		vorzeitig := make(chan laufEnde, 1)
		go func() {
			_, m, err := tryCallCtx(ctx, project, "waechter_halten", map[string]any{})
			res := laufEnde{err: err}
			if err == nil {
				res.end = fmt.Sprint(m["end"])
				if m["detail"] != nil {
					res.end += "/" + fmt.Sprint(m["detail"])
				}
			}
			ende <- res
			vorzeitig <- res
		}()
		select {
		case <-gw.entered:
			return ende
		case res := <-vorzeitig:
			if res.err != nil || res.end != "busy" {
				t.Fatalf("Lauf endete vor seinem inneren Aufruf: %q, Fehler %v", res.end, res.err)
			}
			time.Sleep(500 * time.Millisecond)
		case <-time.After(l1WartenAufLauf):
			t.Fatal("kein innerer Aufruf")
		}
	}
	t.Fatal("Lauf nicht gestartet (dauernd busy)")
	return nil
}

// W8: pids-Grenze erschöpft, einmal mit lebenden Kindern, einmal mit
// Zombies (SEC R3). Es gibt keine einzelne Soll-Klasse: Der Go-Wächter
// braucht für seine Laufzeit selbst Threads, die auf dieselbe Grenze zählen.
// Verlangt wird eine feste Klasse aus der geschlossenen Menge, ein Ende
// binnen Frist, eine neue Instanz und ein grüner Folgelauf; die gemessene
// Klasse steht in contract/waechter.md.
func TestWaechterW8PidsErschoepft(t *testing.T) {
	waechterBereit(t)
	nurPlatz1(t)
	for _, modus := range []string{"lebend", "zombie"} {
		t.Run(modus, func(t *testing.T) {
			regs := len(instanceRegistrations(t))
			t0 := time.Now()
			res, m := callReady(t, "waechter_pids", map[string]any{"modus": modus})
			dauer := time.Since(t0)
			end := fmt.Sprintf("%v/%v", m["end"], m["detail"])
			var kinder map[string]any
			_ = json.Unmarshal([]byte(text(res)), &kinder)
			t.Logf("W8 %s: Ende %s nach %.1f s, Ausgabe %v", modus, end, dauer.Seconds(), kinder)
			if !slices.Contains([]string{"ok/<nil>", "error/exit", "error/exception", "limit/sandbox_lost"}, end) {
				t.Fatalf("Ende %s liegt außerhalb der festen Klassen", end)
			}
			if dauer > 30*time.Second {
				t.Errorf("Lauf endete erst nach %v", dauer)
			}
			neueInstanzBinnen(t, regs, waechterPlatzFrei)
			if _, m := callReady(t, "quick", nil); m["end"] != "ok" {
				t.Fatalf("Folgelauf: %v", m["end"])
			}
		})
	}
}
