package setup

// entfernen: fragen, beenden, sperren, Autostart, Kopplung, Ordner, Eintrag zuletzt.
func (l *lauf) entfernen() Ergebnis {
	if l.lesen() != nil {
		return l.entfernenScheitert(FehlerStand, true)
	}
	if !l.s.ordnerPruefen(l.ziel(), l.neu(), l.alt(), l.s.Pfade.Fenster) {
		return l.entfernenScheitert(FehlerOrdner, true)
	}
	rechner, err := l.s.Zustand.Rechner()
	if err != nil {
		return l.entfernenScheitert(FehlerStand, true)
	}
	offen := l.s.Zustand.Offen()
	kopplung := l.e.Modus == EntfernenStillKopplung
	if l.sichtbar {
		d := dialogEntfernenRoboter(offen)
		if rechner == Persoenlich {
			d = dialogEntfernenPC(offen)
		}
		antwort, err := l.s.Dialoge.Fragen(d)
		if err != nil {
			return Ergebnis{CodeZurueck, FehlerDialog}
		}
		if antwort.Knopf != 0 {
			return Ergebnis{Code: CodeFertig}
		}
		kopplung = antwort.Haekchen
	}
	// Persönliche Daten gehen immer mit, eine Kopplung nur auf Wunsch.
	widerrufen := rechner == Persoenlich || kopplung

	h, f := l.s.anhalten(l.autostart.Laeufer, &warten{d: l.s.Dialoge, dialog: dialogEntfernenWartet(), still: !l.sichtbar})
	switch h {
	case abgebrochen:
		l.weiterlaufen()
		return Ergebnis{Code: CodeSkriptLaeuft}
	case gescheitert:
		return l.entfernenScheitert(f, l.zurueckZumStand(nil))
	}
	frei, err := l.s.Laeufer.Sperren()
	if err != nil {
		return l.entfernenScheitert(FehlerSperre, l.zurueckZumStand(nil))
	}

	// Kamen seit der Zustimmung Ergebnisse dazu? Der Läufer steht jetzt, mehr werden es nicht.
	if l.sichtbar && widerrufen && offen == OffenNein {
		if jetzt := l.s.Zustand.Offen(); jetzt != OffenNein {
			antwort, err := l.s.Dialoge.Fragen(dialogSpaet(jetzt))
			if err != nil || antwort.Knopf != 0 {
				frei()
				l.weiterlaufen()
				if err != nil {
					return Ergebnis{CodeZurueck, FehlerDialog}
				}
				return Ergebnis{Code: CodeFertig}
			}
		}
	}

	f, z, geloescht := l.abbauen(widerrufen)
	frei()
	switch {
	case f == "":
		l.melden(dialogEntfernt(!widerrufen))
		return Ergebnis{Code: CodeFertig}
	case geloescht:
		return l.entfernenScheitert(f, false)
	}
	return l.entfernenScheitert(f, l.zurueckZumStand(z))
}

// abbauen löscht unter der Sperre. Solange geloescht falsch ist, stellt z den alten Stand wieder her. Nach einem Fehler
// bleibt der Eintrag, damit ein neuer Versuch möglich ist.
func (l *lauf) abbauen(widerrufen bool) (f Fehler, z rueckweg, geloescht bool) {
	autostartZurueck, err := l.s.Autostart.Schnappschuss()
	if err != nil {
		return FehlerAutostart, nil, false
	}
	z.merke(autostartZurueck)
	if l.s.Autostart.Entfernen() != nil || l.s.Autostart.AlteVerknuepfungEntfernen() != nil {
		return FehlerAutostart, z, false
	}
	if widerrufen {
		err := l.s.Zustand.Widerrufen()
		da, pruefung := l.s.Zustand.ZugangGespeichert()
		switch {
		case da || pruefung != nil:
			return FehlerZugang, nil, true
		case err != nil:
			return FehlerLoeschen, nil, true
		}
	}
	for _, p := range []string{l.s.Pfade.Fenster, l.neu(), l.alt(), l.ziel()} {
		if l.s.Baum.Loeschen(p) != nil {
			return FehlerLoeschen, nil, true
		}
	}
	if l.s.Eintrag.Entfernen() != nil {
		return FehlerEintrag, nil, true
	}
	return "", nil, true
}

// zurueckZumStand nimmt zurück und startet, was lief; wahr, wenn alles wie vorher ist.
func (l *lauf) zurueckZumStand(z rueckweg) bool {
	ganz := z.zurueck()
	laeuft := l.weiterlaufen()
	return ganz && (laeuft || !l.liefLaeufer)
}

func (l *lauf) entfernenScheitert(f Fehler, wieVorher bool) Ergebnis {
	d := dialogEntfernenFehler(string(f))
	if f == FehlerZugang {
		d = dialogZugang(string(f))
	}
	l.melden(d)
	if wieVorher {
		return Ergebnis{CodeZurueck, f}
	}
	return Ergebnis{CodeSteht, f}
}
