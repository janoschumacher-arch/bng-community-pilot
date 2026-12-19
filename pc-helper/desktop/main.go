package main

import (
	"context"
	"embed"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"bngpilot/pc-helper/desktop/logsafe"
	"bngpilot/pc-helper/internal/clientapp"
	"bngpilot/pc-helper/internal/library"
	"bngpilot/pc-helper/internal/netmenu"
	"bngpilot/pc-helper/internal/portal"
	"bngpilot/pc-helper/internal/secure"
	"bngpilot/pc-helper/internal/session"
)

//go:embed all:frontend/dist
var assets embed.FS

var wailsRun = wails.Run

// Bridge is the only object visible to JavaScript. Only public views are
// returned. Neither league credentials nor guest tokens are ever bound.
type Bridge struct {
	free       freeBoard
	controller *clientapp.Controller
	network    *netmenu.Menu
	stateDir   string
	livePortal bool
	diag       pilotDiagnostics
	language   string

	picker sync.Mutex
	mu     sync.RWMutex
	ctx    context.Context
	draft  *draftPreview
}

func (b *Bridge) Snapshot() clientapp.Snapshot { return b.controller.Snapshot() }
func (b *Bridge) Network(cmd netmenu.Command) netmenu.Snapshot {
	return b.network.Do(cmd)
}

func (b *Bridge) networkUpdate(s netmenu.Snapshot) {
	b.observeNetwork(s)
	b.observeFreePlay(s)
	b.mu.RLock()
	ctx := b.ctx
	b.mu.RUnlock()
	if ctx != nil {
		wailsruntime.EventsEmit(ctx, "network:snapshot", s)
	}
}
func (b *Bridge) Restore() clientapp.Snapshot { return b.controller.Restore() }
func (b *Bridge) Login(accessCode string) clientapp.Snapshot {
	return b.controller.Login(accessCode)
}
func (b *Bridge) Logout() clientapp.Snapshot           { return b.controller.Logout() }
func (b *Bridge) Rematch(id string) clientapp.Snapshot { return b.controller.Rematch(id) }
func (b *Bridge) LinkedRematch(id string, bestOf int, accountRevision uint64) clientapp.Snapshot {
	return b.controller.LinkedRematch(id, bestOf, accountRevision)
}
func (b *Bridge) Refresh() clientapp.Snapshot {
	return b.controller.Refresh()
}
func (b *Bridge) PollHome(revision uint64) int {
	if b.network != nil && b.network.Snapshot().Phase != "idle" {
		return 0
	}
	return b.controller.PollHome(revision)
}
func (b *Bridge) PollDetail(revision uint64, action, id string) clientapp.DetailReply {
	if b.network != nil && b.network.Snapshot().Phase != "idle" {
		return clientapp.DetailReply{}
	}
	return b.controller.PollDetail(revision, action, id)
}
func (b *Bridge) CreateMatch(opponent, mode, server, room string) clientapp.Snapshot {
	return b.controller.CreateMatch(opponent, mode, server, room)
}
func (b *Bridge) CreateBestOfThree(opponent, mode, server, room string, accountRevision uint64) clientapp.Snapshot {
	return b.controller.CreateBestOfThree(opponent, mode, server, room, accountRevision)
}
func (b *Bridge) CreateFriendly(opponent, mode, server, room string, bestOf int, accountRevision uint64) clientapp.Snapshot {
	return b.controller.CreateFriendly(opponent, mode, server, room, bestOf, accountRevision)
}
func (b *Bridge) ClaimHost(matchID string) clientapp.Snapshot {
	return b.controller.ClaimHost(matchID)
}
func (b *Bridge) ClaimSeriesHost(id string, accountRevision uint64) clientapp.Snapshot {
	return b.controller.ClaimSeriesHost(id, accountRevision)
}
func (b *Bridge) Decision(matchID, action, state string, accountRevision uint64) clientapp.Snapshot {
	// Cancellation has no result. Both result actions require the exact
	// reports shown at the time of the player's explicit choice.
	if action != portal.DecisionCancel {
		return b.controller.ReviewGuest(matchID, action, clientapp.GuestReview{})
	}
	return b.controller.CancelGuest(matchID, state, accountRevision)
}
func (b *Bridge) ReviewGuest(matchID, action string, shown clientapp.GuestReview) clientapp.Snapshot {
	return b.controller.ReviewGuest(matchID, action, shown)
}
func (b *Bridge) StartSeek(request clientapp.OwnSeekRequest) clientapp.Snapshot {
	return b.controller.ChangeOwnSeek(request, false)
}
func (b *Bridge) StopSeek(request clientapp.OwnSeekRequest) clientapp.Snapshot {
	return b.controller.ChangeOwnSeek(request, true)
}
func (b *Bridge) AcceptSeek(host string, seek clientapp.SeekView, allowLegacy bool) clientapp.Snapshot {
	return b.controller.AcceptSeek(host, seek, allowLegacy)
}
func (b *Bridge) SetRuntimeConfig(_ string, gameFolder string) clientapp.Snapshot {
	b.LibraryCancelPreview()
	return b.controller.SetRuntimeConfig("", gameFolder)
}
func (b *Bridge) DetectGameFolder() clientapp.Snapshot {
	b.LibraryCancelPreview()
	return b.controller.DetectGameFolder()
}
func (b *Bridge) StartGame() clientapp.Snapshot {
	// A separate launcher would bypass the Community client's lobby guard.
	s := b.controller.Snapshot()
	s.Error = "Der klassische Online-Wrapper ist in Community deaktiviert."
	return s
}
func (b *Bridge) StartObservation(matchID string) clientapp.Snapshot {
	return b.controller.StartObservation(matchID)
}
func (b *Bridge) CancelObservation() clientapp.Snapshot {
	return b.controller.CancelObservation()
}
func (b *Bridge) ConfirmHostWaiting(matchID string) clientapp.Snapshot {
	return b.controller.ConfirmHostWaiting(matchID)
}

// OpenMatch is the only browser-opening bridge command. The controller builds
// the URL solely from its already validated, configured portal and a UUID.
func (b *Bridge) OpenMatch(matchID string) clientapp.Snapshot {
	return b.controller.OpenMatch(matchID, func(url string) error {
		b.mu.RLock()
		ctx := b.ctx
		b.mu.RUnlock()
		if ctx == nil {
			return context.Canceled
		}
		wailsruntime.BrowserOpenURL(ctx, url)
		return nil
	})
}

func (b *Bridge) publish(snapshot clientapp.Snapshot) {
	b.observeClient(snapshot)
	b.mu.RLock()
	ctx := b.ctx
	b.mu.RUnlock()
	if ctx != nil {
		wailsruntime.EventsEmit(ctx, "client:snapshot", snapshot)
	}
}

func (b *Bridge) startup(ctx context.Context) {
	wailsruntime.EventsOn(ctx, "network:attention", networkAttention())
	wailsruntime.EventsOn(ctx, "client:language", b.setLanguage)
	b.mu.Lock()
	b.ctx = ctx
	b.mu.Unlock()
	// The renderer restores the session after loading the user's startup preference.
}

func protectRound(phase string) bool {
	switch phase {
	case "starting", "playing", "finishing":
		return true
	}
	return false
}

func (b *Bridge) beforeClose(ctx context.Context) bool {
	if b.network == nil || !protectRound(b.network.Snapshot().Phase) {
		return false
	}
	b.showPlaying(ctx)
	return true
}

func (b *Bridge) shutdown() {
	b.mu.Lock()
	b.ctx = nil
	b.mu.Unlock()
	b.LibraryCancelPreview()
	if b.network != nil {
		b.network.Close()
		b.closeFreePlay()
	}
	b.stopDiagnostics()
	b.controller.Close()
}

const (
	livePortalURL = "https://worms2.jajobeja.cloud"
	pilotVersion  = "0.2.85"
	pilotBuild    = "P4"
	pilotTitle    = "BnG Community · Pilot " + pilotVersion + " · " + pilotBuild
)

func desktopEnvironment(args ...string) (string, string, error) {
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) || len(filepath.VolumeName(root)) != 2 {
		return "", "", errors.New("Community requires a local Windows profile.")
	}
	dir := filepath.Join(root, "BnG-Pilot", "Community-Pilot")
	port := os.Getenv("BNG_COMMUNITY_PORT")
	if len(args) == 0 {
		// A forgotten fixture setting must never turn a test into a public session.
		for _, v := range os.Environ() {
			key, _, _ := strings.Cut(strings.ToUpper(v), "=")
			if strings.HasPrefix(key, "BNG_") {
				return "", "", errors.New("Remove BnG test settings before starting Community or use --local.")
			}
		}
		return livePortalURL, filepath.Join(dir, "Live"), nil
	}
	if len(args) != 1 || args[0] != "--local" {
		return "", "", errors.New("Start Community without arguments. Only --local is supported for isolated tests.")
	}
	if port == "" {
		port = strings.TrimPrefix(portal.DefaultPortal, "http://127.0.0.1:")
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
		return "", "", errors.New("BNG_COMMUNITY_PORT must be a local port from 1 to 65535.")
	}
	return "http://127.0.0.1:" + port, filepath.Join(dir, "Local-"+port), nil
}

func runDesktop(args ...string) error {
	portalAddress, stateDir, err := desktopEnvironment(args...)
	if err != nil {
		return err
	}
	keeper := secure.NewKeeper(filepath.Join(stateDir, "session.bin"))
	bridge := &Bridge{stateDir: stateDir, livePortal: portalAddress == livePortalURL}
	controller, err := clientapp.New(context.Background(), clientapp.Options{
		Portal:     portalAddress,
		Store:      session.New(keeper),
		Protection: keeper.Kind(),
		OnSnapshot: bridge.publish,
		Runtime:    clientapp.RuntimeOptions{StateDir: stateDir},
	})
	if err != nil {
		return err
	}
	bridge.controller = controller
	defer controller.Close()
	bridge.free.client, err = portal.NewClient(portalAddress)
	if err != nil {
		return err
	}
	bridge.startDiagnostics()
	defer bridge.stopDiagnostics()
	menu := netmenu.Local
	if bridge.livePortal {
		menu = netmenu.New
	}
	bridge.network = menu(netmenu.Options{Controller: controller, StateDir: stateDir, Apply: library.Apply, Publish: bridge.networkUpdate})
	defer bridge.network.Close()

	return wailsRun(&options.App{
		Title:            pilotTitle,
		Width:            1240,
		Height:           780,
		MinWidth:         440,
		MinHeight:        620,
		BackgroundColour: &options.RGBA{R: 46, G: 26, B: 6, A: 1},
		AssetServer:      &assetserver.Options{Assets: assets},
		// The Go WebView2 loader clears WEBVIEW2_USER_DATA_FOLDER. Pin the
		// browser to the same profile as the session, including local fixtures.
		Windows:        &windows.Options{WebviewUserDataPath: filepath.Join(stateDir, "WebView2")},
		Logger:         logsafe.New(io.Discard),
		ErrorFormatter: logsafe.UIErrorFormatter,
		OnStartup:      bridge.startup,
		OnBeforeClose:  bridge.beforeClose,
		OnShutdown:     func(context.Context) { bridge.shutdown() },
		Bind:           []interface{}{bridge},
	})
}

func main() {
	if err := runDesktop(os.Args[1:]...); err != nil {
		fatalDesktop(err)
	}
}
