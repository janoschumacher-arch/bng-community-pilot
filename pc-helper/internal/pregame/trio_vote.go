package pregame

import (
	"bytes"
	"crypto/sha256"
)

// The runtime additionally mirrors each validated vote to all guests.
// Approval and withdrawal can alternate on the same board. A per-seat
// serial prevents a delayed approval from undoing a later withdrawal.
func (s *Trio) sendSetup(to uint32, b []byte) error {
	if !s.open || len(b) < trioHeader {
		return errTrioPhase
	}
	kind := le.Uint32(b)
	if to == 0 {
		// Destination zero is DPID_ALLPLAYERS, not controller zero.
		if kind != trioRelease || !s.cfg.Hosting || !s.core.sealed || !allSeatsTrue(s.core.checked[1:]) {
			return errTrioPhase
		}
	}
	if kind == trioReady {
		seq := s.votes[s.seat] + 1
		if seq == 0 {
			return errTrioPhase
		}
		b = le.AppendUint32(b, seq)
	}
	return s.cfg.Send(to, b)
}

func (s *Trio) nextReady() error {
	if s.readyRev == ^uint32(0) {
		return s.fail(errTrioPhase)
	}
	s.readyRev++
	return nil
}

func (s *Trio) afterBoard(prev uint32) error {
	if prev == s.core.revision {
		return nil
	}
	s.voting = false
	clear(s.votes)
	return s.nextReady()
}

func (s *Trio) receiveSetup(slot int, kind uint32, b []byte) error {
	c := s.core
	if len(b) < trioHeader || c.released || c.stopped {
		return errTrioPhase
	}
	rev := le.Uint32(b[20:])
	switch kind {
	case trioReady:
		if s.seat != 0 || c.sealed || rev == 0 || len(b) != trioHeader+sha256.Size+4 {
			return errPacket
		}
		if rev < c.revision {
			return nil // the new board already cancels all outstanding votes
		}
		if rev != c.revision || !c.complete() {
			return errTrioPhase
		}
		return s.acceptVote(slot, b)
	case trioVote:
		if s.seat == 0 || c.sealed || rev != c.revision || !c.complete() || len(b) != trioHeader+1+4+sha256.Size {
			return errTrioPhase
		}
		return s.reflectVote(b[trioHeader:])
	case trioCheck:
		if len(b) != trioHeader+sha256.Size || s.voting || [sha256.Size]byte(b[trioHeader:]) == [sha256.Size]byte{} || !c.guestsApproved([sha256.Size]byte(b[trioHeader:])) {
			return errSetupMismatch
		}
	case trioPick:
		if s.seat == 0 && rev == c.revision && len(b) == trioHeader+teamBytes {
			record := b[trioHeader:]
			if !bytes.Equal(record, make([]byte, teamBytes)) {
				choice, err := decodeTeam(record)
				if err != nil || !validTrioTeam(choice) || c.teams[slot].owner != 0 {
					return errTeam
				}
			}
		}
	}
	before, old := c.revision, c.teams
	if err := c.receive(s.seats[slot].id, b); err != nil {
		return err
	}
	if before != c.revision {
		for i, next := range c.teams {
			if next.owner != 0 && old[i] != next && (old[i].owner != 0 || !validTrioTeam(next)) {
				return errTeam
			}
		}
	}
	return s.afterBoard(before)
}

func (s *Trio) acceptVote(slot int, b []byte) error {
	c := s.core
	end := trioHeader + sha256.Size
	seq := le.Uint32(b[end:])
	vote := [sha256.Size]byte(b[trioHeader:end])
	if seq == 0 || seq != s.votes[slot]+1 || vote == c.approval[slot] {
		return errTrioPhase
	}
	if vote != [sha256.Size]byte{} {
		expected, err := c.prepare()
		if err != nil {
			return err
		}
		if vote != expected {
			return errSetupMismatch
		}
	}
	if err := c.receive(s.seats[slot].id, b[:end]); err != nil {
		return err
	}
	s.votes[slot] = seq
	message := le.AppendUint32([]byte{byte(slot)}, seq)
	if err := c.publish(trioVote, append(message, vote[:]...)); err != nil {
		return err
	}
	return s.nextReady()
}

func (s *Trio) reflectVote(b []byte) error {
	slot, seq, vote := int(b[0]), le.Uint32(b[1:]), [sha256.Size]byte(b[5:])
	if slot < 1 || slot >= len(s.seats) || seq == 0 || seq != s.votes[slot]+1 {
		return errTrioPhase
	}
	c := s.core
	if slot == s.seat {
		if !s.voting || c.approval[slot] != vote {
			return errSetupMismatch
		}
		s.voting = false
	} else {
		if (c.approval[slot] == [sha256.Size]byte{}) == (vote == [sha256.Size]byte{}) {
			return errTrioPhase
		}
		c.approval[slot] = vote
	}
	s.votes[slot] = seq
	return s.nextReady()
}
