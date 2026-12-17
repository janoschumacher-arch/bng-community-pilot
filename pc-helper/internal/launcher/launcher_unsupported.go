//go:build !windows

package launcher

import (
	"context"
	"errors"
)

type unsupportedLauncher struct{}

// New returns the unsupported-platform implementation.
func New(path string) Launcher {
	return unsupportedLauncher{}
}

func (unsupportedLauncher) Start(context.Context) (<-chan struct{}, error) {
	return nil, errors.New("Spielstart wird nur unter Windows unterstützt")
}
