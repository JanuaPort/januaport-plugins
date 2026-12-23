package platform

import (
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// EnvSchutz setzt die Rechte der fertigen Umgebung envs/<key> (#1780): Die Person liest, führt aus und löscht, schreibt
// und legt aber nichts an. DELETE bleibt, damit auch eine ältere Fassung die Umgebung räumen kann; Löschen legt die
// Umgebung still (Siegel), tauscht aber nichts aus. WRITE_DAC steht mit in der Eintragung, damit der Läufer die Rechte
// auch dann lösen kann, wenn ihm die Dateien nicht gehören (Start aus erhöhter Konsole: Eigentümer ist dann die
// Administratorgruppe). Grenze: Ein Skript derselben Person kann die Rechte ebenso lösen, und der Ordner envs darüber
// bleibt beschreibbar.
type EnvSchutz struct{}

// Setzen nimmt nur einen echten Baum aus Ordnern und Dateien: Rechte vererben sich nach unten und dürfen dabei nie
// über einen Verweis hinausreichen.
func (EnvSchutz) Setzen(dir string) error {
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return winError("EnvWalk", err)
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return winError("EnvReparsePoint", nil)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return setzeEnvRechte(dir, "FRFXWDSD")
}

// Aufheben stellt den Vollzugriff der Person wieder her.
func (EnvSchutz) Aufheben(dir string) error { return setzeEnvRechte(dir, "FA") }

// setzeEnvRechte schreibt genau eine geschützte, vererbte Eintragung der Person auf den Ordner dir.
func setzeEnvRechte(dir, rechte string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return winError("EnvLstat", err)
	}
	if info.Mode().Type() != fs.ModeDir {
		return winError("EnvNotDirectory", nil)
	}
	sid, err := userSID()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;" + rechte + ";;;" + sid.String() + ")")
	if err != nil {
		return winError("ConvertStringSecurityDescriptor", err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return winError("GetSecurityDescriptorDacl", err)
	}
	if err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return winError("SetNamedSecurityInfo", err)
	}
	return nil
}
