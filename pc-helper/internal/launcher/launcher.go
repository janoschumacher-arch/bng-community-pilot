// Package launcher starts the explicitly configured online wrapper or lobby
// starter. It deliberately does not watch processes: before calling Start, the
// controller must check that worms2.exe is not already running.
package launcher

import "context"

// Launcher is the controller-facing seam. Tests can substitute a fake without
// starting a process. Start returns after the operating system has accepted the
// new process. On success the returned channel closes when that wrapper exits,
// including a non-zero exit. A separate game process may still be running.
type Launcher interface {
	Start(ctx context.Context) (<-chan struct{}, error)
}
