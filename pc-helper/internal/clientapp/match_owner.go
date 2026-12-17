package clientapp

import "strings"

// VerifiedMatchRevision binds a proven match to the current account in one
// read. The two frontend event streams can arrive in either order.
func (c *Controller) VerifiedMatchRevision(player, matchID string) (uint64, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.accountRevision, c.current != nil && c.current.Token != "" && player != "" &&
		strings.EqualFold(c.current.Player, player) && c.verifiedMatches[matchID]
}
