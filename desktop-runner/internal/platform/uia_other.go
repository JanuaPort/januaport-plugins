//go:build !windows

package platform

import (
	"context"
	"errors"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/oberflaeche"
)

// LiesFenster gibt es nur unter Windows (UI Automation, #1919).
func LiesFenster(context.Context, uint64) (oberflaeche.Lesung, error) {
	return oberflaeche.Lesung{}, errors.New("unsupported")
}
