package logsafe

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestAuditEveryWailsLogLevelDiscardsIPC(t *testing.T) {
	var output bytes.Buffer
	logger := New(&output)
	for _, write := range []func(string){logger.Print, logger.Trace, logger.Debug, logger.Info, logger.Warning, logger.Error, logger.Fatal} {
		write(`Login("AUDIT-SYNTHETIC-ACCESS"); Authorization: Bearer AUDIT-SYNTHETIC-BEARER`)
	}
	if output.Len() != 0 {
		t.Fatal("Wails IPC was written to the logger")
	}
	formatted := UIErrorFormatter(errors.New("AUDIT-SYNTHETIC-ACCESS"))
	text, ok := formatted.(string)
	if !ok || strings.Contains(text, "AUDIT-SYNTHETIC") {
		t.Fatal("raw error exposed to UI")
	}
}
