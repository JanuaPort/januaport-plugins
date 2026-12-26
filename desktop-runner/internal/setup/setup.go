// Package setup beschreibt Installieren, Aktualisieren und Entfernen des Läufers als Ablauf
// (JanuaPort/januaport#2136, Paket B). Reine Fachlogik: Dateien, Prozesse, Autostart, Eintrag, Zustand, Dialoge und
// Uhr kommen über Nähte (naehte.go); das Paket kennt weder Windows noch die Pakete des Läufers.
package setup

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"time"
)

// Modus ist die Aufrufart.
type Modus int

const (
	Sichtbar               Modus = iota + 1 // installieren oder aktualisieren mit Dialogen
	Still                                   // ohne Dialoge, für die IT
	Entfernen                               // mit Dialogen
	EntfernenStill                          // behält die Kopplung
	EntfernenStillKopplung                  // entfernt auch die Kopplung
)

// Rückgabewerte, für die IT fest.
const (
	CodeFertig        = 0
	CodeSkriptLaeuft  = 2 // ein Skript läuft, es wurde nicht länger gewartet
	CodeNeuereVersion = 3
	CodeErhoeht       = 4
	CodeZurueck       = 5 // fehlgeschlagen, der alte Stand ist wiederhergestellt
	CodeSteht         = 6 // fehlgeschlagen, der alte Stand läuft nicht
	CodeSetupLaeuft   = 7 // ein anderes Setup dieses Kontos läuft; nichts geändert
)

// Fehler ist ein kurzer fester Code für die IT, ohne Pfade und ohne fremden Text.
type Fehler string

func (f Fehler) Error() string { return string(f) }

const (
	FehlerOrdner     Fehler = "S-01" // Ziel, .neu, .alt oder Profil ist kein echter Ordner
	FehlerAufsetzen  Fehler = "S-02" // Reste eines früheren Laufs
	FehlerStand      Fehler = "S-03" // vorhandener Stand nicht lesbar
	FehlerBeenden    Fehler = "S-04" // Läufer oder Bedienfeld endet nicht
	FehlerFremd      Fehler = "S-05" // alter Läufer in anderem Konto oder anderer Sitzung
	FehlerSperre     Fehler = "S-06"
	FehlerSchreiben  Fehler = "S-07"
	FehlerPruefsumme Fehler = "S-08"
	FehlerTausch     Fehler = "S-09"
	FehlerAutostart  Fehler = "S-10"
	FehlerEintrag    Fehler = "S-11"
	FehlerStart      Fehler = "S-12"
	FehlerZugang     Fehler = "S-13" // ein Zugang ist noch gespeichert
	FehlerLoeschen   Fehler = "S-14"
	FehlerDialog     Fehler = "S-15"
	FehlerEingabe    Fehler = "S-16"
)

// Ergebnis eines Laufs; Fehler ist leer, wenn nichts schiefging.
type Ergebnis struct {
	Code   int
	Fehler Fehler
}

// Dateinamen im Programmordner und die Argumente der Starts.
const (
	LaeuferExe    = "desktop-runner.exe"
	BedienfeldExe = "jnpt-bedienfeld.exe"
	SetupExe      = "JanuaPort-Setup.exe" // Kopie des Setups für „Installierte Apps“

	ArgumentEntfernen = "entfernen"
	argumentRun       = "run"
	argumentZeigen    = "zeigen"

	endungNeu = ".neu"
	endungAlt = ".alt"
)

// Programm ist eine EXE mit ihrer fest eingebauten SHA-256 (hex).
type Programm struct {
	Inhalt []byte
	SHA256 string
}

// Nutzlast: die zwei EXE und die Kopie des Setups.
type Nutzlast struct {
	Laeufer, Bedienfeld Programm
	Setup               []byte
}

// Eingabe eines Laufs.
type Eingabe struct {
	Modus    Modus
	Version  string
	Nutzlast Nutzlast
	Erhoeht  bool
	WebView2 bool
}

// Pfade der Installation, absolut.
type Pfade struct {
	Ziel    string // Programmordner; .neu und .alt liegen daneben
	Fenster string // Profilordner der Fenster
}

// Setup verbindet den Ablauf mit seinen Nähten. Alle Felder sind Pflicht.
type Setup struct {
	Pfade Pfade
	// Arbeitsordner ist das Arbeitsverzeichnis jedes Starts: der Systemordner, nie der Programmordner. Ein
	// Arbeitsverzeichnis sperrt seinen Ordner gegen Umbenennen und Löschen.
	Arbeitsordner string
	Frist         time.Duration // so lange wartet ein stiller Lauf höchstens auf ein laufendes Skript

	Dateien   Dateien
	Baum      Baum
	Prozesse  Prozesse
	Laeufer   Laeufer
	Autostart Autostart
	Eintrag   AppEintrag
	Zustand   Zustand
	Herkunft  Herkunft
	Dialoge   Dialoge
	Uhr       Uhr
	Einzeln   Einzeln
}

// Run führt genau einen Lauf aus.
func (s *Setup) Run(e Eingabe) Ergebnis {
	sichtbar := e.Modus == Sichtbar || e.Modus == Entfernen
	switch {
	case e.Modus < Sichtbar || e.Modus > EntfernenStillKopplung,
		!filepath.IsAbs(s.Pfade.Ziel), !filepath.IsAbs(s.Pfade.Fenster), !filepath.IsAbs(s.Arbeitsordner):
		return Ergebnis{CodeZurueck, FehlerEingabe}
	case e.Erhoeht:
		if sichtbar {
			// Ob der Dialog erscheint oder nicht: Es wird nichts geändert.
			_, _ = s.Dialoge.Fragen(dialogErhoeht())
		}
		return Ergebnis{Code: CodeErhoeht}
	}
	frei, ok := s.Einzeln.Belegen()
	if !ok {
		if sichtbar {
			_, _ = s.Dialoge.Fragen(dialogSetupLaeuft())
		}
		return Ergebnis{Code: CodeSetupLaeuft}
	}
	defer frei()
	s = s.mitAufgeloestemZiel()
	l := &lauf{s: s, e: e, sichtbar: sichtbar}
	if e.Modus == Sichtbar || e.Modus == Still {
		return l.installieren()
	}
	return l.entfernen()
}

func (n Nutzlast) vollstaendig() bool {
	ganz := func(p Programm) bool { return len(p.Inhalt) > 0 && len(p.SHA256) == 2*sha256.Size }
	return ganz(n.Laeufer) && ganz(n.Bedienfeld) && len(n.Setup) > 0
}

// dateien sind die Inhalte des Programmordners mit ihrer Prüfsumme.
func (n Nutzlast) dateien() []struct {
	name string
	Programm
} {
	setup := sha256.Sum256(n.Setup)
	return []struct {
		name string
		Programm
	}{
		{LaeuferExe, n.Laeufer},
		{BedienfeldExe, n.Bedienfeld},
		{SetupExe, Programm{n.Setup, hex.EncodeToString(setup[:])}},
	}
}
