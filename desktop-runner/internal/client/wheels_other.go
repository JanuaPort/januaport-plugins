//go:build !linux

package client

import "context"

func (*DockerExecutor) prepareWheels(_ context.Context, _ Cipher, files map[string][]byte) (wheelMount, func(), error) {
	if len(files) != 0 {
		return wheelMount{}, nil, ErrManifest
	}
	return wheelMount{}, func() {}, nil
}

func (*DockerExecutor) libsMountOK() bool { return false }
