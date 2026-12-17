package pregame

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	pilotMap     = "Cups1.lev"
	pilotProfile = "Bazookas & Grenades"
	mapHash      = "a454cff062840731d6812381bd257141e4f149d6aea9dc561c3576486484e7c0"
	optHash      = "3b7e2464d220ea721fc38e4be770ede782b0e3ef6605162bf1f77504b83e4f26"
	wepHash      = "f11f1369efba9f6111e92267cd3e1db485cfd70fb6622382106eef94d90d14d6"
)

var (
	errPilot   = errors.New("Karte oder Regeln entsprechen nicht dem BnG-Pilotprofil.")
	errProfile = errors.New("Das gewählte Regelprofil fehlt oder ist nicht kompatibel.")
	errRules   = errors.New("Die Einstellungen passen nicht zu einer Online-Partie.")
)

type setup struct {
	level          landscape
	options, items []byte
	worms          uint32
	profile        string
}

var itemFields = [...]int{
	0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 14, 16, 17, 18, 19, 20, 21, 22,
	23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 34, 36, 38, 39, 40,
}

func itemData(file []byte) ([]byte, error) {
	if len(file) != 5344 || string(file[16:24]) != "WEPFILE\x00" {
		return nil, errProfile
	}
	data := make([]byte, itemBytes)
	for i := 0; i < 38; i++ {
		for j, offset := range itemFields {
			source := 24 + i*140 + j*4
			target := i*42 + offset
			data[target] = file[source]
			if offset == 12 || offset == 14 || offset == 34 || offset == 36 {
				data[target+1] = file[source+1]
			}
		}
	}
	return data, nil
}

func loadProfile(folder, base string, verified bool) (opts, items []byte, err error) {
	if base == "" || !filepath.IsLocal(base) || strings.ContainsAny(base, "/\\:") {
		return nil, nil, errProfile
	}
	o, err := readFile(filepath.Join(folder, "OPTIONS", base+".opt"), 135)
	if err != nil || len(o) != 135 || string(o[:7]) != "OPTFILE" {
		return nil, nil, errProfile
	}
	w, err := readFile(filepath.Join(folder, "WEAPONS", base+".wep"), 5344)
	if err != nil {
		return nil, nil, errProfile
	}
	if verified && (fmt.Sprintf("%x", sha256.Sum256(o)) != optHash || fmt.Sprintf("%x", sha256.Sum256(w)) != wepHash) {
		return nil, nil, errPilot
	}
	items, err = itemData(w)
	return o[7:], items, err
}

func readPilot(folder string, verified bool) (setup, error) {
	p, err := readRules(folder, "bng", verified)
	if err != nil {
		return p, err
	}
	raw, err := readFile(filepath.Join(folder, "LEVELS", pilotMap), 1<<20)
	if err != nil {
		return p, errors.New("Cups1.lev fehlt im Ordner LEVELS.")
	}
	if verified && fmt.Sprintf("%x", sha256.Sum256(raw)) != mapHash {
		return p, errPilot
	}
	p.level, err = parseLevel(pilotMap, raw)
	p.level.key = pilotMap
	return p, err
}

// An unranked profile is independent of the selected map. Only a ranked
// pilot game additionally requires the verified local Cups1 file.
func readRules(folder, profile string, verified bool) (setup, error) {
	p := setup{profile: profile, worms: 1}
	base := profile
	switch profile {
	case "bng":
		base = pilotProfile
	case "free", "roper":
		base = "WORMS"
	}
	var err error
	p.options, p.items, err = loadProfile(folder, base, verified)
	if err != nil {
		return p, err
	}
	if profile == "roper" {
		// Free-play preset. No automatic rating or rule enforcement.
		p.items[27*42] = 10
		le.PutUint32(p.options[0x34:], ^uint32(0))
		le.PutUint32(p.options[4:], 15)
		le.PutUint32(p.options[0x10:], 0)
	}
	if profile != "bng" {
		return p, nil
	}
	// NativeBngPilot.rules modifies a private copy of the original profile.
	for _, i := range []int{0x5c, 0x64, 0x6c, 0x68, 0x10, 0x58} {
		le.PutUint32(p.options[i:], 0)
	}
	le.PutUint32(p.options, 15)
	le.PutUint32(p.options[4:], 30)
	le.PutUint32(p.options[0x70:], 200)
	for row := 0; row < 38; row++ {
		p.items[row*42] = 0
	}
	p.items[0], p.items[2*42], p.items[26*42], p.items[2*42+22] = 10, 10, 2, 0
	return p, nil
}

// The old protocol carries the rules and inventory, but no profile name.
// Match only immutable settings. The host can vary the clock, health and
// team size independently. This label never authorizes ranked play.
func ruleKey(options, items []byte) [32]byte {
	h := sha256.New()
	h.Write(options[8:0x70])
	h.Write(options[0x74:])
	h.Write(items)
	return [32]byte(h.Sum(nil))
}

func localRules(folder string) map[[32]byte]string {
	_, names := catalog(folder)
	result := make(map[[32]byte]string)
	for _, name := range names {
		if p, err := readRules(folder, name, false); err == nil {
			key := ruleKey(p.options, p.items)
			if _, exists := result[key]; !exists {
				result[key] = name
			}
		}
	}
	return result
}

func (s *Session) updateLabel() {
	if s.cfg.Ranked || len(s.options) != optionsBytes || len(s.items) != itemBytes {
		return
	}
	s.profile = s.labels[ruleKey(s.options, s.items)]
	if s.profile == "" {
		s.profile = "Eigene Regeln"
	}
}

func catalog(folder string) (maps, profiles []string) {
	profiles = []string{"bng", "free", "roper"}
	entries, _ := os.ReadDir(filepath.Join(folder, "OPTIONS"))
	for _, e := range entries {
		name := e.Name()
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		if !e.Type().IsRegular() || !strings.EqualFold(ext, ".opt") || slices.Contains(profiles, base) {
			continue
		}
		if _, err := os.Stat(filepath.Join(folder, "WEAPONS", base+".wep")); err == nil {
			profiles = append(profiles, base)
		}
	}
	entries, _ = os.ReadDir(filepath.Join(folder, "LEVELS"))
	for _, e := range entries {
		if e.Type().IsRegular() && levelName.MatchString(e.Name()) {
			maps = append(maps, e.Name())
		}
	}
	maps = append(maps, "Gulf", "Cheese", "Random")
	return
}

func (s *Session) readSettings(c Settings) (setup, error) {
	if c.Profile == "" {
		c.Profile = "bng"
	}
	if c.Map == "" {
		c.Map = pilotMap
	}
	if !slices.Contains(s.profiles, c.Profile) || !slices.Contains(s.maps, c.Map) {
		return setup{}, errProfile
	}
	p, err := readRules(s.cfg.GameFolder, c.Profile, false)
	if err != nil {
		return p, err
	}
	if c.Reroll && c.Map != "Random" {
		return p, errLevel
	}
	if c.Map == "Random" && s.level.key == "Random" && !c.Reroll {
		// Rule changes must not silently replace a negotiated seed.
		p.level = s.level
	} else {
		p.level, err = loadMap(s.cfg.GameFolder, c.Map)
		if err != nil {
			return p, err
		}
		p.level.key = c.Map
	}
	if err := p.level.checkMedia(s.cfg.GameFolder); err != nil {
		return p, err
	}
	if c.Worms != 0 || c.Health != 0 || c.RoundMinutes != 0 || c.TurnSeconds != 0 {
		if !c.ValidNumbers() {
			return p, errRules
		}
		p.worms = uint32(c.Worms)
		le.PutUint32(p.options[0x70:], uint32(c.Health))
		le.PutUint32(p.options[4:], uint32(c.TurnSeconds))
		le.PutUint32(p.options, uint32(c.RoundMinutes))
	}
	if s.cfg.MultiTeam && p.worms > 4 {
		return p, errFourSize
	}
	return p, checkOptions(p.options)
}

func checkOptions(o []byte) error {
	if len(o) != optionsBytes {
		return errRules
	}
	stock := int32(le.Uint32(o[0x58:]))
	hp := le.Uint32(o[0x70:])
	if (stock != 0 && stock != -23) || hp < 1 || hp > 1000 || le.Uint32(o) > 120 || le.Uint32(o[4:]) < 1 || le.Uint32(o[4:]) > 120 {
		return errRules
	}
	return nil
}

func (s *Session) validateRules() error {
	if s.cfg.MultiTeam && s.slots[3] > 4 {
		return errFourSize
	}
	if err := checkOptions(s.options); err != nil {
		return err
	}
	if s.cfg.ManualRoper && (len(s.items) != itemBytes ||
		ruleKey(s.options, s.items) != ruleKey(s.pilot.options, s.pilot.items)) {
		return errors.New("Diese Begegnung erfordert das Roper-Regelprofil.")
	}
	if s.cfg.Ranked && (!s.pilot.level.same(s.level.Terrain) || s.slots[3] != s.pilot.worms ||
		!bytes.Equal(s.pilot.options, s.options) || !bytes.Equal(s.pilot.items, s.items)) {
		return errPilot
	}
	return nil
}

func (s *Session) apply(p setup) {
	s.level = p.level
	s.preview = preview(p.level.Terrain)
	s.options, s.items = p.options, p.items
	s.profile = p.profile
	s.slots[3] = p.worms
}

// Configure is available only to the host before the start check.
// A changed rule set is always sent as a complete snapshot.
func (s *Session) Configure(c Settings) error {
	if !s.cfg.Hosting || s.cfg.Ranked || s.stage != forming {
		return errors.New("Die Einstellungen sind für diese Partie gesperrt.")
	}
	if c.Map == "" {
		c.Map = s.level.key
	}
	if c.Profile == "" {
		c.Profile = s.profile
	}
	if c.Reroll && c.Profile == s.profile && c.Worms == 0 && c.Health == 0 && c.TurnSeconds == 0 && c.RoundMinutes == 0 {
		current := s.Snapshot()
		c.Worms, c.Health, c.TurnSeconds, c.RoundMinutes = current.Worms, current.Health, current.TurnSeconds, current.RoundMinutes
	}
	p, err := s.readSettings(c)
	if err != nil {
		return err
	}
	s.apply(p)
	s.notice = ""
	if s.guest.id != 0 {
		if err := s.send(s.guest.id, s.settingsPackets()...); err != nil {
			return s.fail(err)
		}
		if err := s.setupChanged(); err != nil {
			return s.fail(err)
		}
	}
	return nil
}

// PreviewMask renders a verified local IMG without changing the terrain
// negotiated with the other player.
func PreviewMask(img []byte) string {
	return preview(Terrain{Grafitti: img})
}

// Display a downscaled occupancy map only if the actual mask is available.
func preview(t Terrain) string {
	if len(t.Grafitti) != imgHeader+maskBytes {
		return ""
	}
	b := t.Grafitti[imgHeader:]
	const step = 6
	im := image.NewPaletted(image.Rect(0, 0, Width/step, Height/step), color.Palette{
		color.RGBA{39, 92, 139, 255}, color.RGBA{252, 209, 79, 255},
	})
	for y := 0; y < Height; y += step {
		for x := 0; x < Width; x += step {
			k := y*Width + x
			im.SetColorIndex(x/step, y/step, (b[k/8]>>(k&7))&1)
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, im) != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
