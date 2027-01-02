package runner

import (
	"strconv"
	"strings"
)

// Plätze für gleichzeitige Läufe aus dem Speicher des Containers
// (JanuaPort/januaport#2370). Der Läufer begrenzt selbst nichts: Er meldet die Zahl,
// die Vergabe macht der Kern. Rechenregel und Messwerte: README „Speicher bei
// parallelen Läufen“.
const (
	baseBytes = 32 << 20
	runBytes  = 64 << 20
	// maxPlaetze ist die technische Decke, dieselbe wie im Kern.
	maxPlaetze = 1000
	// fallbackPlaetze gilt ohne erkennbares Limit: Ohne diese Zahl hätte ein
	// Container ohne mem_limit gar keine Grenze.
	fallbackPlaetze = 15
	// cgroup v1 kennt kein „max“: Ohne Limit steht dort eine Zahl nahe 2^63.
	unlimitedFrom = 1 << 62

	cgroupV2Limit = "/sys/fs/cgroup/memory.max"
	cgroupV1Limit = "/sys/fs/cgroup/memory/memory.limit_in_bytes"
)

func plaetzeFromCgroup(read func(string) ([]byte, error)) int {
	raw, err := read(cgroupV2Limit)
	if err != nil {
		raw, err = read(cgroupV1Limit)
	}
	if err != nil {
		return fallbackPlaetze
	}
	// „max“ (v2 ohne Limit) ist keine Zahl und fällt wie Unlesbares auf den Ersatz.
	limit, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || limit >= unlimitedFrom {
		return fallbackPlaetze
	}
	if limit < baseBytes+runBytes {
		return 1
	}
	return int(min((limit-baseBytes)/runBytes, maxPlaetze))
}
