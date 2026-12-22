package platform

import (
	"context"
	"errors"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/oberflaeche"
)

// LiesFenster liest genau das übergebene Fenster (#1919). Noch ohne UI Automation.
func LiesFenster(context.Context, uint64) (oberflaeche.Lesung, error) {
	return oberflaeche.Lesung{}, errors.New("fenster_nicht_lesbar")
}
