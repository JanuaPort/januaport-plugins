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

// Namen der Signale, mit denen „desktop-runner beenden“ (Setup, Paket B) die Programme desselben Windows-Kontos in
// dieser Sitzung anspricht. Keines trägt Daten.
func LaeuferBeendenName(sid string) string { return `Local\JanuaPort-Laeufer-Beenden-` + sid }
func SkriptLaeuftName(sid string) string   { return `Local\JanuaPort-Laeufer-Skript-laeuft-` + sid }
func BeendenName(sid string) string        { return `Local\JanuaPort-Bedienfeld-Beenden-` + sid }

// ZeigenName ist der Name des Ereignisses „zeigen“ in der Sitzung des Benutzers (wie InstanceName). Es trägt keine
// Daten (Ilka F2).
func ZeigenName(sid string) string {
	if sid == "" {
		return `Local\JanuaPort-Bedienfeld-Zeigen`
	}
	return `Local\JanuaPort-Bedienfeld-Zeigen-` + sid
}
