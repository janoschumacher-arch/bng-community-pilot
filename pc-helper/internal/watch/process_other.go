//go:build !windows

package watch

import "context"

type unsupportedLister struct{}

// NewProcessLister cannot query game processes on this system.
func NewProcessLister() ProcessLister { return unsupportedLister{} }

func (unsupportedLister) Running(context.Context) ([]Process, error) {
	return nil, ErrUnsupported
}
