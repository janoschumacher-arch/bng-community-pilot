package pregame

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"bngpilot/pc-helper/internal/lobby"
	"bngpilot/pc-helper/internal/w2file"
)

// TrioRound is a prepared free game. Players and Teams use controller order,
// independent of the shuffled team slots in GAME.DAT. The session must still
// authenticate both peers and compare their digests before authorizing launch.
type TrioRound struct {
	Game, Land     []byte
	Players, Teams [3]string
	Controller     int
	Digest         [sha256.Size]byte
}

// GroupRound contains the local files and the controller order agreed by all peers.
type GroupRound struct {
	Game, Land     []byte
	Players, Teams []string
	Controller     int
	Digest         [sha256.Size]byte
}

var errTrioRoster = errors.New("Für diese Partie braucht jeder Spieler ein eigenes, eindeutig benanntes Team.")

func trioSettings() Settings {
	return Settings{Profile: "TOURNAMENT", Map: pilotMap, Worms: 1, Health: 100, TurnSeconds: 5, RoundMinutes: 1}
}

func validTrioAlias(name string) bool {
	var alias [nameBytes]byte
	return w2file.ValidFreeName(name) && !strings.ContainsAny(name, "'\"") && writeText(alias[:], name) == nil
}

func validTrioPlayer(p player) bool {
	return p.id != 0 && p.id != ^uint32(0) && validTrioAlias(p.name) &&
		p.address == p.name && lobby.ValidNation(int(p.nation))
}

func validTrioTeam(t team) bool {
	if t.index >= 65536/teamSaveBytes || !w2file.ValidFreeName(t.name) || !w2file.ValidFreeName(t.worms[0]) {
		return false
	}
	// putTeams stores at most 32 speech bytes and uses a local directory.
	return t.speech == "" || w2file.ValidFreeName(t.speech) && filepath.IsLocal(t.speech) &&
		t.speech != "." && !strings.ContainsAny(t.speech, ":/\\") && len([]rune(t.speech)) <= 32
}

// Check every seat before preparing the local files. The host is controller zero.
func groupController(cfg Config, players []player) (int, error) {
	if len(players) < 3 || len(players) > gameMaxTeams {
		return -1, errTrioRoster
	}
	local := -1
	for i, p := range players {
		if !validTrioPlayer(p) {
			return -1, errTrioRoster
		}
		for _, prev := range players[:i] {
			if prev.id == p.id || strings.EqualFold(prev.name, p.name) {
				return -1, errTrioRoster
			}
		}
		if p.id == cfg.ID {
			local = i
		}
	}
	if local < 0 || (local == 0) != cfg.Hosting || players[local].name != cfg.Nickname ||
		cfg.Nation != 0 && cfg.Nation != int(players[local].nation) ||
		cfg.Opponent != "" && (cfg.Hosting || cfg.Opponent != players[0].name) {
		return -1, errTrioRoster
	}
	return local, nil
}

// Guests keep their controller numbers regardless of when their team choices arrive.
func groupLineup(cfg Config, players []player, teams []team) ([]team, int, error) {
	if len(players) != len(teams) {
		return nil, -1, errTrioRoster
	}
	local, err := groupController(cfg, players)
	if err != nil {
		return nil, -1, err
	}
	ordered := make([]team, len(players))
	for i, t := range teams {
		owner := slices.IndexFunc(players, func(p player) bool { return p.id == t.owner })
		if owner < 0 || ordered[owner].owner != 0 {
			return nil, -1, errTrioRoster
		}
		for _, prev := range teams[:i] {
			if strings.EqualFold(prev.name, t.name) {
				return nil, -1, errTrioRoster
			}
		}
		if _, err := t.message(teamRequest); err != nil || !validTrioTeam(t) {
			return nil, -1, errTeam
		}
		ordered[owner] = t
	}
	// Each machine checks only its own selected ST1 record, including the
	// original record index. Empty records may have been skipped by readTeams.
	choices, err := readTeams(cfg.GameFolder)
	if err != nil {
		return nil, -1, err
	}
	chosen := ordered[local]
	chosen.owner = 0
	if !slices.Contains(choices, chosen) {
		return nil, -1, errors.New("Das gewählte Team stimmt nicht mehr mit der lokalen Teamdatei überein.")
	}
	return ordered, local, nil
}

// Only the game seed comes from the host. All files, rules and paths are built
// locally. The independent landscape seed comes from the selected Cups1 file.
func prepareTrioRound(cfg Config, players [3]player, teams [3]team, seed uint32) (*TrioRound, error) {
	round, err := prepareGroupRound(cfg, players[:], teams[:], seed)
	if err != nil {
		return nil, err
	}
	return &TrioRound{
		Game: round.Game, Land: round.Land, Controller: round.Controller, Digest: round.Digest,
		Players: [3]string(round.Players), Teams: [3]string(round.Teams),
	}, nil
}

func prepareGroupRound(cfg Config, players []player, teams []team, seed uint32) (*GroupRound, error) {
	settings := trioSettings()
	if cfg.Ranked || cfg.ManualRoper || cfg.MultiTeam || cfg.Settings != (Settings{}) && cfg.Settings != settings {
		return nil, errors.New("Diese Partie ist nur als freies Spiel mit einem Team je Spieler auf Cups1 verfügbar.")
	}
	if !filepath.IsAbs(cfg.GameFolder) || cfg.Generate == nil {
		return nil, errors.New("Die lokale Spielvorbereitung ist unvollständig.")
	}
	ordered, local, err := groupLineup(cfg, players, teams)
	if err != nil {
		return nil, err
	}
	s := Session{cfg: cfg}
	s.maps, s.profiles = catalog(cfg.GameFolder)
	rules, err := s.readSettings(settings)
	if err != nil {
		return nil, err
	}
	f, err := friction(cfg.GameFolder, rules.level.Theme)
	if err != nil {
		return nil, err
	}
	game, err := initialGame()
	if err != nil {
		return nil, err
	}
	le.PutUint32(game[gameSeed:], seed)
	count := len(players)
	game[268], game[1127], game[3164] = byte(count), byte(count), byte(local)
	r := &GroupRound{Game: game, Controller: local, Players: make([]string, count), Teams: make([]string, count)}
	for i, p := range players {
		r.Players[i], r.Teams[i] = p.name, ordered[i].name
		at := 269 + 66*i
		if err := writeText(game[at:at+17], p.name); err != nil {
			return nil, err
		}
		address := p.name
		if i == 0 && local == 0 {
			address = "10.0.0.1"
		}
		if err := writeText(game[at+17:at+66], address); err != nil {
			return nil, err
		}
		base := firstTeam + i*teamSize
		if err := writeGameTeam(game[base:base+teamSize], cfg.GameFolder, byte(i), ordered[i]); err != nil {
			return nil, err
		}
	}

	setGameTeamVitals(game, byte(rules.worms), le.Uint16(rules.options[0x70:]))
	applyItems(game, rules.items)
	applyOptions(game, rules.options, 1, f)
	shuffle(game)

	r.Land, err = cfg.Generate(rules.level.Terrain)
	if err != nil {
		return nil, err
	}
	r.Digest, err = r.sharedDigest()
	if err != nil {
		return nil, err
	}
	r.Land = bytes.Clone(r.Land)
	return r, nil
}

func (r *TrioRound) sharedDigest() ([sha256.Size]byte, error) {
	return groupDigest(r.Game, r.Land, r.Players[:], r.Teams[:], r.Controller)
}

func (r *GroupRound) sharedDigest() ([sha256.Size]byte, error) {
	return groupDigest(r.Game, r.Land, r.Players, r.Teams, r.Controller)
}

func groupDigest(g, land []byte, players, teams []string, controller int) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	if len(land) < imgHeader+maskBytes || len(land) > 16<<20 ||
		string(land[:4]) != "LND\x1a" || le.Uint32(land[4:]) != uint32(len(land)) {
		return sum, errLevel
	}
	count := len(players)
	if count < 3 || count > gameMaxTeams || count != len(teams) || controller < 0 || controller >= count {
		return sum, errTrioRoster
	}
	// Validate the two local fields before excluding them from the digest.
	var address [49]byte
	host := players[0]
	if controller == 0 {
		host = "10.0.0.1"
	}
	if !gameHeader(g) || int(g[268]) != count || int(g[1127]) != count ||
		le.Uint16(g[3136:]) != 60 || le.Uint16(g[3138:]) != 5 ||
		int(g[3164]) != controller || writeText(address[:], host) != nil || !bytes.Equal(g[286:335], address[:]) {
		return sum, errTrioRoster
	}
	var seen [gameMaxTeams]bool
	for i, name := range players {
		at := 269 + 66*i
		base := firstTeam + teamSize*i
		owner := g[base]
		if text(g[at:at+17]) != name || i != 0 && text(g[at+17:at+66]) != name ||
			int(owner) >= count || seen[owner] || text(g[base+2:base+19]) != teams[owner] ||
			g[base+262] != 1 || le.Uint16(g[base+102:]) != 100 {
			return sum, errTrioRoster
		}
		seen[owner] = true
	}
	h := sha256.New()
	h.Write(g[:286])
	h.Write(g[335:3164])
	h.Write(g[3165:])
	h.Write(land)
	return [sha256.Size]byte(h.Sum(nil)), nil
}
