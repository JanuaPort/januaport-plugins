package platform

import "testing"

// Das Setup (#2136) liest aus Aufgabe oder Run-Eintrag, welches Programm heute startet.
func TestBefehlAusAufgabe(t *testing.T) {
	for _, c := range []struct {
		name, xml, want string
		ok              bool
	}{
		{"eigene Definition", taskDefinition(`C:\Ein & Aus\desktop-runner.exe`, "S-1-5-21-1", `C:\Windows\System32`), `C:\Ein & Aus\desktop-runner.exe`, true},
		{"UTF-16 wie vom Taskplaner", `<?xml version="1.0" encoding="UTF-16"?><Task><Actions Context="Author"><Exec><Command>C:\a\desktop-runner.exe</Command></Exec></Actions></Task>`, `C:\a\desktop-runner.exe`, true},
		{"in Anführungszeichen", `<Task><Actions><Exec><Command>"C:\a b\desktop-runner.exe"</Command></Exec></Actions></Task>`, `C:\a b\desktop-runner.exe`, true},
		{"ohne Befehl", `<Task><Actions/></Task>`, "", false},
		{"kein XML", `<Task`, "", false},
	} {
		if got, ok := befehlAusAufgabe(c.xml); got != c.want || ok != c.ok {
			t.Errorf("%s: %q %v", c.name, got, ok)
		}
	}
}

func TestBefehlAusRun(t *testing.T) {
	for _, c := range []struct {
		wert, want string
		ok         bool
	}{
		{`"C:\a b\desktop-runner.exe" run`, `C:\a b\desktop-runner.exe`, true},
		{`C:\a\desktop-runner.exe run`, `C:\a\desktop-runner.exe`, true},
		{`C:\a\desktop-runner.exe`, `C:\a\desktop-runner.exe`, true},
		{`"C:\a b\desktop-runner.exe`, "", false},
		{"", "", false},
		{"   ", "", false},
	} {
		if got, ok := befehlAusRun(c.wert); got != c.want || ok != c.ok {
			t.Errorf("%q: %q %v", c.wert, got, ok)
		}
	}
}
