//go:build windows

package launcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const launcherPathVariable = "BNG_PILOT_LAUNCHER_PATH"

type windowsLauncher struct {
	path string
}

// New returns a launcher for path. The path is checked again on every Start so
// a missing or replaced configuration is never silently substituted.
func New(path string) Launcher {
	return windowsLauncher{path: path}
}

func (l windowsLauncher) Start(ctx context.Context) (<-chan struct{}, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("Spielstart abgebrochen: %w", err)
	}
	path, err := validatedPath(l.path)
	if err != nil {
		return nil, err
	}
	cmd, err := commandFor(path)
	if err != nil {
		return nil, err
	}
	// Cancellation is a pre-launch decision only. In particular, do not use
	// exec.CommandContext: the wrapper must outlive observation and controller
	// cancellation. This second check also catches cancellation during setup.
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("Spielstart abgebrochen: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Spielstarter konnte nicht gestartet werden: %w", err)
	}
	// Wait asynchronously to release the process handle and reap a short-lived
	// wrapper without blocking the controller. Wait must not be combined with
	// Process.Release; on controller shutdown Windows closes the remaining
	// handle without terminating the independent child.
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	return done, nil
}

func validatedPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("kein Spielstarter konfiguriert")
	}
	if strings.IndexByte(path, 0) >= 0 {
		return "", errors.New("Spielstarterpfad enthält ein ungültiges NUL-Zeichen")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("Spielstarter muss ein absoluter Pfad sein")
	}
	extension := strings.ToLower(filepath.Ext(path))
	if extension != ".cmd" && extension != ".exe" {
		return "", errors.New("Spielstarter muss eine .cmd- oder .exe-Datei sein")
	}
	if strings.EqualFold(filepath.Base(path), "worms2.exe") {
		return "", errors.New("worms2.exe darf nicht direkt gestartet werden; konfiguriere den Online-Wrapper")
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("konfigurierter Spielstarter wurde nicht gefunden: %w", err)
	}
	if err != nil {
		return "", fmt.Errorf("konfigurierter Spielstarter kann nicht geprüft werden: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("konfigurierter Spielstarter ist keine reguläre Datei")
	}
	return path, nil
}

func commandFor(path string) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe":
		cmd = exec.Command(path)
	case ".cmd":
		systemRoot := os.Getenv("SystemRoot")
		if systemRoot == "" || !filepath.IsAbs(systemRoot) {
			return nil, errors.New("Windows-Systemordner für cmd.exe ist nicht konfiguriert")
		}
		commandPath := filepath.Join(systemRoot, "System32", "cmd.exe")
		batchCommand := `""%` + launcherPathVariable + `%""`
		cmd = exec.Command(commandPath, "/d", "/s", "/v:off", "/c", batchCommand)
		// Cmd's own parser is not CreateProcess's argument parser. Set its exact
		// command line instead of letting Go quote the already quoted /c command.
		// One non-recursive variable expansion inside fixed quotes preserves
		// spaces and metacharacters. /v:off keeps ! literal for the wrapper too.
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CmdLine: syscall.EscapeArg(commandPath) + ` /d /s /v:off /c ` + batchCommand,
		}
		cmd.Env = append(os.Environ(), launcherPathVariable+"="+path)
	default:
		return nil, errors.New("Spielstarter muss eine .cmd- oder .exe-Datei sein")
	}
	// The wrapper and game folders may differ. Only the starter's own directory
	// becomes the working directory; no game path is inferred here.
	cmd.Dir = filepath.Dir(path)
	return cmd, nil
}
