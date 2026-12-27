package platform

import (
	"errors"
	"io/fs"
)

// LockDatei ist die Sperrdatei der Instanz im Wurzelordner des Läufers. Das Löschen der Personendaten behält sie
// (#2136), sonst könnte ein zweiter Läufer starten.
const LockDatei = "instance.lock"

// Die Vorgabe der IT für die Adresse der Anlage (#2136, A12b): Gruppenrichtlinie, Wert „Anlage“ (REG_SZ) unter
// SOFTWARE\Policies\JanuaPort\Desktop, zuerst der Rechner, dann der Benutzer. Beide Zweige ändern nur Administratoren.
const (
	vorgabePfad = `SOFTWARE\Policies\JanuaPort\Desktop`
	vorgabeWert = "Anlage"
)

var errVorgabe = errors.New("vorgabe")

// waehleVorgabe nimmt die erste vorhandene Angabe; ist sie leer oder unlesbar, gilt das als gesetzt und kaputt.
func waehleVorgabe(quellen ...func() (string, error)) (string, error) {
	for _, lese := range quellen {
		v, err := lese()
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil || v == "":
			return "", errVorgabe
		}
		return v, nil
	}
	return "", nil
}
