//go:build !windows

package platform

import "time"

// InputAge gibt es nur unter Windows; sonst ist die Geste nie scharf.
func InputAge() (time.Duration, error) { return 0, errInputAge }
