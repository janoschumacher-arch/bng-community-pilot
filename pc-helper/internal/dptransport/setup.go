package dptransport

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"bngpilot/pc-helper/internal/w2file"
)

//go:generate i686-w64-mingw32-gcc -Wall -Wextra -Werror -std=c11 -Os -s -Wl,--no-insert-timestamp ../../native/pregame/main.c -o helper/bng-pregame.exe -lole32 -ldplayx

// The README keeps builds without a cross compiler usable in classic mode.
// Never embed locally installed game files or test copies of Worm2NAT.
//
//go:embed helper/bng-pregame.*
var executable embed.FS

const (
	helperName        = "bng-pregame.exe"
	providerName      = "dpwsockx.dll"
	configName        = "Worm2NAT.ini"
	installedProvider = "e7d9a63e45c2d7608468c57bd56a9a857663e7b23276d9c6cb5ae26d035c80f3"
	fixtureProvider   = "79697561b3a623b654ea50848d9d1bfe58bd57786783a87e3d5a9094098d228b"
	roundApp          = "89afe681-e97b-11d0-805f-444553540000"
	setupApp          = "F6AE4681-ACF0-11D1-BB5E-00A0C9446C45"
	multiTeamApp      = "3498EFE8-6CD6-4FA2-AA20-9235BB35FFDF"
	trioApp           = "170C5769-18A7-4F80-8A06-5B14C036E3AD"
	fourApp           = "397E3CD8-A72E-4995-BB5D-6CC26C86ED18"
	fiveApp           = "581D0DF7-F78C-4538-9025-7CDF614C41AB"
	sixApp            = "BB0DF8B4-6E95-4F50-8F9C-BFA9FBB4D59A"
)

var (
	errInstall    = errors.New("Der geprüfte Worm2NAT-Provider der lokalen Worms-2-Plus-Installation fehlt oder hat eine unbekannte Version.")
	errClassicLAN = errors.New("Worms 2 ist möglicherweise noch im LAN-Modus. Beende die LAN-Partie und schließe das klassische Menü. Warte kurz und versuche es erneut. Bleibt der Hinweis, prüfe unter „Einstellungen“ den Worms-2-Spielordner. Lass die LAN-Sicherung unverändert.")
	errStage      = errors.New("Die private Spielvorbereitung konnte nicht eingerichtet werden.")
	errBuild      = errors.New("Der DirectPlay-Helfer fehlt. Installiere das vollständige Paket erneut.")
	errPlatform   = errors.New("Die DirectPlay-Vorbereitung benötigt Windows.")
)

func serverAddress(server string) string {
	switch server {
	case "FRAG_NET":
		return "master.frag-net.com"
	case "NETWORKS_333":
		return "worms2.333networks.com"
	case "LOOPBACK":
		return "127.0.0.1"
	}
	return ""
}

var cp1252 = func() map[rune]byte {
	table := make(map[rune]byte)
	for i := 32; i < 256; i++ {
		r := []rune(w2file.Decode([]byte{byte(i)}))[0]
		if r != unicode.ReplacementChar && !unicode.IsControl(r) {
			table[r] = byte(i)
		}
	}
	return table
}()

func encodeField(field []byte, text string) bool {
	pos := 0
	for _, r := range text {
		b, ok := cp1252[r]
		if !ok || pos >= len(field)-1 {
			return false
		}
		field[pos] = b
		pos++
	}
	return true
}

const (
	hostFlag byte = 1 << iota
	multiTeamFlag
	teamEditFlag
	trioFlag
	fourFlag
	fiveFlag
	sixFlag
)

// Group flags are mutually exclusive with each other and all older modes.
// A three-player session always keeps its original Trio handshake.
func groupSize(feature byte) int {
	switch feature {
	case fourFlag:
		return 4
	case fiveFlag:
		return 5
	case sixFlag:
		return 6
	}
	return 0
}

func setupApplication(flags byte) (string, error) {
	switch flags &^ hostFlag {
	case 0, teamEditFlag:
		return setupApp, nil
	case multiTeamFlag, multiTeamFlag | teamEditFlag:
		return multiTeamApp, nil
	case trioFlag:
		return trioApp, nil
	case fourFlag:
		return fourApp, nil
	case fiveFlag:
		return fiveApp, nil
	case sixFlag:
		return sixApp, nil
	default:
		return "", errors.New("Die gewählten Vorbereitungsmodi lassen sich nicht kombinieren.")
	}
}

func makeSettings(c Config, binary *[52]byte) ([]byte, error) {
	clear(binary[:])
	address := serverAddress(c.Server)
	if address == "" {
		return nil, errors.New("Wähle einen unterstützten Lobbyserver.")
	}
	if c.Nickname == "" || strings.TrimSpace(c.Nickname) != c.Nickname ||
		strings.ContainsAny(c.Nickname, "'\"") || !encodeField(binary[1:18], c.Nickname) {
		return nil, errors.New("Der Relay-Spielername benötigt 1–16 Zeichen in Windows-1252 ohne Anführungszeichen.")
	}
	if c.Hosting {
		binary[0] = hostFlag
	} else if c.RelayHost == "" || strings.TrimSpace(c.RelayHost) != c.RelayHost ||
		!encodeField(binary[18:35], c.RelayHost) {
		return nil, errors.New("Das Relay-Ziel dieser Partie ist ungültig.")
	}
	if c.MultiTeam {
		binary[0] |= multiTeamFlag
	}
	if c.TeamEdit {
		binary[0] |= teamEditFlag
	}
	if c.Trio {
		binary[0] |= trioFlag
	}
	switch c.GroupSize {
	case 0:
	case 4:
		binary[0] |= fourFlag
	case 5:
		binary[0] |= fiveFlag
	case 6:
		binary[0] |= sixFlag
	default:
		return nil, errors.New("Für diese Aufstellung sind vier, fünf oder sechs Spieler möglich.")
	}
	if _, err := setupApplication(binary[0]); err != nil {
		return nil, err
	}
	if !encodeField(binary[35:], c.Password) {
		return nil, errors.New("Das Spielpasswort darf höchstens 16 Zeichen in Windows-1252 enthalten.")
	}
	return providerSettings(address, binary), nil
}

// Credentials travel over stdin only, never via command line or INI.
func providerSettings(address string, binary *[52]byte) []byte {
	ini := []byte("[Settings]\r\nEnabled=1\r\nEnableConsole=0\r\nLogToFile=0\r\nLastServerIP=" + address + "\r\nUsername=")
	ini = append(ini, bytes.TrimRight(binary[1:18], "\x00")...)
	return append(ini, '\r', '\n')
}

// The classic LAN launcher publishes session.json only after backing up
// the provider, before switching to IPX. The optional second DLL alone
// is part of a normal installation. Use metadata only, never open a backup,
// parse the session record, follow a link or attempt to restore anything.
func classicLANSession(folder string, lstat func(string) (os.FileInfo, error)) bool {
	dir := filepath.Join(folder, ".worms2-lan-sitzung")
	for _, path := range []string{folder, dir} {
		if info, err := lstat(path); err != nil || info.Mode().Type() != os.ModeDir {
			return false
		}
	}
	for _, name := range []string{"session.json", "provider.original"} {
		info, err := lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

// The guest enumerates the application from DPSESSIONDESC2. The host instead
// registers the provider's built-in round GUID, so select the same pregame
// application for its private copy before the two peers meet.
// Like NativeRoundSetup.selectPregameApplication, change only the GUID literal in
// a verified private image. The installation and the round copy stay untouched.
func prepareProvider(folder string, flags byte) ([]byte, error) {
	app, err := setupApplication(flags)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(folder) || len(filepath.VolumeName(folder)) != 2 {
		return nil, errInstall
	}
	if classicLANSession(folder, os.Lstat) {
		return nil, errClassicLAN
	}
	name := filepath.Join(folder, providerName)
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != 131072 {
		return nil, errInstall
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, errInstall
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 131073))
	if err != nil {
		return nil, errInstall
	}
	digest := sha256.Sum256(data)
	switch hex.EncodeToString(digest[:]) {
	case installedProvider, fixtureProvider:
	default:
		return nil, errInstall
	}
	if bytes.Count(data, []byte(roundApp)) != 1 || len(roundApp) != len(app) {
		return nil, errInstall
	}
	copy(data[bytes.Index(data, []byte(roundApp)):], app)
	return data, nil
}

// Unavailable distinguishes a missing desktop helper from a problem with
// an installation. Replacing game files cannot fix the former.
func Unavailable(err error) bool { return errors.Is(err, errBuild) || errors.Is(err, errPlatform) }

// CheckProvider applies the pregame allowlist to an unmodified installation or
// staged round. Always read the file again, including just before game launch.
// prepareProvider patches only the returned in-memory copy, discarded here.
func CheckProvider(folder string) error {
	_, err := prepareProvider(folder, 0)
	return err
}

// CheckInstallation is read-only and makes no connection.
func CheckInstallation(folder string) error {
	if runtime.GOOS != "windows" {
		return errPlatform
	}
	if _, err := executable.ReadFile("helper/" + helperName); err != nil {
		return errBuild
	}
	return CheckProvider(folder)
}

func stage(folder string, settings []byte, flags byte) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errPlatform
	}
	helper, err := executable.ReadFile("helper/" + helperName)
	if err != nil {
		return "", errBuild
	}
	provider, err := prepareProvider(folder, flags)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "BnG-Vorbereitung-")
	if err != nil {
		return "", errStage
	}
	for name, data := range map[string][]byte{providerName: provider, configName: settings, helperName: helper} {
		if os.WriteFile(filepath.Join(dir, name), data, 0600) != nil {
			clean(dir)
			return "", errStage
		}
	}
	return dir, nil
}

func clean(dir string) error {
	for _, name := range []string{providerName, configName, helperName} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	if os.Remove(dir) != nil {
		return errors.New("Der private Vorbereitungsordner konnte nicht vollständig entfernt werden.")
	}
	return nil
}
