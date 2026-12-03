package fensterio

import "testing"

// JanuaPort/januaport#1649 A: „Das Fenster dieser App ist im Vordergrund“ heißt GetForegroundWindow gleich dem
// Top-Level-Fenster der App. Ein Handle 0 (kein Fenster) ist nie der Vordergrund, auch wenn Windows 0 meldet.
func TestIstVordergrund(t *testing.T) {
	for _, tc := range []struct {
		name         string
		hwnd, vorn   uintptr
		wantVordergr bool
	}{
		{"gleiches Fenster", 0x1234, 0x1234, true},
		{"anderes Fenster", 0x1234, 0x9999, false},
		{"kein Vordergrundfenster", 0x1234, 0, false},
		{"kein eigenes Fenster, keins vorn", 0, 0, false},
		{"kein eigenes Fenster, anderes vorn", 0, 0x9999, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := istVordergrund(tc.hwnd, func() uintptr { return tc.vorn }); got != tc.wantVordergr {
				t.Fatalf("istVordergrund = %v", got)
			}
		})
	}
}

// WM_ACTIVATE trägt im Low-Word den Zustand: WA_INACTIVE (0) ist keine Aktivierung, WA_ACTIVE (1) und
// WA_CLICKACTIVE (2) sind eine. Das High-Word (Minimierung) und der lParam spielen keine Rolle.
func TestIstAktivierung(t *testing.T) {
	for _, tc := range []struct {
		name string
		wp   uintptr
		want bool
	}{
		{"WA_INACTIVE", 0, false},
		{"WA_ACTIVE", 1, true},
		{"WA_CLICKACTIVE", 2, true},
		{"WA_INACTIVE, minimiert", 0x10000, false},
		{"WA_ACTIVE, minimiert", 0x10001, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := istAktivierung(tc.wp); got != tc.want {
				t.Fatalf("istAktivierung(%#x) = %v", tc.wp, got)
			}
		})
	}
}
