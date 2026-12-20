package laufkern_test

import (
	"os/exec"
	"strings"
	"testing"
)

func TestNurStandardbibliothek(t *testing.T) {
	// Auch transitive Abhängigkeiten und Testimporte erfassen.
	out, err := exec.Command("go", "list", "-mod=readonly", "-deps", "-test", "-f",
		`{{if not .Standard}}{{if ne .Module.Path "github.com/januaport/januaport-plugins/laufkern"}}{{.ImportPath}}{{end}}{{end}}`, "./...").Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	if deps := strings.TrimSpace(string(out)); deps != "" {
		t.Fatalf("externe Pakete im Laufkern (auch MCP-SDK und script-runner sind gesperrt):\n%s", deps)
	}
}
