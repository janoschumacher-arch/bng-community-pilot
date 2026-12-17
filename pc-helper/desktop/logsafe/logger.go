// Package logsafe prevents Wails internals from writing untrusted IPC messages.
package logsafe

import (
	"io"

	"github.com/wailsapp/wails/v2/pkg/logger"
)

// Logger implements logger.Logger without emitting any message. Wails v2.17.0
// includes raw IPC in dispatcher errors, so filtering selected messages or
// relying on a log level would not be a safe credential boundary.
type Logger struct {
	destination io.Writer
}

// New creates a write-free logger. The destination is accepted so regression
// tests can prove that not even a supplied bytes.Buffer receives IPC content.
func New(destination io.Writer) *Logger { return &Logger{destination: destination} }

func (l *Logger) Print(string)   {}
func (l *Logger) Trace(string)   {}
func (l *Logger) Debug(string)   {}
func (l *Logger) Info(string)    {}
func (l *Logger) Warning(string) {}
func (l *Logger) Error(string)   {}
func (l *Logger) Fatal(string)   {}

var _ logger.Logger = (*Logger)(nil)

// UIErrorFormatter returns a fixed, safe binding error. Controller Snapshots
// remain the normal UI error channel; this covers malformed binding calls.
func UIErrorFormatter(error) any { return "Die Anfrage konnte nicht verarbeitet werden." }
