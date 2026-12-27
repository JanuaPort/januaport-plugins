package setup

import (
	"reflect"
	"testing"
)

// Der Wortlaut, abgeschrieben aus den abgestimmten Texten (JanuaPort/januaport#2136). Jede Zeile ist ein Dialog
// mit Überschrift, Text darunter, Knöpfen und vorbelegtem Knopf.
func TestWortlaut(t *testing.T) {
	schliessen := []string{"Schließen"}
	entfernen := []string{"Entfernen", "Abbrechen"}
	const offenRoboter = "Auf diesem Rechner liegen noch Ergebnisse, die nicht übertragen sind. Mit der Kopplung gehen sie verloren."
	const offenPC = "Auf diesem Rechner liegen noch Ergebnisse, die nicht übertragen sind. Sie gehen dabei verloren."
	const unpruefbar = "Ob alle Ergebnisse übertragen sind, ließ sich nicht prüfen. Fehlende gehen dabei verloren."
	const pcText = "Ihre Anmeldung und Ihre Auswahl „Automatisch ausführen“ werden auf diesem Rechner gelöscht."
	const roboterText = "Danach laufen hier keine Skripte mehr. Ihre IT muss das Gerät zusätzlich in der Verwaltung widerrufen."
	const update = "JanuaPort wird dafür kurz beendet und startet danach wieder."
	haken := func(hinweis string) *Haekchen {
		return &Haekchen{Text: "Auch die Kopplung entfernen", Gesetzt: true, Hinweis: hinweis}
	}
	for _, f := range []struct {
		name string
		ist  Dialog
		soll Dialog
	}{
		{"neu", dialogNeu(), Dialog{Kopf: "JanuaPort installieren?", Text: "JanuaPort wird für Ihr Windows-Konto installiert. Adminrechte brauchen Sie nicht.", Knoepfe: []string{"Installieren", "Abbrechen"}}},
		{"neu fertig", dialogNeuFertig(), Dialog{Kopf: "JanuaPort ist installiert.", Text: "Sie finden es im Startmenü und als Symbol im Infobereich.", Knoepfe: []string{"JanuaPort öffnen", "Schließen"}}},
		{"ohne Fenster installiert", dialogOhneFenster("installiert"), Dialog{Kopf: "JanuaPort ist installiert, das Fenster fehlt noch.", Text: "Auf diesem Rechner fehlt die Microsoft-Komponente WebView2. Bitte wenden Sie sich an Ihre IT.", Knoepfe: schliessen}},
		{"ohne Fenster aktualisiert", dialogOhneFenster("aktualisiert"), Dialog{Kopf: "JanuaPort ist aktualisiert, das Fenster fehlt noch.", Text: "Auf diesem Rechner fehlt die Microsoft-Komponente WebView2. Bitte wenden Sie sich an Ihre IT.", Knoepfe: schliessen}},
		{"update", dialogUpdate("1.2.0", "1.1.0", false), Dialog{Kopf: "JanuaPort auf Version 1.2.0 aktualisieren?", Text: "Installiert ist Version 1.1.0. " + update, Knoepfe: []string{"Aktualisieren", "Abbrechen"}}},
		{"update persönlich", dialogUpdate("1.2.0", "1.1.0", true), Dialog{Kopf: "JanuaPort auf Version 1.2.0 aktualisieren?", Text: "Installiert ist Version 1.1.0. " + update + " Danach melden Sie sich neu an.", Knoepfe: []string{"Aktualisieren", "Abbrechen"}}},
		{"update ohne bekannte Version", dialogUpdate("1.2.0", "", false), Dialog{Kopf: "JanuaPort auf Version 1.2.0 aktualisieren?", Text: update, Knoepfe: []string{"Aktualisieren", "Abbrechen"}}},
		{"update wartet", dialogUpdateWartet(), Dialog{Kopf: "Gerade läuft ein Skript.", Text: "Das Update beginnt von selbst, sobald es fertig ist.", Knoepfe: []string{"Update abbrechen"}}},
		{"update fertig", dialogUpdateFertig("1.2.0"), Dialog{Kopf: "JanuaPort ist jetzt auf Version 1.2.0.", Knoepfe: schliessen}},
		{"gleiche Version", dialogGleich("1.2.0", false), Dialog{Kopf: "JanuaPort ist schon auf Version 1.2.0.", Text: "Sie können es neu installieren, wenn etwas nicht funktioniert.", Knoepfe: []string{"Neu installieren", "Schließen"}}},
		{"gleiche Version persönlich", dialogGleich("1.2.0", true), Dialog{Kopf: "JanuaPort ist schon auf Version 1.2.0.", Text: "Sie können es neu installieren, wenn etwas nicht funktioniert. Danach melden Sie sich neu an.", Knoepfe: []string{"Neu installieren", "Schließen"}}},
		{"zweites Setup", dialogSetupLaeuft(), Dialog{Kopf: "Das Setup läuft schon.", Text: "Bitte schließen Sie es zuerst ab.", Knoepfe: schliessen}},
		{"neuere Version", dialogNeuere("1.3.0", "1.2.0"), Dialog{Kopf: "Auf diesem Rechner ist schon eine neuere Version.", Text: "Installiert ist Version 1.3.0, dieses Setup enthält Version 1.2.0. Es wurde nichts geändert.", Knoepfe: schliessen}},
		{"Administrator", dialogErhoeht(), Dialog{Kopf: "Bitte ohne Adminrechte starten.", Text: "JanuaPort gehört in Ihr eigenes Windows-Konto. Öffnen Sie das Setup mit einem Doppelklick, nicht mit „Als Administrator ausführen“. Es wurde nichts geändert.", Knoepfe: schliessen}},
		{"Fehler neu", dialogFehlerNeu("S-07"), Dialog{Kopf: "Die Installation hat nicht geklappt.", Text: "Bitte wenden Sie sich an Ihre IT. Code für die IT: S-07", Knoepfe: schliessen}},
		{"Fehler, läuft", dialogFehlerLaeuft("1.1.0", "S-07"), Dialog{Kopf: "Das Update hat nicht geklappt.", Text: "JanuaPort läuft weiter mit Version 1.1.0. Code für die IT: S-07", Knoepfe: schliessen}},
		{"Fehler, läuft, Version unbekannt", dialogFehlerLaeuft("", "S-07"), Dialog{Kopf: "Das Update hat nicht geklappt.", Text: "JanuaPort läuft weiter mit der bisherigen Version. Code für die IT: S-07", Knoepfe: schliessen}},
		{"Fehler, steht", dialogFehlerSteht("S-07"), Dialog{Kopf: "Das Update hat nicht geklappt, und JanuaPort läuft gerade nicht.", Text: "Bitte wenden Sie sich an Ihre IT. Code für die IT: S-07", Knoepfe: schliessen}},
		{"Fehler, Rückweg nicht möglich", dialogFehlerOffen("S-12"), Dialog{Kopf: "Das Update ist nicht vollständig.", Text: "JanuaPort läuft, aber bitte wenden Sie sich an Ihre IT. Code für die IT: S-12", Knoepfe: schliessen}},
		{"Fehler, nicht prüfbar", dialogFehlerUnklar("S-12"), Dialog{Kopf: "Das Update hat nicht geklappt.", Text: "Bitte wenden Sie sich an Ihre IT. Code für die IT: S-12", Knoepfe: schliessen}},
		{"entfernen PC", dialogEntfernenPC(OffenNein), Dialog{Kopf: "JanuaPort entfernen?", Text: pcText, Knoepfe: entfernen, Vorbelegt: 1}},
		{"entfernen PC offen", dialogEntfernenPC(OffenJa), Dialog{Kopf: "JanuaPort entfernen?", Text: pcText + " " + offenPC, Knoepfe: entfernen, Vorbelegt: 1}},
		{"entfernen PC unprüfbar", dialogEntfernenPC(OffenUnbekannt), Dialog{Kopf: "JanuaPort entfernen?", Text: pcText + " " + unpruefbar, Knoepfe: entfernen, Vorbelegt: 1}},
		{"entfernen Roboter", dialogEntfernenRoboter(OffenNein), Dialog{Kopf: "JanuaPort von diesem Roboter-Rechner entfernen?", Text: roboterText, Knoepfe: entfernen, Vorbelegt: 1, Haekchen: haken("")}},
		{"entfernen Roboter offen", dialogEntfernenRoboter(OffenJa), Dialog{Kopf: "JanuaPort von diesem Roboter-Rechner entfernen?", Text: roboterText, Knoepfe: entfernen, Vorbelegt: 1, Haekchen: haken(offenRoboter)}},
		{"entfernen Roboter unprüfbar", dialogEntfernenRoboter(OffenUnbekannt), Dialog{Kopf: "JanuaPort von diesem Roboter-Rechner entfernen?", Text: roboterText, Knoepfe: entfernen, Vorbelegt: 1, Haekchen: haken(unpruefbar)}},
		{"entfernen wartet", dialogEntfernenWartet(), Dialog{Kopf: "Gerade läuft ein Skript.", Text: "JanuaPort wird entfernt, sobald es fertig ist.", Knoepfe: []string{"Entfernen abbrechen"}}},
		{"entfernt", dialogEntfernt(false), Dialog{Kopf: "JanuaPort ist entfernt.", Knoepfe: schliessen}},
		{"entfernt, Kopplung bleibt", dialogEntfernt(true), Dialog{Kopf: "JanuaPort ist entfernt.", Text: "Die Kopplung ist auf diesem Rechner noch gespeichert.", Knoepfe: schliessen}},
		{"entfernen Fehler", dialogEntfernenFehler("S-14"), Dialog{Kopf: "JanuaPort ließ sich nicht vollständig entfernen.", Text: "Bitte wenden Sie sich an Ihre IT. Code für die IT: S-14", Knoepfe: schliessen}},
		{"spät offen", dialogSpaet(OffenJa), Dialog{Kopf: "Noch nicht alle Ergebnisse sind übertragen.", Text: "Wenn Sie JanuaPort jetzt entfernen, gehen sie verloren.", Knoepfe: []string{"Trotzdem entfernen", "Abbrechen"}, Vorbelegt: 1}},
		{"spät unprüfbar", dialogSpaet(OffenUnbekannt), Dialog{Kopf: "Ob alle Ergebnisse übertragen sind, ließ sich nicht prüfen.", Text: "Fehlende gehen dabei verloren.", Knoepfe: []string{"Trotzdem entfernen", "Abbrechen"}, Vorbelegt: 1}},
		{"Zugang bleibt", dialogZugang("S-13"), Dialog{Kopf: "JanuaPort ließ sich nicht vollständig entfernen.", Text: "Auf diesem Rechner ist noch ein Zugang gespeichert. Bitte wenden Sie sich an Ihre IT, damit sie ihn widerruft. Code für die IT: S-13", Knoepfe: schliessen}},
		{"Fortschritt", dialogFortschritt(), Dialog{Kopf: "JanuaPort wird installiert …"}},
	} {
		if !reflect.DeepEqual(f.ist, f.soll) {
			t.Errorf("%s:\n ist  %#v %+v\n soll %#v %+v", f.name, f.ist, f.ist.Haekchen, f.soll, f.soll.Haekchen)
		}
	}
	// Für einen Dialog ohne Häkchen: eigene Frage mit benannten Knöpfen, nie „Ja“ und „Nein“.
	if Titel != "JanuaPort Setup" || KopplungFrage != "Auch die Kopplung entfernen?" || KopplungEntfernen != "Kopplung entfernen" || KopplungBehalten != "Kopplung behalten" {
		t.Error("Titel oder Ersatzfrage weichen ab", Titel, KopplungFrage, KopplungEntfernen, KopplungBehalten)
	}
}

// Fehlercodes sind kurz und fest, die Rückgabewerte für die IT Konstanten.
func TestCodes(t *testing.T) {
	if CodeFertig != 0 || CodeSkriptLaeuft != 2 || CodeNeuereVersion != 3 || CodeErhoeht != 4 || CodeZurueck != 5 || CodeSteht != 6 || CodeSetupLaeuft != 7 {
		t.Fatal("Rückgabewerte geändert")
	}
	gesehen := map[Fehler]bool{}
	for _, f := range []Fehler{FehlerOrdner, FehlerAufsetzen, FehlerStand, FehlerBeenden, FehlerFremd, FehlerSperre, FehlerSchreiben,
		FehlerPruefsumme, FehlerTausch, FehlerAutostart, FehlerEintrag, FehlerStart, FehlerZugang, FehlerLoeschen, FehlerDialog, FehlerEingabe} {
		s := f.Error()
		if len(s) != 4 || s[:2] != "S-" || gesehen[f] {
			t.Error("Code nicht kurz oder doppelt", s)
		}
		gesehen[f] = true
	}
}

func TestVersionsvergleich(t *testing.T) {
	for _, f := range []struct {
		a, b string
		r    int
		ok   bool
	}{
		{"1.2.0", "1.2.0", 0, true}, {"1.10.0", "1.9.9", 1, true}, {"1.1.0", "1.2.0", -1, true}, {"v1.2", "1.2.0", 0, true},
		{"1.3.0-rc1", "1.2.0", 1, true}, {"", "1.2.0", 0, false}, {"neu", "1.2.0", 0, false}, {"1..2", "1.2.0", 0, false},
	} {
		r, ok := vergleiche(f.a, f.b)
		if ok != f.ok || (ok && r != f.r) {
			t.Errorf("vergleiche(%q, %q) = %d %t, soll %d %t", f.a, f.b, r, ok, f.r, f.ok)
		}
	}
}
