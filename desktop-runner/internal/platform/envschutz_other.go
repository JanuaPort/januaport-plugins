//go:build !windows

package platform

// EnvSchutz gibt es nur unter Windows (#1780); der Linux-Server führt Skripte in Containern aus.
type EnvSchutz struct{}

func (EnvSchutz) Setzen(string) error   { return errPlatform }
func (EnvSchutz) Aufheben(string) error { return errPlatform }
