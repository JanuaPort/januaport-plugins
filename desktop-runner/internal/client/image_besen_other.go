//go:build !linux

package client

import (
	"context"
	"time"
)

func (*Engine) sweepImages(context.Context, Manifest, time.Time) {}
