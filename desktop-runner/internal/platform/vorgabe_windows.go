//go:build windows

package platform

import "golang.org/x/sys/windows/registry"

// AnlagenVorgabe liest die Vorgabe der IT, "" ohne Vorgabe.
func AnlagenVorgabe() (string, error) {
	return waehleVorgabe(ausRegistry(registry.LOCAL_MACHINE), ausRegistry(registry.CURRENT_USER))
}

func ausRegistry(zweig registry.Key) func() (string, error) {
	return func() (string, error) {
		k, err := registry.OpenKey(zweig, vorgabePfad, registry.QUERY_VALUE)
		if err != nil {
			return "", err // registry.ErrNotExist erfüllt fs.ErrNotExist
		}
		defer k.Close()
		v, typ, err := k.GetStringValue(vorgabeWert)
		if err == nil && typ != registry.SZ {
			err = errVorgabe
		}
		return v, err
	}
}
