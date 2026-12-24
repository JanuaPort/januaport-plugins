//go:build !windows

package platform

// AnlagenVorgabe: Außerhalb von Windows gibt es keine PC-Anmeldung.
func AnlagenVorgabe() (string, error) { return "", nil }
