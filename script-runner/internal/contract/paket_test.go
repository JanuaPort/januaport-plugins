package contract

import (
	"encoding/json"
	"testing"
)

// #2224 (A8): die Zustandsmeldung je Pin trägt das Paket additiv.
func TestPinStatusPackageShape(t *testing.T) {
	res := ToolsList(LegacyVersion, []ListedPin{
		{Name: "mit", Commit: "c", State: StatePending, Package: &PinPackage{Name: "auswertung", Number: 3, LockSHA256: "ab"}},
		{Name: "ohne", Commit: "c", State: StatePending},
	}, IsolationGVisor, nil)
	b, err := json.Marshal(res.Meta[MetaRunner].(RunnerMeta).Pins)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"name":"mit","commit":"c","state":"pending","package":{"name":"auswertung","number":3,"lock_sha256":"ab"}},` +
		`{"name":"ohne","commit":"c","state":"pending"}]`
	if string(b) != want {
		t.Fatalf("pins = %s\nwant   %s", b, want)
	}
}

func TestLibsPackageWireValues(t *testing.T) {
	if HeaderLibsPackage != "X-Jnpt-Bibliothekspaket" || ReasonLibsPackageUnsupported != "libs_package_unsupported" {
		t.Fatalf("%q %q", HeaderLibsPackage, ReasonLibsPackageUnsupported)
	}
}
