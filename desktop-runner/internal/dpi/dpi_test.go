package dpi

import (
	"errors"
	"reflect"
	"testing"
)

// fakeProc ersetzt eine Windows-API: missing wie eine fehlende DLL oder Funktion, ret ist der Rückgabewert.
type fakeProc struct {
	name    string
	missing bool
	ret     uintptr
	log     *[]string
	args    []uintptr
}

func (f *fakeProc) Find() error {
	if f.missing {
		return errors.New("nicht gefunden")
	}
	return nil
}

func (f *fakeProc) Call(a ...uintptr) (uintptr, uintptr, error) {
	*f.log = append(*f.log, f.name)
	f.args = a
	return f.ret, 0, errors.New("Aufrufcode ist nie das Urteil")
}

func TestDeclareRueckfallkette(t *testing.T) {
	for _, tc := range []struct {
		name                string
		ctx, shcore, legacy fakeProc
		nilCtx              bool
		want                Method
		wantCalls           []string
	}{
		{"V2 gelingt, nichts weiter", fakeProc{ret: 1}, fakeProc{ret: 0}, fakeProc{ret: 1}, false, PerMonitorV2, []string{"ctx"}},
		{"V2 fehlt, shcore gelingt", fakeProc{missing: true}, fakeProc{ret: 0}, fakeProc{ret: 1}, false, PerMonitor, []string{"shcore"}},
		{"V2 scheitert (0), shcore gelingt", fakeProc{ret: 0}, fakeProc{ret: 0}, fakeProc{ret: 1}, false, PerMonitor, []string{"ctx", "shcore"}},
		{"V2 und shcore fehlen, alt gelingt", fakeProc{missing: true}, fakeProc{missing: true}, fakeProc{ret: 1}, false, SystemAware, []string{"legacy"}},
		{"shcore HRESULT E_ACCESSDENIED, alt gelingt", fakeProc{ret: 0}, fakeProc{ret: 0x80070005}, fakeProc{ret: 1}, false, SystemAware, []string{"ctx", "shcore", "legacy"}},
		{"alles scheitert, kein Abbruch", fakeProc{ret: 0}, fakeProc{ret: 0x80070005}, fakeProc{ret: 0}, false, NotSet, []string{"ctx", "shcore", "legacy"}},
		{"alles fehlt, kein Abbruch", fakeProc{missing: true}, fakeProc{missing: true}, fakeProc{missing: true}, false, NotSet, nil},
		{"nil-Weg gilt als fehlend", fakeProc{}, fakeProc{ret: 0}, fakeProc{ret: 1}, true, PerMonitor, []string{"shcore"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log []string
			tc.ctx.name, tc.shcore.name, tc.legacy.name = "ctx", "shcore", "legacy"
			tc.ctx.log, tc.shcore.log, tc.legacy.log = &log, &log, &log
			var ctx Proc = &tc.ctx
			if tc.nilCtx {
				ctx = nil
			}
			if got := Declare(ctx, &tc.shcore, &tc.legacy); got != tc.want {
				t.Fatalf("Declare = %v, erwartet %v", got, tc.want)
			}
			if !reflect.DeepEqual(log, tc.wantCalls) {
				t.Fatalf("Aufrufe %v, erwartet %v", log, tc.wantCalls)
			}
		})
	}
}

func TestDeclareArgumente(t *testing.T) {
	var log []string
	ctx := &fakeProc{name: "ctx", log: &log}
	shcore := &fakeProc{name: "shcore", ret: 0x80070005, log: &log} // scheitert, damit auch der alte Weg gerufen wird
	legacy := &fakeProc{name: "legacy", ret: 1, log: &log}
	if Declare(ctx, shcore, legacy) != SystemAware {
		t.Fatal("alt muss gelingen")
	}
	if len(ctx.args) != 1 || int32(ctx.args[0]) != -4 {
		t.Fatalf("SetProcessDpiAwarenessContext braucht -4 (PER_MONITOR_AWARE_V2): %v", ctx.args)
	}
	if len(shcore.args) != 1 || shcore.args[0] != 2 {
		t.Fatalf("SetProcessDpiAwareness braucht 2 (PROCESS_PER_MONITOR_DPI_AWARE): %v", shcore.args)
	}
	if len(legacy.args) != 0 {
		t.Fatalf("SetProcessDPIAware hat keine Argumente: %v", legacy.args)
	}
}

func TestScale(t *testing.T) {
	for _, tc := range []struct{ px, dpi, want int }{
		{100, 96, 100},
		{100, 120, 125},
		{100, 144, 150},
		{100, 192, 200},
		{640, 144, 960},
		{56, 144, 84},
		{1, 144, 2},     // 1,5 rundet auf
		{1, 120, 1},     // 1,25 rundet ab
		{3, 120, 4},     // 3,75
		{0, 144, 0},     //
		{100, 0, 100},   // unbekannte DPI: wie 96
		{100, -5, 100},  // ungültig: wie 96
		{-11, 144, -17}, // Schrifthöhe in logischen Einheiten ist negativ; -16,5 rundet vom Nullpunkt weg
		{-11, 96, -11},
	} {
		if got := Scale(tc.px, tc.dpi); got != tc.want {
			t.Errorf("Scale(%d, %d) = %d, erwartet %d", tc.px, tc.dpi, got, tc.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[int]int{0: 96, -1: 96, 96: 96, 144: 144, 288: 288} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%d) = %d, erwartet %d", in, got, want)
		}
	}
}

func TestRescale(t *testing.T) {
	for _, tc := range []struct{ px, from, to, want int }{
		{640, 96, 144, 960},
		{960, 144, 96, 640},
		{640, 144, 144, 640},
		{640, 0, 144, 960}, // unbekannt gilt als 96
		{640, 96, 0, 640},
		{0, 96, 144, 0},
	} {
		if got := Rescale(tc.px, tc.from, tc.to); got != tc.want {
			t.Errorf("Rescale(%d, %d, %d) = %d, erwartet %d", tc.px, tc.from, tc.to, got, tc.want)
		}
	}
}

func TestBoxScaled(t *testing.T) {
	b := Box{X: 20, Y: 210, W: 285, H: 40}
	if got := b.Scaled(96); got != b {
		t.Fatalf("bei 96 unverändert: %+v", got)
	}
	if got := b.Scaled(0); got != b {
		t.Fatalf("bei 0 wie 96: %+v", got)
	}
	if got, want := b.Scaled(150), (Box{X: 31, Y: 328, W: 445, H: 63}); got != want {
		t.Fatalf("Scaled(150) = %+v, erwartet %+v", got, want)
	}
}

// Nele A4: Ein Fenster wird auf den Arbeitsbereich verkleinert und hineingeschoben; was passt, bleibt unverändert.
func TestBoxFit(t *testing.T) {
	bildschirm := Box{X: 0, Y: 0, W: 1920, H: 1040}
	for name, c := range map[string]struct{ fenster, flaeche, want Box }{
		"passt":                    {Box{100, 100, 760, 640}, bildschirm, Box{100, 100, 760, 640}},
		"zu hoch":                  {Box{100, 100, 1140, 1080}, bildschirm, Box{100, 0, 1140, 1040}},
		"ragt unten rechts":        {Box{1500, 600, 760, 640}, bildschirm, Box{1160, 400, 760, 640}},
		"ragt oben links":          {Box{-20, -10, 760, 640}, bildschirm, Box{0, 0, 760, 640}},
		"Bildschirm links davon":   {Box{-100, 500, 760, 640}, Box{-1280, 0, 1280, 984}, Box{-760, 344, 760, 640}},
		"größer in beiden":         {Box{50, 50, 3000, 2000}, bildschirm, bildschirm},
		"Arbeitsbereich unbekannt": {Box{100, 100, 1140, 1080}, Box{}, Box{100, 100, 1140, 1080}},
	} {
		if got := c.fenster.Fit(c.flaeche); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
