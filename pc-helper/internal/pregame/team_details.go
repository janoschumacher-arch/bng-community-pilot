package pregame

import "slices"

// Resolve each bank once in the same private installation as the game.
// Writing GAME.DAT still rechecks availability at launch.
func teamVoices(folder string, local []team) map[string]string {
	voices := make(map[string]string)
	for _, t := range local {
		if _, found := voices[t.speech]; found {
			continue
		}
		var field [32]byte
		if writeGameSpeech(field[:], folder, t.speech) == nil {
			voices[t.speech] = text(field[:])
		}
	}
	return voices
}

func (v *Snapshot) previewChoices(local []team, voices map[string]string) {
	if (!v.CanChoose && !v.CanChangeTeam) || v.Starting || v.DismissingGuest ||
		v.Worms < 1 || v.Worms > 8 || v.MultiTeam && v.Worms > 4 {
		return
	}
	v.TeamDetails = make([]TeamDetail, len(local))
	for i := range local {
		t := &local[i]
		// Keep empty legacy slots in position and use the choice index,
		// not the (possibly sparse) record index in W2TEAM.ST1.
		v.TeamDetails[i] = TeamDetail{
			Name: t.name, Speech: voices[t.speech], Worms: slices.Clone(t.worms[:v.Worms]),
		}
	}
}
