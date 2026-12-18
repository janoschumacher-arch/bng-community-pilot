package clientapp

import (
	"context"
	"errors"
	"time"

	"bngpilot/pc-helper/internal/portal"
)

type leagueGoalWriter interface {
	LeagueGoal(ctx context.Context, token, account, mode, ref string) (*portal.LeaguePersonal, error)
}

// Personal commands are private, explicitly confirmed, and return the full
// personal view only after the adapter has read back the new state.
func (c *Controller) changePersonalLeague(r portal.CommunityRequest) CommunityReply {
	goal := r.Action == "league-goal"
	schedule := scheduleAction(r.Action)
	want := portal.CommunityRequest{Action: r.Action, Mode: r.Mode, AccountRevision: r.AccountRevision, Ref: r.Ref}
	var first, second int64
	const input = "Wähle zwei eindeutige Berliner Uhrzeiten an unterschiedlichen Tagen nach der Antwortfrist und vor dem Ende der Austragungsfrist."
	if schedule == "propose" {
		want.Slot1, want.Slot2 = r.Slot1, r.Slot2
		var valid bool
		first, second, valid = portal.ScheduleTimes(r.Slot1, r.Slot2)
		if !valid {
			return CommunityReply{Error: input}
		}
	}
	if r != want || r.AccountRevision == 0 || (r.Mode != "bng" && r.Mode != "roper") {
		return CommunityReply{Error: "Wähle die Aktion noch einmal in „Meine Liga“ aus."}
	}
	goals, hasGoals := c.portal.(leagueGoalWriter)
	titles, hasTitles := c.portal.(leagueTitleWriter)
	schedules, hasSchedules := c.portal.(leagueScheduleWriter)
	label, expired := "Ziel wird gespeichert …", "Die Portalsitzung ist abgelaufen. Melde dich erneut an und prüfe dein Ziel."
	if goal {
		if !hasGoals || !portal.ValidGoalRef(r.Ref) {
			return CommunityReply{Error: "Wähle dein Ziel noch einmal in „Meine Liga“ aus."}
		}
	} else if schedule != "" {
		if !hasSchedules || !portal.ValidTitleRef(r.Ref) {
			return CommunityReply{Error: "Lade deinen Titeltermin in „Meine Liga“ neu."}
		}
		label, expired = "Titeltermin wird geprüft …", "Die Portalsitzung ist abgelaufen. Melde dich erneut an und prüfe deinen Termin."
	} else {
		if !hasTitles || titleChoice(r.Action) == "" || !portal.ValidTitleRef(r.Ref) {
			return CommunityReply{Error: "Prüfe die Titelvergabe in „Meine Liga“ erneut."}
		}
		label, expired = "Titelvergabe wird geprüft …", "Die Portalsitzung ist abgelaufen. Melde dich erneut an und prüfe die Titelvergabe."
	}
	if !c.beginAction(label) {
		return CommunityReply{Error: "Es läuft bereits eine Portalaktion."}
	}
	fail := func(message string) CommunityReply {
		c.finish("Änderung nicht bestätigt.", message)
		return CommunityReply{Error: message}
	}
	stored, _, signedIn := c.session()
	active := func() bool { return c.activeAccountRevision(stored, r.AccountRevision) }
	if !signedIn || stored.Player == "" || !active() {
		return fail("Prüfe deine Anmeldung und öffne „Meine Liga“ erneut.")
	}
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	var view *portal.LeaguePersonal
	var choice *scheduleChoice
	var err error
	const changed = "Diese Auswahl ist nicht mehr aktuell. Lade den Stand in „Meine Liga“ neu."
	if goal {
		view, err = goals.LeagueGoal(ctx, stored.Token, stored.Player, r.Mode, r.Ref)
	} else {
		item, ok := c.takeTitleChoice(r)
		if !ok {
			return fail(changed)
		}
		if schedule != "" {
			choice = item.schedule
			if !choice.matchesRequest(schedule, first, second) {
				if schedule == "now" || schedule == "present" || schedule == "mediate" || schedule == "absence" {
					return fail(changed)
				}
				return fail(input)
			}
			view, err = schedules.LeagueSchedule(ctx, stored.Token, stored.Player, r.Mode, schedule, item.key, r.Slot1, r.Slot2)
		} else {
			view, err = titles.LeagueTitle(ctx, stored.Token, stored.Player, r.Mode, titleChoice(r.Action), item.key)
		}
	}
	const uncertain = "Die Änderung ist nicht bestätigt. Lade den Stand in „Meine Liga“ neu."
	switch {
	case !active():
		return fail(uncertain)
	case unauthorized(err):
		s := c.finishExpired(expired)
		return CommunityReply{Error: s.Error}
	case errors.Is(err, portal.ErrLeagueGoalUnconfirmed), errors.Is(err, portal.ErrLeagueTitleUnconfirmed):
		return fail(uncertain)
	case errors.Is(err, portal.ErrLeagueGoalChanged), errors.Is(err, portal.ErrLeagueTitleChanged):
		return fail(changed)
	case schedule == "present" && errors.Is(err, portal.ErrLeaguePresenceEarly):
		return fail("Es ist noch zu früh für die Anwesenheitsmeldung. Aktualisiere den Termin und versuche es ab der angezeigten Zeit erneut.")
	case schedule == "mediate" && errors.Is(err, portal.ErrLeagueMediateEarly):
		return fail(portal.ErrLeagueMediateEarly.Error())
	case errors.Is(err, portal.ErrLeagueScheduleInput):
		if schedule == "now" || schedule == "present" || schedule == "mediate" || schedule == "absence" {
			return fail(changed)
		}
		return fail(input)
	case err != nil:
		return fail(communityError(r.Action, err))
	case ctx.Err() != nil || view == nil || view.Mode != r.Mode || view.Name != stored.Player:
		return fail(uncertain)
	case choice != nil && !choice.confirmed(&view.Title, first, second):
		return fail(uncertain)
	}
	message := titleConfirmation(r.Action)
	if choice != nil {
		switch {
		case schedule == "absence":
			message = "Das Nichterscheinen wird geprüft."
		case schedule == "mediate":
			message = "Die Vermittlung wurde angefragt."
		case schedule == "present":
			message = "Deine Anwesenheit ist erfasst."
		case schedule == "now":
			message = choice.nowMessage(view.Title.Appointment)
		case schedule == "accept":
			message = "Termin angenommen."
		case choice.first:
			message = "Vorschläge gesendet."
		default:
			message = "Gegenvorschläge gesendet."
		}
	} else if goal {
		message = "Ziel entfernt."
		if view.ClearRef != "" {
			message = "Ziel gespeichert."
		}
	}
	view = c.offerTitleChoices(view, r.AccountRevision)
	c.finish(message, "")
	return CommunityReply{Message: message, Data: portal.CommunityData{
		Version: 1, Action: r.Action, LeaguePersonal: view,
	}}
}
