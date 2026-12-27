package setup

import "time"

// Art eines Pfads. Verweise (auch Junctions) sind nie ein Ordner und nie eine Datei.
type Art int

const (
	Fehlt Art = iota
	Ordner
	Datei
	Anderes
)

// Dateien im Programmordner. OSDateien erfüllt die Naht.
type Dateien interface {
	Art(pfad string) (Art, error)
	OrdnerAnlegen(pfad string) error            // neuer Ordner; ein vorhandener ist ein Fehler
	Schreiben(pfad string, inhalt []byte) error // neue Datei; eine vorhandene ist ein Fehler
	Hash(pfad string) (string, error)           // SHA-256, hex
	Umbenennen(von, nach string) error          // nie auf etwas Vorhandenes
	Aufloesen(pfad string) (string, error)      // der Name, den Windows am Prozess meldet: lang, ohne Verweise
	Loeschen(pfad string) error                 // eine Datei; eine fehlende ist kein Fehler
}

// Baum löscht einen Ordner samt Inhalt, ohne je einem Verweis zu folgen; ein fehlender Ordner ist kein Fehler. Läuft
// die Setup-Kopie selbst aus dem Baum, lagert der Adapter sie vorher aus.
type Baum interface {
	Loeschen(pfad string) error
}

// Befund an einem geöffneten Prozess.
type Befund struct {
	Beendet      bool
	SelbesKonto  bool
	SelbeSitzung bool
	Pfad         string
	Kinder       bool // mindestens ein Kindprozess
}

// Prozess ist ein geöffnetes Prozessobjekt: Geprüft und beendet wird dasselbe, nie eine Nummer.
type Prozess interface {
	Pruefen() (Befund, error)
	Beenden() error // mit Code 0; kehrt erst zurück, wenn der Prozess weg ist; ein schon beendeter ist kein Fehler
	Schliessen()
}

// Prozesse öffnet alle Prozesse mit diesem Dateinamen. Einer aus der eigenen Sitzung, der sich nicht öffnen lässt, ist
// ein Fehler; aus anderen Sitzungen darf er fehlen.
type Prozesse interface {
	Offen(name string) ([]Prozess, error)
}

// BeendenBefund ist die Antwort auf „beenden“. Der Fehler daneben ist nur ein Hinweis.
type BeendenBefund struct {
	SkriptLaeuft  bool // nichts wurde beendet
	EreignisFehlt bool // wahr nur, wenn in dieser Sitzung kein Läufer auf „beenden“ hört; erlaubt den Altweg
}

// Start eines Programms. Ordner ist das Arbeitsverzeichnis (Setup.Arbeitsordner, der Systemordner).
type Start struct {
	Exe          string
	Argumente    []string
	Ordner       string
	UeberAufgabe bool
}

// Laeufer steuert die laufenden Programme. Beenden bittet den Läufer dieses Kontos in dieser Sitzung und wartet auf
// sein Ende; ein Fehler heißt: er endet nicht oder ein Läufer ohne das Ereignis hält die Sperre.
type Laeufer interface {
	Beenden() (BeendenBefund, error)
	BedienfeldBeenden(exe string) error // dieses Konto, diese EXE; läuft keines, ist das kein Fehler
	Sperren() (frei func(), err error)  // die Instanzsperre des Läufers
	Starten(Start) error
}

// AutostartStand ist die vorhandene Installation aus Aufgabe oder Run-Eintrag; ohne ist Laeufer leer.
type AutostartStand struct {
	Laeufer      string
	UeberAufgabe bool
}

// Autostart umfasst die Anmeldewege beider Programme und die Einträge im Startmenü.
type Autostart interface {
	Lesen() (AutostartStand, error)
	Schnappschuss() (zurueck func() error, err error)
	Eintragen(laeufer, bedienfeld string) (runRueckfall bool, err error)
	AlteVerknuepfungEntfernen() error // „JanuaPort Bedienfeld“
	Entfernen() error
}

// Eintrag unter „Installierte Apps“. Entfernen ist der Aufruf zum Deinstallieren: Programm und Argumente.
type Eintrag struct {
	Version   string
	Ordner    string
	Entfernen []string
}

// AppEintrag liest und schreibt den Eintrag unter „Installierte Apps“.
type AppEintrag interface {
	Lesen() (Eintrag, bool, error)
	Schnappschuss() (zurueck func() error, err error)
	Schreiben(Eintrag) error
	Entfernen() error
}

// Rechner unterscheidet die zwei Betriebsarten. Der Nullwert ist der vorsichtige: Eine Kopplung bleibt im Zweifel.
type Rechner int

const (
	Roboter Rechner = iota // gekoppelt
	Persoenlich
)

// Offen: liegen noch nicht übertragene Ergebnisse auf dem Rechner?
type Offen int

const (
	OffenNein Offen = iota
	OffenJa
	OffenUnbekannt
)

// Zustand ist die Kopplung beziehungsweise sind die persönlichen Daten. Ein beschädigter Zustand darf das Entfernen
// nicht verhindern: Eine unlesbare Zugangsdatei zählt als Roboter, eine fehlende als persönlich, und Widerrufen löscht,
// ohne etwas zu entschlüsseln.
type Zustand interface {
	Rechner() (Rechner, error)
	Offen() Offen
	Widerrufen() error // löscht den ganzen Zustand (State.Revoke)
	ZugangGespeichert() (bool, error)
}

// Herkunft prüft alte Programme, bevor sie gelöscht werden.
type Herkunft interface {
	UnsereSignatur(datei string) (bool, error) // gültig und auf unsere Firma ausgestellt
	LokalesLaufwerk(pfad string) (bool, error) // nach Auflösen von Verweisen, ohne auf einem Netzlaufwerk zu lesen
}

// Dialog: Kopf ist die Überschrift, Text steht kleiner darunter. In der Titelleiste steht Titel.
type Dialog struct {
	Kopf      string
	Text      string
	Knoepfe   []string
	Vorbelegt int
	Haekchen  *Haekchen
}

// Haekchen im Dialog; Hinweis steht direkt darunter.
type Haekchen struct {
	Text    string
	Gesetzt bool
	Hinweis string
}

// Antwort: der gedrückte Knopf, -1 bei Esc oder Kreuz.
type Antwort struct {
	Knopf    int
	Haekchen bool
}

// Warteanzeige ist ein Dialog, während dessen das Setup wartet. Knopf, Esc und Kreuz melden Abgebrochen.
type Warteanzeige interface {
	Abgebrochen() bool
	Schliessen()
}

// Dialoge zeigt die Fenster; im stillen Lauf wird keine Methode gerufen.
type Dialoge interface {
	Fragen(Dialog) (Antwort, error)
	Warten(Dialog) Warteanzeige
	Fortschritt(Dialog) (schliessen func()) // darf erst nach etwa zwei Sekunden erscheinen
}

// Einzeln lässt je Windows-Konto nur ein Setup zugleich arbeiten; ok ist falsch, wenn schon eines läuft.
type Einzeln interface {
	Belegen() (frei func(), ok bool)
}

// Uhr für Fristen.
type Uhr interface {
	Jetzt() time.Time
	Schlafen(time.Duration)
}
