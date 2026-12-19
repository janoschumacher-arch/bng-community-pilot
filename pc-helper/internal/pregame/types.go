// Package pregame implements the original two-player Worms 2 negotiation.
// A Session represents one attempt. Its owner serializes calls and supplies
// a DirectPlay endpoint and a terrain generator for the selected installation.
package pregame

type Config struct {
	GameFolder      string
	Nickname        string
	Nation          int // zero keeps the original DirectPlay flag
	Opponent        string
	Address         string
	Hosting         bool
	Ranked          bool
	ManualRoper     bool
	MultiTeam       bool // two teams per player, separate DirectPlay application
	TeamEdit        bool // Advertised by this host or recognized on the chosen offer.
	GuestManagement bool // Allow direct guest dismissal in free single-team duels.
	ConfirmSetup    bool // Offer guest consent and setup chat after negotiating TeamEdit.
	ID              uint32
	Send            func(player uint32, data []byte) error
	Generate        func(Terrain) ([]byte, error)
	Settings        Settings
	// TrioPreflight optionally rechecks local launch conditions once, just
	// before this guest's acknowledgement or the host's first release.
	TrioPreflight func() error
}

// Settings selects the local host's map and rule profile. When all numeric
// fields are zero the profile supplies its defaults.
type Settings struct {
	Map          string `json:"map"`
	Reroll       bool   `json:"reroll,omitempty"`
	Profile      string `json:"profile"`
	Worms        int    `json:"worms"`
	Health       int    `json:"health"`
	TurnSeconds  int    `json:"turnSeconds"`
	RoundMinutes int    `json:"roundMinutes"`
}

// Terrain contains inputs for the original generator. Grafitti is either
// absent or an IMG file including its 15-byte header.
type Terrain struct {
	Theme     string
	Water     string
	Seed      int
	Variation int
	A         int
	B         int
	C         int
	Grafitti  []byte
}

// Round is handed off once, only after all participants have prepared their terrain.
type Round struct {
	Game    []byte
	Land    []byte
	Hosting bool
	Host    string
	Guest   string
	Trio    *TrioRound
	Group   *GroupRound
}

type TrioSeat struct {
	Name  string `json:"name"`
	Team  string `json:"team"`
	Ready bool   `json:"ready"`
}

type SetupMessage struct {
	ID     uint32 `json:"id"`
	Sender string `json:"sender"`
	Text   string `json:"text"`
}

// TeamDetail is a local choice in the same order as Teams. It never enters
// the lobby, portal or DirectPlay protocol.
type TeamDetail struct {
	Name   string   `json:"name"`
	Speech string   `json:"speech"`
	Worms  []string `json:"worms"`
}

type Snapshot struct {
	Status          string         `json:"status"`
	Host            string         `json:"host"`
	Guest           string         `json:"guest"`
	HostTeam        string         `json:"hostTeam"`
	GuestTeam       string         `json:"guestTeam"`
	Trio            bool           `json:"trio"`
	GroupSize       int            `json:"groupSize,omitempty"`
	Seats           []TrioSeat     `json:"seats"`
	Seat            int            `json:"seat"`
	MultiTeam       bool           `json:"multiTeam,omitempty"`
	HostTeams       []string       `json:"hostTeams,omitempty"`
	GuestTeams      []string       `json:"guestTeams,omitempty"`
	Map             string         `json:"map"`
	MapKey          string         `json:"mapKey"`
	CanStart        bool           `json:"canStart"`
	CanChoose       bool           `json:"canChoose"`
	CanChangeTeam   bool           `json:"canChangeTeam"`
	CanReleaseTeam  bool           `json:"canReleaseTeam"`
	TeamRevision    uint32         `json:"teamRevision,omitempty"`
	CanDismissGuest bool           `json:"canDismissGuest"`
	DismissingGuest bool           `json:"dismissingGuest"`
	CanSetDoor      bool           `json:"canSetDoor"`
	DoorClosed      bool           `json:"doorClosed"`
	DoorRevision    uint32         `json:"doorRevision,omitempty"`
	ConfirmSetup    bool           `json:"confirmSetup"`
	SetupGeneration uint32         `json:"setupGeneration"`
	ReadyRevision   uint32         `json:"readyRevision"`
	GuestReady      bool           `json:"guestReady"`
	CanReady        bool           `json:"canReady"`
	CanTalk         bool           `json:"canTalk"`
	SetupChat       []SetupMessage `json:"setupChat"`
	Starting        bool           `json:"starting"`
	Hosting         bool           `json:"hosting"`
	Teams           []string       `json:"teams"`
	TeamDetails     []TeamDetail   `json:"teamDetails,omitempty"`
	Profiles        []string       `json:"profiles"`
	Defaults        []Settings     `json:"defaults,omitempty"`
	Maps            []string       `json:"maps"`
	Preview         string         `json:"preview"`
	Profile         string         `json:"profile"`
	CanConfigure    bool           `json:"canConfigure"`
	Worms           int            `json:"worms"`
	Health          int            `json:"health"`
	TurnSeconds     int            `json:"turnSeconds"`
	RoundMinutes    int            `json:"roundMinutes"`
}
