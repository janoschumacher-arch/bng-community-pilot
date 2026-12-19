package pregame

// SupportsTheme uses the same check as the negotiated GAME.DAT. Some
// installations include level art without the required friction value.
func SupportsTheme(folder, theme string) bool {
	_, err := friction(folder, theme)
	return err == nil
}

// RuleDefaults includes only loadable profile pairs and presets. A saved
// selection stores the profile name and user-editable numbers, never copies
// of an installed profile or a map chosen for another game.
func RuleDefaults(folder string) []Settings {
	_, names := catalog(folder)
	return ruleDefaults(folder, names)
}

func ruleDefaults(folder string, names []string) []Settings {
	var defaults []Settings
	for _, name := range names {
		p, err := readRules(folder, name, false)
		if err != nil || checkOptions(p.options) != nil {
			continue
		}
		defaults = append(defaults, Settings{
			Profile: name, Worms: int(p.worms), Health: int(le.Uint32(p.options[0x70:])),
			TurnSeconds: int(le.Uint32(p.options[4:])), RoundMinutes: int(le.Uint32(p.options)),
		})
	}
	return defaults
}

// ValidNumbers checks an explicit set of overrides, including a zero round
// limit. An entirely omitted settings object is handled by the host separately.
func (c Settings) ValidNumbers() bool {
	return c.Worms >= 1 && c.Worms <= 8 && c.Health >= 1 && c.Health <= 1000 &&
		c.TurnSeconds >= 1 && c.TurnSeconds <= 120 && c.RoundMinutes >= 0 && c.RoundMinutes <= 120
}

// DecodeTerrain checks a bounded local LEV, including the online packet budget,
// before it is installed in a private profile.
func DecodeTerrain(data []byte) (Terrain, error) {
	if len(data) > 1<<20 {
		return Terrain{}, errSize
	}
	l, err := parseLevel("local.lev", data)
	return l.Terrain, err
}

// EncodeLabel returns one fixed-width Windows-1252 field, including a NUL.
func EncodeLabel(name string, width int) ([]byte, error) {
	if width != 17 && width != 35 {
		return nil, errName
	}
	b := make([]byte, width)
	if err := writeText(b, name); err != nil {
		return nil, err
	}
	return b, nil
}
