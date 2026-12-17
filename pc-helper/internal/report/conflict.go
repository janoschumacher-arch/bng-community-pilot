package report

import (
	"context"
	"net/http"
	"strings"

	"bngpilot/pc-helper/internal/portal"
)

// HostDisputed marks a receipt reconstructed by reading the host's report.
// The POST still returned 409 and the guest's objection remains in force.
const HostDisputed = "host-disputed"

// A host's report can be committed, lose its reply and be disputed before
// the next delivery. Persist the conflict before looking it up, so even a
// restart or a different client cannot turn an inconclusive GET into a POST.
func (d *Deliverer) checkConflict(ctx context.Context, entry Entry, token string) (Entry, error) {
	if entry.HTTPStatus != http.StatusConflict {
		entry.HTTPStatus = http.StatusConflict
		entry.Message = "Überprüfung der gespeicherten Meldung ausstehend."
		entry.UpdatedAt = d.now()
		if err := d.Ledger.record(entry); err != nil {
			return entry, err
		}
	}
	current := func() bool {
		return ctx.Err() == nil && (d.StillCurrent == nil || d.StillCurrent())
	}
	if d.ConflictHome == nil || !current() {
		return entry, ErrPending
	}
	home, err := d.ConflictHome(ctx, token)
	if err != nil || !current() || !strings.EqualFold(home.Player, entry.Account) {
		d.notify(entry, entry.Message)
		return entry, ErrPending
	}
	var match *portal.Match
	for j := range home.Matches {
		if home.Matches[j].ID != entry.MatchID {
			continue
		}
		if match != nil {
			d.notify(entry, entry.Message)
			return entry, ErrPending
		}
		match = &home.Matches[j]
	}
	if match == nil || !strings.EqualFold(match.Self(), entry.Account) || match.Game == "" ||
		match.Game != entry.Game || match.Opponent == "" || strings.EqualFold(match.Host, match.Opponent) {
		d.notify(entry, entry.Message)
		return entry, ErrPending
	}
	// Never substitute the guest's supplementary report or infer who sent an
	// Android-linked report. A different result remains a genuine rejection.
	if match.Role == portal.RoleHost && !match.AppPaired && match.State == "disputed" &&
		match.Winner != nil && *match.Winner == entry.Winner && match.Seconds != nil && *match.Seconds == entry.Seconds {
		entry.State, entry.Receipt, entry.Message = Accepted, HostDisputed, ""
	} else {
		entry.State, entry.Receipt, entry.Message = Rejected, "", "Das Portal hat die Meldung abgelehnt (409)."
	}
	entry.UpdatedAt = d.now()
	if err := d.Ledger.record(entry); err != nil {
		return entry, err
	}
	d.notify(entry, entry.Message)
	return entry, nil
}
