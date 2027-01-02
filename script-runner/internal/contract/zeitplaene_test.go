package contract

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

// JanuaPort/januaport#2371: Die Meldung trägt 1000 Zeitpläne und bleibt auch mit den
// längsten Werten unter 1 MiB; dort schneidet der Kern eine Antwort des Läufers ab
// (maxResponseBytes in internal/upstream im Kern-Repo).
func TestToolsListWithThousandLongestSchedulesStaysBelowCoreCap(t *testing.T) {
	sched := make([]ScheduleStatus, 1001)
	for i := range sched {
		sched[i] = ScheduleStatus{
			Name: fmt.Sprintf("%048d", i), State: ScheduleDisabled, Reason: ScheduleReasonToken,
			NextRun: "2026-10-13T06:00:00Z", LastRun: "2026-10-12T06:00:00Z", LastEnd: "limit/sandbox_lost",
			Missed: math.MaxUint64, SkippedBusy: math.MaxUint64,
		}
	}
	res := ToolsList(Version, nil, IsolationGVisor, sched)
	if got := res.Meta[MetaRunner].(RunnerMeta).Schedules; len(got) != 1000 || MaxSchedules != 1000 {
		t.Fatalf("%d Zeitpläne gemeldet, Grenze %d", len(got), MaxSchedules)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("tools/list mit %d längsten Zeitplänen: %d Byte", MaxSchedules, len(raw))
	if len(raw) >= 1<<20 {
		t.Fatalf("%d Byte", len(raw))
	}
}

// max_schedules ist additiv: Ein Kern, der den Schlüssel nicht kennt, überliest ihn.
func TestRunnerMetaMaxSchedulesIsAdditive(t *testing.T) {
	off, err := json.Marshal(RunnerMeta{Contract: Version, Isolation: IsolationGVisor, Pins: []PinStatus{}})
	if err != nil || strings.Contains(string(off), "max_schedules") {
		t.Fatalf("max_schedules im Draht, obwohl unbelegt: %s %v", off, err)
	}
	on, err := json.Marshal(RunnerMeta{Contract: Version, Isolation: IsolationGVisor, Pins: []PinStatus{}, MaxSchedules: MaxSchedules})
	if err != nil || !strings.Contains(string(on), `"max_schedules":1000`) {
		t.Fatalf("max_schedules fehlt: %s %v", on, err)
	}
}
