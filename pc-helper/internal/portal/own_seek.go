package portal

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

var seekID = regexp.MustCompile("^[0-9a-f]{32}$")

// Even the first, empty listing has a revision on checked portals. A null,
// empty or malformed field must not turn a checked write into a legacy one.
func (h Home) validSeekRevision() bool {
	_, revision := h.present["ownSeekRevision"]
	_, change := h.present["ownSeekChange"]
	if h.present != nil && (revision != (h.OwnSeekRevision != "") || change != (h.OwnSeekChange != "")) {
		return false
	}
	if h.OwnSeekRevision == "" {
		return h.OwnSeekChange == ""
	}
	return seekID.MatchString(h.OwnSeekRevision) && (h.OwnSeekChange == "" || seekID.MatchString(h.OwnSeekChange))
}

func (r SeekRequest) validTerms() bool {
	return (r.Mode == "bng" || r.Mode == "roper") && serverTexts[r.Server] != "" &&
		linkedRoom.MatchString(r.Room) && strings.TrimSpace(r.Room) == r.Room
}

// Only the private listing's terms go on the wire. The public player
// number, the acceptance flag and any client-local fields are unrelated.
type previousSeek struct {
	Mode    string `json:"mode"`
	Server  string `json:"server"`
	Room    string `json:"room"`
	Renewed int64  `json:"renewed"`
	BestOf  int    `json:"bestOf,omitempty"`
}

// ChangeSeekChecked conditionally changes the authenticated listing once.
// Explicit null means "must be absent" in previous and "withdraw" in next.
// The caller verifies change against a new Home, including on response loss.
func (c *Client) ChangeSeekChecked(ctx context.Context, token string, home Home, change string, next *SeekRequest) (Receipt, error) {
	if token == "" || strings.ContainsAny(token, " \r\n\t") || !linkedName.MatchString(home.Player) ||
		!home.ValidOwnSeek() || home.OwnSeekRevision == "" || !seekID.MatchString(change) ||
		change == "00000000000000000000000000000000" || change == home.OwnSeekRevision ||
		change == home.OwnSeekChange || next == nil && home.OwnSeek == nil ||
		next != nil && (!next.validTerms() || next.BestOf != 1 && next.BestOf != 3) {
		return Receipt{}, c.protocol("ungültige Änderung der eigenen Suche")
	}
	var previous *previousSeek
	if old := home.OwnSeek; old != nil {
		terms := SeekRequest{Mode: old.Mode, Server: old.Server, Room: old.Room}
		if !terms.validTerms() || old.Renewed >= 1<<53 {
			return Receipt{}, c.protocol("ungültige bisherige Suche")
		}
		previous = &previousSeek{old.Mode, old.Server, old.Room, old.Renewed, old.BestOf}
	}
	body := struct {
		Player   string        `json:"player"`
		Revision string        `json:"revision"`
		Change   string        `json:"change"`
		Previous *previousSeek `json:"previous"`
		Next     *SeekRequest  `json:"next"`
	}{home.Player, home.OwnSeekRevision, change, previous, next}
	var receipt Receipt
	if err := c.call(ctx, http.MethodPost, "/api/client/seek/change-checked", token, body, &receipt); err != nil {
		return Receipt{}, err
	}
	if next == nil && receipt.Status != "stopped" || next != nil && receipt.Status != "seeking" {
		return Receipt{}, c.protocol("die Quittung der Suchänderung hat eine unbekannte Form")
	}
	return receipt, nil
}
