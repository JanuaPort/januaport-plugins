//go:build windows

package fensterio

import "testing"

// Nur nativ unter Windows: der echte Aufruf von GetForegroundWindow. Ein Handle, das nicht der Vordergrund ist,
// gilt nie als Vordergrund; ein Fenster ohne Handle auch nicht.
func TestWindowsVordergrundNaht(t *testing.T) {
	vorn := foregroundWindow()
	if istVordergrund(0, foregroundWindow) {
		t.Fatal("Handle 0 gilt als Vordergrund")
	}
	if vorn != 0 {
		if !istVordergrund(vorn, foregroundWindow) {
			t.Fatal("das Vordergrundfenster gilt nicht als Vordergrund")
		}
		if istVordergrund(vorn+4, foregroundWindow) {
			t.Fatal("ein fremdes Handle gilt als Vordergrund")
		}
	}
}
