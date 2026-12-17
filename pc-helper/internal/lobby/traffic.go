package lobby

import "time"

// The client keeps one set per server across logins. Only its active
// session actor can spend slots, including the checks before a write.
type trafficLimits struct {
	messages [6]time.Time
	offers   [3]time.Time
	rooms    [6]time.Time
	resolves [6]time.Time
	refresh  [2]time.Time
}

func (s *session) traffic() *trafficLimits {
	return &s.client.traffic[serverIndex(s.state.Server)]
}

// Slots contain expiry times, oldest first. A rejected attempt never
// postpones the next free slot. An unanswered request still counts.
func takeTrafficSlot(slots []time.Time, now time.Time, window time.Duration) bool {
	if now.Before(slots[0]) {
		return false
	}
	copy(slots, slots[1:])
	slots[len(slots)-1] = now.Add(window)
	return true
}

const (
	tooManyMessages refusal = "Zu viele Nachrichten. Bitte warte kurz."
	tooManyOffers   refusal = "Zu viele Spielangebote. Bitte warte kurz."
	tooManyActions  refusal = "Zu viele Lobbyaktionen. Bitte warte kurz."
)

func (s *session) reserveMessage() error {
	if !takeTrafficSlot(s.traffic().messages[:], s.client.times.now(), 10*time.Second) {
		return tooManyMessages
	}
	return nil
}

func (s *session) reserveRoomAction() error {
	if !takeTrafficSlot(s.traffic().rooms[:], s.client.times.now(), 15*time.Second) {
		return tooManyActions
	}
	return nil
}
