package apphost

import (
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
)

// #2224 (A2): App-Bündel nehmen nie eine Hülle an, auch nicht mit einem sonst
// gültigen ersten Bündel.
func TestAppBundleNeverAcceptsAnEnvelope(t *testing.T) {
	b, commit := bundle(t, "demo", []fileSpec{{name: "index.html", data: "<p>ok</p>"}})
	if _, err := loadPackage(b, commit, "demo"); err != nil {
		t.Fatalf("Gegenstück: %v", err)
	}
	if files, err := loadPackage(huelle.Write(b, b), commit, "demo"); err == nil || files != nil {
		t.Fatalf("Hülle angenommen: %v", err)
	}
}
