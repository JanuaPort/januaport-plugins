package setupwin

import (
	"os"
	"reflect"
	"strconv"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

func testEintrag(t *testing.T) AppEintrag {
	t.Helper()
	basis := `Software\JanuaPort-Setup-Test-` + strconv.Itoa(os.Getpid())
	a := AppEintrag{Schluessel: basis + `\Uninstall\JanuaPort`}
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, a.Schluessel)
		_ = registry.DeleteKey(registry.CURRENT_USER, basis+`\Uninstall`)
		_ = registry.DeleteKey(registry.CURRENT_USER, basis)
	})
	return a
}

func TestWindowsAppEintrag(t *testing.T) {
	a := testEintrag(t)
	if _, da, err := a.Lesen(); da || err != nil {
		t.Fatal("vorher", da, err)
	}
	leer, err := a.Schnappschuss()
	if err != nil {
		t.Fatal(err)
	}
	ordner := `C:\Ein Ordner\Laeufer`
	want := setup.Eintrag{Version: "1.2.0", Ordner: ordner, Entfernen: []string{ordner + `\JanuaPort-Setup.exe`, "entfernen"}}
	if err := a.Schreiben(want); err != nil {
		t.Fatal(err)
	}
	got, da, err := a.Lesen()
	if err != nil || !da || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v %v", got, da, err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, a.Schluessel, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	for name, soll := range map[string]string{
		"DisplayName": "JanuaPort", "DisplayVersion": "1.2.0", "Publisher": "JanuaPort GmbH",
		"DisplayIcon":          `"` + ordner + `\jnpt-bedienfeld.exe"`,
		"InstallLocation":      `"` + ordner + `"`,
		"UninstallString":      `"` + ordner + `\JanuaPort-Setup.exe" entfernen`,
		"QuietUninstallString": `"` + ordner + `\JanuaPort-Setup.exe" entfernen still`,
	} {
		if v, _, err := k.GetStringValue(name); err != nil || v != soll {
			t.Errorf("%s = %q %v, erwartet %q", name, v, err, soll)
		}
	}
	for _, name := range []string{"NoModify", "NoRepair"} {
		if v, _, err := k.GetIntegerValue(name); err != nil || v != 1 {
			t.Error(name, v, err)
		}
	}
	k.Close()
	vorher, err := a.Schnappschuss()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Schreiben(setup.Eintrag{Version: "1.3.0", Ordner: ordner, Entfernen: want.Entfernen}); err != nil {
		t.Fatal(err)
	}
	if err := vorher(); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := a.Lesen(); !reflect.DeepEqual(got, want) {
		t.Errorf("Rückweg %+v", got)
	}
	if err := a.Entfernen(); err != nil {
		t.Fatal(err)
	}
	if err := a.Entfernen(); err != nil {
		t.Error("ein fehlender Eintrag ist kein Fehler", err)
	}
	if err := a.Schreiben(want); err != nil {
		t.Fatal(err)
	}
	if err := leer(); err != nil {
		t.Fatal(err)
	}
	if _, da, err := a.Lesen(); da || err != nil {
		t.Error("Rückweg auf „kein Eintrag“", da, err)
	}
}
