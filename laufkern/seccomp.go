package laufkern

import _ "embed"

//go:embed jnpt-sandbox-seccomp.json
var jnpt string

// JNPT liefert das eingebettete Seccomp-Profil des Skript-Läufers.
func JNPT() string { return jnpt }
