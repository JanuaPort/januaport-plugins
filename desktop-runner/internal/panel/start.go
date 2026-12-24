package panel

// ZeigenArgument ist das eine Argument, mit dem der Startmenü-Eintrag das Bedienfeld aufruft (#2136, Ilka F1). Der
// Autostart ruft ohne Argument; so ist der stille Start der Vorgabefall.
const ZeigenArgument = "zeigen"

// StartArt liest die Argumente des Bedienfelds. Alles außer keinem Argument und genau ZeigenArgument ist ungültig und
// beendet den Start still.
func StartArt(args []string) (zeigen, gueltig bool) {
	switch {
	case len(args) == 0:
		return false, true
	case len(args) == 1 && args[0] == ZeigenArgument:
		return true, true
	}
	return false, false
}

// ZeigenName ist der Name des Ereignisses „zeigen“ in der Sitzung des Benutzers (wie InstanceName). Es trägt keine
// Daten (Ilka F2).
func ZeigenName(sid string) string {
	if sid == "" {
		return `Local\JanuaPort-Bedienfeld-Zeigen`
	}
	return `Local\JanuaPort-Bedienfeld-Zeigen-` + sid
}
