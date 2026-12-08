package client

import (
	"bytes"
	"fmt"
	"path"
)

// AppBilderHeader sagt dem Kern, dass dieser Läufer PNG und JPEG im PC-App-Paket annimmt (#1723, #1726). Nur mit ihm darf
// der Kern eine PC-App mit Bildern ausliefern; Läufer bis 0.6.x senden ihn nie und wiesen ein solches Paket als
// refused/hash ab (MIME-Liste der apphost-Kopie).
const AppBilderHeader = "X-Jnpt-Desktop-App-Bilder"

// maxAppBildBytes ist die Grenze je Bild, gleich appmanifest.MaxImageBytes im Kern. Die Paketgrenze (4 MiB) gilt weiter.
const maxAppBildBytes = 512 << 10

// appBildSignaturen: Endung (genau so geschrieben) → Pflichtanfang des Inhalts. Erkannt wird wie im Kern
// (appmanifest.ImageType) allein am Inhalt; die Endung muss dazu passen, sonst ist das Paket abgewiesen.
var appBildSignaturen = map[string][]byte{
	".png":  []byte("\x89PNG\r\n\x1a\n"),
	".jpg":  []byte("\xff\xd8\xff"),
	".jpeg": []byte("\xff\xd8\xff"),
}

// appBild meldet, ob file eine Bildendung trägt; dann muss der Inhalt zur Endung passen und darf höchstens
// maxAppBildBytes groß sein. Bilder sind keine aktive Markup und bekommen keine CSP; die WebView lädt sie nur über
// img-src 'self' (fenster.CSP) und navigiert nie dorthin (NavigationAllowed: nur .html).
func appBild(file string, content []byte) (bool, error) {
	sig, ok := appBildSignaturen[path.Ext(file)]
	if !ok {
		return false, nil
	}
	if len(content) > maxAppBildBytes {
		return true, fmt.Errorf("%s: bytes", file)
	}
	if !bytes.HasPrefix(content, sig) {
		return true, fmt.Errorf("%s: mime", file)
	}
	return true, nil
}
