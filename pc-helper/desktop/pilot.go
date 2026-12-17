package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type PortalHealth struct {
	Status string `json:"status"`
}

// The origin comes from the controller, never the renderer. No cookie jar,
// session headers, redirects or retries are used by this public read.
func (b *Bridge) PortalStatus() PortalHealth {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.Snapshot().Auth.Portal+"/api/health", nil)
	status, code := "offline", 0
	if err == nil {
		client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if resp, e := client.Do(req); e == nil {
			defer resp.Body.Close()
			code, status = resp.StatusCode, "unavailable"
			if code == http.StatusOK {
				payload, e := io.ReadAll(io.LimitReader(resp.Body, 4097))
				var h PortalHealth
				if e == nil && len(payload) <= 4096 && json.Unmarshal(payload, &h) == nil && h.Status == "ok" {
					status = "online"
				}
			}
		}
	}
	b.observePortal(code, status == "online")
	return PortalHealth{Status: status}
}

var closeCopy = map[string][2]string{
	"de": {"Runde läuft", "Beende die Runde in Worms 2 und warte auf das Ergebnis, bevor du den Client schließt."},
	"en": {"Round in progress", "Finish the round in Worms 2 and wait for the result before closing the client."},
	"es": {"Partida en curso", "Termina la partida en Worms 2 y espera el resultado antes de cerrar el cliente."},
	"fr": {"Partie en cours", "Terminez la partie dans Worms 2 et attendez le résultat avant de fermer le client."},
	"pl": {"Trwa runda", "Zakończ rundę w Worms 2 i poczekaj na wynik, zanim zamkniesz klienta."},
}

func (b *Bridge) setLanguage(args ...interface{}) {
	if len(args) != 1 {
		return
	}
	lang, _ := args[0].(string)
	if _, ok := closeCopy[lang]; ok {
		b.mu.Lock()
		b.language = lang
		b.mu.Unlock()
	}
}
func (b *Bridge) showPlaying(ctx context.Context) {
	b.mu.RLock()
	copy, ok := closeCopy[b.language]
	b.mu.RUnlock()
	if !ok {
		copy = closeCopy["en"]
	}
	_, _ = wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type: wailsruntime.InfoDialog, Title: copy[0], Message: copy[1],
	})
}
