// Package dpi erklärt die DPI-Awareness des Bedienfelds und rechnet feste Pixelmaße auf die DPI eines Fensters um
// (#1628). Dieser Teil ist reines Go; die Windows-Aufrufe stehen in dpi_windows.go.
package dpi

// Base ist die Bezugs-DPI (100 %). Alle festen Maße im Code gelten bei Base.
const Base = 96

// Proc ist ein Windows-Einsprung; *windows.LazyProc erfüllt ihn, Tests setzen Doubles ein.
type Proc interface {
	Find() error
	Call(a ...uintptr) (r1, r2 uintptr, lastErr error)
}

// Method nennt, welcher Weg die Awareness gesetzt hat.
type Method int

const (
	NotSet       Method = iota // kein Weg gelang oder keiner war vorhanden (Prozess bleibt wie er ist)
	PerMonitorV2               // SetProcessDpiAwarenessContext(-4), Windows 10 1703+
	PerMonitor                 // SetProcessDpiAwareness(2), Windows 8.1+
	SystemAware                // SetProcessDPIAware, Windows Vista+
)

const (
	contextPerMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	awarenessPerMonitor = 2           // PROCESS_PER_MONITOR_DPI_AWARE
)

// Declare versucht die Wege in fester Reihenfolge, bis einer gelingt: V2, dann shcore, dann der alte Aufruf.
// Eine fehlende Funktion oder ein Fehlschlag (auch E_ACCESSDENIED, wenn die Awareness schon feststeht) führt
// still zum nächsten Weg; nie zu einem Abbruch. Der Aufrufcode (GetLastError) ist nie das Urteil, nur der
// Rückgabewert: BOOL ungleich 0, bei shcore das HRESULT S_OK.
func Declare(ctx, shcore, legacy Proc) Method {
	if call(ctx, contextPerMonitorV2) != 0 {
		return PerMonitorV2
	}
	if usable(shcore) && uint32(callRaw(shcore, awarenessPerMonitor)) == 0 {
		return PerMonitor
	}
	if call(legacy) != 0 {
		return SystemAware
	}
	return NotSet
}

func usable(p Proc) bool { return p != nil && p.Find() == nil }

func callRaw(p Proc, a ...uintptr) uintptr {
	r, _, _ := p.Call(a...)
	return r
}

// call ruft einen BOOL-Einsprung; fehlt er, ist das Ergebnis 0 (Fehlschlag).
func call(p Proc, a ...uintptr) uintptr {
	if !usable(p) {
		return 0
	}
	return uintptr(uint32(callRaw(p, a...)))
}

// Normalize liefert die DPI oder Base, wenn sie unbekannt (0) oder ungültig ist.
func Normalize(dpi int) int {
	if dpi <= 0 {
		return Base
	}
	return dpi
}

// Scale rechnet ein festes Maß bei Base auf dpi um: px*dpi/96, kaufmännisch gerundet (vom Nullpunkt weg,
// damit auch negative Schrifthöhen symmetrisch laufen).
func Scale(px, dpi int) int { return Rescale(px, Base, dpi) }

// Rescale rechnet px von der DPI from auf die DPI to um (px*to/from, gerundet); unbekannte DPI gilt als Base.
func Rescale(px, from, to int) int {
	from, to = Normalize(from), Normalize(to)
	n := px * to
	if n < 0 {
		return -((-n + from/2) / from)
	}
	return (n + from/2) / from
}

// Box ist ein Rechteck in Pixeln, bei Base entworfen.
type Box struct{ X, Y, W, H int }

// Scaled rechnet die Box auf dpi um.
func (b Box) Scaled(dpi int) Box {
	return Box{Scale(b.X, dpi), Scale(b.Y, dpi), Scale(b.W, dpi), Scale(b.H, dpi)}
}

// Fit verkleinert die Box auf die Fläche und schiebt sie hinein. Eine leere Fläche (unbekannt) ändert nichts.
func (b Box) Fit(area Box) Box {
	if area.W <= 0 || area.H <= 0 {
		return b
	}
	w, h := min(b.W, area.W), min(b.H, area.H)
	x, y := max(area.X, min(b.X, area.X+area.W-w)), max(area.Y, min(b.Y, area.Y+area.H-h))
	return Box{x, y, w, h}
}
