package mediator

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/frame"
)

// #1826 (Unteraufgabe von JanuaPort/januaport#1661): Ein lokaler Skript-Pin, dessen
// jnpt-script.yaml title und use_case trägt, wird am echten MCP-Adapter bereit und
// läuft. Die beiden Werte erscheinen weder in tools/list noch als eigenes Feld im Job
// (die gepinnte Manifestdatei geht wie bisher base64-kodiert mit) noch im Laufergebnis:
// Sie sind Beschreibung für den Kern, ohne Wirkung im Läufer.
func TestManifestMitTitleUndUseCaseWirdBereitUndLaeuftAmAdapter(t *testing.T) {
	const titel, useCase = "Kanarienvogel-Titel-1826", "kanarienvogel-usecase-1826"
	fx := newFixtureWith(t, func(f *fixture) {
		f.write("titled/jnpt-script.yaml", strings.Replace(quickManifest, "name: quick", "name: titled", 1)+
			"title: "+titel+"\nuse_case: "+useCase+"\n")
		f.write("titled/main.py", "print('titled')\n")
	})
	e := newEnvFx(t, fx, nil)
	e.writePins([]pinRow{{Name: "titled", Path: "titled", Commit: fx.commit}})
	g := dialGuard(t, e.sock, "i1", 2)
	e.waitReady("titled")
	if state, reason := e.pinState("titled"); state != contract.StateReady {
		t.Fatalf("Pin = %s/%s, erwartet ready", state, reason)
	}
	list, _ := json.Marshal(e.listTools())
	jobs := make(chan frame.Job, 1)
	go func() {
		jobs <- g.job()
		g.send(frame.Output{Type: frame.TypeOutput, Data: `{"ok":true}`})
		g.exited(0)
	}()
	res := e.mustCall("titled", map[string]any{})
	assertEnd(t, res, contract.EndOK, "")
	job, _ := json.Marshal(<-jobs)
	out, _ := json.Marshal(res)
	for name, b := range map[string][]byte{"tools/list": list, "Job": job, "Ergebnis": out} {
		if strings.Contains(string(b), titel) || strings.Contains(string(b), useCase) {
			t.Fatalf("%s trägt title oder use_case: %s", name, b)
		}
	}
}
