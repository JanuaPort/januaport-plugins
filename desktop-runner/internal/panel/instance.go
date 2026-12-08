package panel

// Einzelinstanz des Bedienfelds (JanuaPort/januaport#1653): Ein zweites Bedienfeld desselben Benutzers beendet sich sofort
// und still. Es holt kein Fenster nach vorn, zeigt keine Sprechblase und fragt das erste nicht; der Grund steht in
// Invariante 16 (Fokuswächter) und Invariante 19 (Hinweis nur an einer Stelle). Dieses Paket urteilt nur, die Sperre selbst
// (ein benanntes Mutex der Sitzung) liegt in cmd/bedienfeld.

// errorAlreadyExists ist ERROR_ALREADY_EXISTS (183): CreateMutex liefert dann ein Handle auf das schon vorhandene Mutex.
const errorAlreadyExists = 183

// InstanceName ist der Name des Mutex in der Sitzung des Benutzers (`Local\`, damit kein anderes Konto einer anderen Sitzung
// kollidiert). Mit der SID des Benutzers, damit ein zweites Konto in derselben Sitzung (runas) sein eigenes Bedienfeld behält.
// Ist die SID nicht lesbar, gilt eine Sperre je Sitzung statt gar keiner.
func InstanceName(sid string) string {
	if sid == "" {
		return `Local\JanuaPort-Bedienfeld`
	}
	return `Local\JanuaPort-Bedienfeld-` + sid
}

// Duplicate sagt, ob es schon ein Bedienfeld gibt. Nur ein eindeutiges „gibt es schon“ (Handle erhalten, Fehler 183) beendet
// den Prozess. Jeder andere Ausgang lässt das Bedienfeld laufen, auch ein verweigerter Zugriff auf einen von einem fremden
// Konto belegten Namen: Das Bedienfeld ist die Bedienfläche für Pause und Anhalten, ein doppeltes Symbol ist besser als keines.
func Duplicate(created bool, lastError uint32) bool {
	return created && lastError == errorAlreadyExists
}
