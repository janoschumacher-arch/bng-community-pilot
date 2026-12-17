package portal

import (
	"regexp"
	"strings"
	"time"

	"bngpilot/pc-helper/internal/w2file"
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var stateTexts = map[string]string{
	"reserved":  "Kopplung ausstehend",
	"paired":    "Gekoppelt · Spiel ausstehend",
	"reported":  "PC-Bestätigung ausstehend",
	"confirmed": "Runde bestätigt",
	"disputed":  "Widersprochen",
	"cancelled": "Abgesagt",
	"expired":   "Abgelaufen",
}

var serverTexts = map[string]string{
	"FRAG_NET":     "Frag-Net",
	"NETWORKS_333": "333networks",
}

// StateText names a match state in the words of the portal.
func StateText(state string) string {
	if text, ok := stateTexts[state]; ok {
		return text
	}
	if state == "" {
		return "Unbekannt"
	}
	return state
}

// ServerText names a lobby server in the words of the portal.
func ServerText(server string) string {
	if text, ok := serverTexts[server]; ok {
		return text
	}
	return server
}

// Self is the portal name of this account in the match.
func (m Match) Self() string {
	switch m.Role {
	case RoleGuest:
		return m.Opponent
	case RoleHost:
		return m.Host
	}
	return ""
}

// Selectable says whether the helper may accompany the match, and why not.
// A match must be this player's own, a BnG round, still valid, open for a PC report,
// and not one the paired Android app reports by itself. Other modes follow after
// their own game and match tests.
func (m Match) Selectable(now time.Time, self string) (bool, string) {
	switch {
	case !idPattern.MatchString(m.ID):
		return false, "Die Begegnung hat keine gültige Kennung."
	case m.Role != RoleGuest && m.Role != RoleHost:
		return false, "Deine Rolle in dieser Begegnung ist unbekannt."
	case !strings.EqualFold(m.Self(), self) || m.Self() == "":
		return false, "Die Begegnung gehört nicht zu deinem eigenen Konto."
	case m.Mode != "bng":
		return false, "Die automatische Auswertung ist bisher nur für BnG geprüft. Melde diese Begegnung im Browser."
	case m.Role == RoleHost && m.AppPaired:
		return false, "Die Android-App ist gekoppelt und meldet das Ergebnis dieser Begegnung selbst."
	case !m.Expires.After(now):
		return false, "Die Begegnung ist abgelaufen."
	case m.State != StatePaired && m.State != StateReported:
		return false, "Die Begegnung nimmt keine PC-Meldung mehr an (" + StateText(m.State) + ")."
	}
	return true, ""
}

// Selectable returns the matches of the list the helper may accompany.
func (mine Mine) Selectable(now time.Time) []Match {
	var open []Match
	for _, match := range mine.Matches {
		if ok, _ := match.Selectable(now, mine.Player); ok {
			open = append(open, match)
		}
	}
	return open
}

// Find returns the match with this ID, if it is selectable.
func (mine Mine) Find(id string, now time.Time) (Match, bool, string) {
	for _, match := range mine.Matches {
		if match.ID != id {
			continue
		}
		ok, why := match.Selectable(now, mine.Player)
		return match, ok, why
	}
	return Match{}, false, "Keine deiner Begegnungen hat diese Kennung."
}

// Players maps the match onto the two controllers of a round: the host is
// controller 0, the invited guest controller 1.
func (m Match) Players(self string) (w2file.Players, bool) {
	if m.Role != RoleGuest && m.Role != RoleHost || !strings.EqualFold(m.Self(), self) || m.Self() == "" {
		return w2file.Players{}, false
	}
	return w2file.Players{Role: w2file.Role(m.Role), Host: m.Host, Guest: m.Opponent}, true
}
