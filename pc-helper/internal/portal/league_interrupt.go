package portal

import (
	"context"
	"errors"
	"net/http"
)

var (
	ErrInterruptChanged     = errors.New("Die Runde hat sich geändert. Bitte prüfe die Begegnung erneut.")
	ErrInterruptUnconfirmed = errors.New("Der technische Abbruch ist nicht bestätigt. Prüfe die aktuellen Begegnungen.")
)

// InterruptPlan is a preview of the exact active match. The desktop
// controller binds it to a one-time selection. Never send Ref to the server.
type InterruptPlan struct {
	Series        SeriesView `json:"series"`
	Round         TitleMatch `json:"round"`
	Ref           string     `json:"ref,omitempty"`
	Interruptions int        `json:"interruptions"` // -1 when the portal does not disclose the count
}

type Interruption struct {
	Plan  InterruptPlan `json:"plan"`
	State string        `json:"state"`
}

func (p InterruptPlan) ValidChoice(account, mode string) bool {
	return p.Ref == "" && !p.Series.Paused && p.Round.State == StatePaired && !p.Round.AppPaired &&
		p.Interruptions >= -1 && p.Interruptions <= 1 && (p.Series.ID != p.Round.ID || p.Interruptions == 0) &&
		validOpenSeriesCard(account, mode, p.Series, p.Round)
}

// Confirms binds the verified outcome to the original paired card. The
// server reports an open paused series or a paused series under review.
func (r Interruption) Confirms(plan InterruptPlan) bool {
	self := plan.Round.Host
	if plan.Round.Role == RoleGuest {
		self = plan.Round.Opponent
	}
	return plan.ValidChoice(self, plan.Series.Mode) && r.Plan == plan &&
		(r.State == "paused" && (plan.Interruptions == -1 || plan.Interruptions == 0) ||
			r.State == "review" && (plan.Interruptions == -1 || plan.Interruptions == 1))
}

// Current gameInfo omits interruptions. Only the original match proves
// zero. A later ID can be a regular round, a retry or a referee's restart.
func (r resumeRow) priorInterruptions() (int, bool) {
	switch string(r.Interruptions) {
	case "":
		if r.ID == r.Match {
			return 0, true
		}
		return -1, true
	case "0":
		return 0, true
	case "1":
		return 1, r.ID != r.Match
	}
	return 0, false
}

func interruptError(err error) error {
	if errors.Is(err, ErrResumeChanged) {
		return ErrInterruptChanged
	}
	return err
}

// Read by current match ID only, never by its parent series ID. Older
// portals without the league endpoint cannot authorize this action.
func (c *Client) interruptRow(ctx context.Context, token, account, mode, id string) (*resumeRow, error) {
	if !idPattern.MatchString(id) {
		return nil, ErrInterruptChanged
	}
	rows, err := c.resumeRows(ctx, token, account, mode)
	if err != nil || rows == nil {
		return nil, interruptError(err)
	}
	for i := range rows {
		if rows[i].Match == id {
			return &rows[i], nil
		}
	}
	return nil, ErrInterruptChanged
}

func (c *Client) interruptCard(ctx context.Context, token, account string, row resumeRow) (TitleMatch, error) {
	m, err := c.seriesMatch(ctx, token, account, row)
	if err != nil {
		return TitleMatch{}, interruptError(err)
	}
	if m == nil || m.AppPaired || m.PCWinner != nil || m.PCSeconds != nil ||
		m.HostState != nil && *m.HostState != PresenceClosed ||
		m.State == "cancelled" && len(m.Actions) != 0 {
		return TitleMatch{}, ErrInterruptChanged
	}
	for _, action := range m.Actions {
		if action == "claim-host" || action == DecisionConfirm || action == DecisionDispute {
			return TitleMatch{}, ErrInterruptChanged
		}
	}
	return seriesRound(m), nil
}

// Verify both player numbers against their names. Before writing, use the
// saved names for this check so the last network read is the round itself.
func (c *Client) interruptPreview(ctx context.Context, token, account, mode, id string, prior *InterruptPlan) (*InterruptPlan, *resumeRow, error) {
	row, err := c.interruptRow(ctx, token, account, mode, id)
	if err != nil || row == nil {
		return nil, nil, err
	}
	count, ok := row.priorInterruptions()
	view := row.view()
	if !ok || view == nil || view.State != "open" || view.Paused {
		return nil, nil, ErrInterruptChanged
	}
	if prior != nil {
		if prior.Series != *view || prior.Interruptions != count {
			return nil, nil, ErrInterruptChanged
		}
		if err := c.checkResumePlayers(ctx, token, *row, prior.Round); err != nil {
			return nil, nil, interruptError(err)
		}
	}
	card, err := c.interruptCard(ctx, token, account, *row)
	if err != nil {
		return nil, nil, err
	}
	plan := InterruptPlan{Series: *view, Round: card, Interruptions: count}
	if !plan.ValidChoice(account, mode) || prior != nil && plan != *prior {
		return nil, nil, ErrInterruptChanged
	}
	if prior == nil {
		if err := c.checkResumePlayers(ctx, token, *row, card); err != nil {
			return nil, nil, interruptError(err)
		}
	}
	return &plan, row, nil
}

// PlanInterrupt returns nil without an error only for a legacy portal.
func (c *Client) PlanInterrupt(ctx context.Context, token, account, mode, id string) (*InterruptPlan, error) {
	plan, _, err := c.interruptPreview(ctx, token, account, mode, id, nil)
	return plan, err
}

// InterruptRound performs at most one conditional write. A lost reply can
// only be resolved by rereading the unchanged series and cancelled match.
func (c *Client) InterruptRound(ctx context.Context, token, account string, plan InterruptPlan, beforeSend func() bool) (*Interruption, error) {
	s := plan.Series
	if beforeSend == nil || !plan.ValidChoice(account, s.Mode) {
		return nil, ErrInterruptChanged
	}
	_, old, err := c.interruptPreview(ctx, token, account, s.Mode, s.MatchID, &plan)
	if err != nil {
		return nil, err
	}
	if old == nil {
		return nil, ErrInterruptChanged
	}
	body := map[string]string{"action": "interrupt", "mode": s.Mode, "series": s.ID, "match": s.MatchID}
	var reply struct{ Location string }
	if ctx.Err() != nil || !beforeSend() || ctx.Err() != nil {
		return nil, ErrInterruptChanged
	}
	writeErr := c.call(ctx, http.MethodPost, "/api/client/league/match", token, body, &reply)
	var api *APIError
	if errors.As(writeErr, &api) && api.Status >= 400 && api.Status < 500 {
		if api.Status == http.StatusNotFound || api.Status == http.StatusConflict {
			return nil, errors.Join(ErrInterruptChanged, writeErr)
		}
		return nil, writeErr
	}
	if ctx.Err() != nil || (writeErr == nil || reply.Location != "") && reply.Location != "/league/game?id="+s.ID {
		return nil, errors.Join(ErrInterruptUnconfirmed, writeErr, ctx.Err())
	}
	row, err := c.interruptRow(ctx, token, account, s.Mode, s.MatchID)
	if err != nil || row == nil {
		return nil, errors.Join(ErrInterruptUnconfirmed, err)
	}
	result := Interruption{Plan: plan, State: "paused"}
	want := plan.Series
	want.Paused = true
	count := "1"
	if row.State == "review" {
		want.State, result.State, count = "review", "review", "2"
	}
	view := row.view()
	if !result.Confirms(plan) || !row.sameHistory(*old) || view == nil || *view != want ||
		len(row.Interruptions) != 0 && string(row.Interruptions) != count {
		return nil, ErrInterruptUnconfirmed
	}
	card, err := c.interruptCard(ctx, token, account, *row)
	if err != nil {
		return nil, errors.Join(ErrInterruptUnconfirmed, err)
	}
	closed := plan.Round
	closed.State = "cancelled"
	if ctx.Err() != nil || card != closed {
		return nil, ErrInterruptUnconfirmed
	}
	return &result, nil
}
