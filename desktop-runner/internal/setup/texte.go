package setup

// Alle Texte des Setups an einer Stelle. Der Wortlaut ist abgestimmt (JanuaPort/januaport#2136) und durch
// TestWortlaut festgehalten.

// Titel steht in der Titelleiste jedes Dialogs.
const Titel = "JanuaPort Setup"

// Ersatzfrage für einen Dialog, der kein Häkchen kann.
const (
	KopplungFrage     = "Auch die Kopplung entfernen?"
	KopplungEntfernen = "Kopplung entfernen"
	KopplungBehalten  = "Kopplung behalten"
)

const (
	knopfSchliessen = "Schließen"
	knopfAbbrechen  = "Abbrechen"

	textIT         = "Bitte wenden Sie sich an Ihre IT."
	textCode       = "Code für die IT: "
	textOffen      = "Auf diesem Rechner liegen noch Ergebnisse, die nicht übertragen sind."
	textUnpruefbar = "Ob alle Ergebnisse übertragen sind, ließ sich nicht prüfen."
	textFehlende   = "Fehlende gehen dabei verloren."
	textUnvoll     = "JanuaPort ließ sich nicht vollständig entfernen."
	textSkript     = "Gerade läuft ein Skript."
	textAnmelden   = " Danach melden Sie sich neu an."
)

func meldung(kopf, text string) Dialog {
	return Dialog{Kopf: kopf, Text: text, Knoepfe: []string{knopfSchliessen}}
}

func dialogNeu() Dialog {
	return Dialog{Kopf: "JanuaPort installieren?",
		Text:    "JanuaPort wird für Ihr Windows-Konto installiert. Adminrechte brauchen Sie nicht.",
		Knoepfe: []string{"Installieren", knopfAbbrechen}}
}

func dialogNeuFertig() Dialog {
	return Dialog{Kopf: "JanuaPort ist installiert.", Text: "Sie finden es im Startmenü und als Symbol im Infobereich.",
		Knoepfe: []string{"JanuaPort öffnen", knopfSchliessen}}
}

// dialogOhneFenster: wort ist „installiert“ oder „aktualisiert“.
func dialogOhneFenster(wort string) Dialog {
	return meldung("JanuaPort ist "+wort+", das Fenster fehlt noch.",
		"Auf diesem Rechner fehlt die Microsoft-Komponente WebView2. "+textIT)
}

func dialogUpdate(neu, installiert string, persoenlich bool) Dialog {
	text := "JanuaPort wird dafür kurz beendet und startet danach wieder."
	if installiert != "" {
		text = "Installiert ist Version " + installiert + ". " + text
	}
	if persoenlich {
		text += textAnmelden
	}
	return Dialog{Kopf: "JanuaPort auf Version " + neu + " aktualisieren?", Text: text,
		Knoepfe: []string{"Aktualisieren", knopfAbbrechen}}
}

func dialogUpdateWartet() Dialog {
	return Dialog{Kopf: textSkript, Text: "Das Update beginnt von selbst, sobald es fertig ist.",
		Knoepfe: []string{"Update abbrechen"}}
}

func dialogUpdateFertig(neu string) Dialog {
	return meldung("JanuaPort ist jetzt auf Version "+neu+".", "")
}

func dialogGleich(neu string, persoenlich bool) Dialog {
	text := "Sie können es neu installieren, wenn etwas nicht funktioniert."
	if persoenlich {
		text += textAnmelden
	}
	return Dialog{Kopf: "JanuaPort ist schon auf Version " + neu + ".",
		Text:    text,
		Knoepfe: []string{"Neu installieren", knopfSchliessen}}
}

func dialogNeuere(installiert, neu string) Dialog {
	return meldung("Auf diesem Rechner ist schon eine neuere Version.",
		"Installiert ist Version "+installiert+", dieses Setup enthält Version "+neu+". Es wurde nichts geändert.")
}

func dialogErhoeht() Dialog {
	return meldung("Bitte ohne Adminrechte starten.",
		"JanuaPort gehört in Ihr eigenes Windows-Konto. Öffnen Sie das Setup mit einem Doppelklick, nicht mit „Als Administrator ausführen“. Es wurde nichts geändert.")
}

func dialogFehlerNeu(code string) Dialog {
	return meldung("Die Installation hat nicht geklappt.", textIT+" "+textCode+code)
}

// dialogFehlerLaeuft: nur, wenn der alte Stand nachweislich läuft.
func dialogFehlerLaeuft(installiert, code string) Dialog {
	version := "der bisherigen Version"
	if installiert != "" {
		version = "Version " + installiert
	}
	return meldung("Das Update hat nicht geklappt.", "JanuaPort läuft weiter mit "+version+". "+textCode+code)
}

func dialogFehlerSteht(code string) Dialog {
	return meldung("Das Update hat nicht geklappt, und JanuaPort läuft gerade nicht.", textIT+" "+textCode+code)
}

// dialogFehlerOffen: JanuaPort läuft nachweislich, aber nicht alles ist beim alten Stand.
func dialogFehlerOffen(code string) Dialog {
	return meldung("Das Update ist nicht vollständig.", "JanuaPort läuft, aber bitte wenden Sie sich an Ihre IT. "+textCode+code)
}

// dialogFehlerUnklar: Ob JanuaPort läuft, ließ sich nicht prüfen; die Meldung behauptet deshalb nichts.
func dialogFehlerUnklar(code string) Dialog {
	return meldung("Das Update hat nicht geklappt.", textIT+" "+textCode+code)
}

func dialogSetupLaeuft() Dialog {
	return meldung("Das Setup läuft schon.", "Bitte schließen Sie es zuerst ab.")
}

func entfernenFrage(kopf, text string) Dialog {
	return Dialog{Kopf: kopf, Text: text, Knoepfe: []string{"Entfernen", knopfAbbrechen}, Vorbelegt: 1}
}

func dialogEntfernenPC(offen Offen) Dialog {
	text := "Ihre Anmeldung und Ihre Auswahl „Automatisch ausführen“ werden auf diesem Rechner gelöscht."
	switch offen {
	case OffenJa:
		text += " " + textOffen + " Sie gehen dabei verloren."
	case OffenUnbekannt:
		text += " " + textUnpruefbar + " " + textFehlende
	}
	return entfernenFrage("JanuaPort entfernen?", text)
}

func dialogEntfernenRoboter(offen Offen) Dialog {
	d := entfernenFrage("JanuaPort von diesem Roboter-Rechner entfernen?",
		"Danach laufen hier keine Skripte mehr. Ihre IT muss das Gerät zusätzlich in der Verwaltung widerrufen.")
	d.Haekchen = &Haekchen{Text: "Auch die Kopplung entfernen", Gesetzt: true}
	switch offen {
	case OffenJa:
		d.Haekchen.Hinweis = textOffen + " Mit der Kopplung gehen sie verloren."
	case OffenUnbekannt:
		d.Haekchen.Hinweis = textUnpruefbar + " " + textFehlende
	}
	return d
}

func dialogEntfernenWartet() Dialog {
	return Dialog{Kopf: textSkript, Text: "JanuaPort wird entfernt, sobald es fertig ist.",
		Knoepfe: []string{"Entfernen abbrechen"}}
}

// dialogSpaet: Ergebnisse kamen erst nach der Zustimmung dazu.
func dialogSpaet(offen Offen) Dialog {
	d := Dialog{Kopf: "Noch nicht alle Ergebnisse sind übertragen.",
		Text:    "Wenn Sie JanuaPort jetzt entfernen, gehen sie verloren.",
		Knoepfe: []string{"Trotzdem entfernen", knopfAbbrechen}, Vorbelegt: 1}
	if offen == OffenUnbekannt {
		d.Kopf, d.Text = textUnpruefbar, textFehlende
	}
	return d
}

func dialogEntfernt(kopplungBleibt bool) Dialog {
	if kopplungBleibt {
		return meldung("JanuaPort ist entfernt.", "Die Kopplung ist auf diesem Rechner noch gespeichert.")
	}
	return meldung("JanuaPort ist entfernt.", "")
}

func dialogEntfernenFehler(code string) Dialog {
	return meldung(textUnvoll, textIT+" "+textCode+code)
}

func dialogZugang(code string) Dialog {
	return meldung(textUnvoll,
		"Auf diesem Rechner ist noch ein Zugang gespeichert. Bitte wenden Sie sich an Ihre IT, damit sie ihn widerruft. "+textCode+code)
}

func dialogFortschritt() Dialog { return Dialog{Kopf: "JanuaPort wird installiert …"} }
