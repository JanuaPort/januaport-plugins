package setupwin

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// stufeHoch ist die Integritätsstufe „hoch“ (S-1-16-12288).
const stufeHoch = 0x3000

// Erhoeht: erhöhtes Token, wirksame Gruppe der Administratoren oder Integritätsstufe ab „hoch“. So zählt auch ein
// Konto mit abgeschalteter Benutzerkontensteuerung.
func Erhoeht() (bool, error) {
	t := windows.GetCurrentProcessToken()
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false, err
	}
	admin, err := windows.Token(0).IsMember(admins)
	if err != nil {
		return false, err
	}
	stufe, err := integritaet(t)
	if err != nil {
		return false, err
	}
	return erhoeht(t.IsElevated(), admin, stufe), nil
}

func erhoeht(elevation, admin bool, stufe uint32) bool {
	return elevation || admin || stufe >= stufeHoch
}

func integritaet(t windows.Token) (uint32, error) {
	var n uint32
	_ = windows.GetTokenInformation(t, windows.TokenIntegrityLevel, nil, 0, &n)
	if n == 0 {
		return 0, errors.New("Integritätsstufe nicht lesbar")
	}
	buf := make([]byte, n)
	if err := windows.GetTokenInformation(t, windows.TokenIntegrityLevel, &buf[0], n, &n); err != nil {
		return 0, err
	}
	sid := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0])).Label.Sid
	return sid.SubAuthority(uint32(sid.SubAuthorityCount()) - 1), nil
}

// webview2Schluessel: Die Version der Laufzeit steht unter „pv“, maschinenweit oder je Konto. Der Lader der
// Komponente wird bewusst nicht benutzt; er setzt Umgebungsvariablen, die ein gestartetes Kind erbte.
const webview2Schluessel = `\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`

// WebView2Vorhanden meldet, ob die Microsoft-Komponente für die Fenster da ist.
func WebView2Vorhanden() bool {
	for _, o := range []struct {
		wurzel registry.Key
		pfad   string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node` + webview2Schluessel},
		{registry.LOCAL_MACHINE, `SOFTWARE` + webview2Schluessel},
		{registry.CURRENT_USER, `Software` + webview2Schluessel},
	} {
		k, err := registry.OpenKey(o.wurzel, o.pfad, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("pv")
		k.Close()
		if err == nil && webview2Fassung(v) {
			return true
		}
	}
	return false
}

func webview2Fassung(v string) bool { return v != "" && v != "0.0.0.0" }
