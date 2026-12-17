package gamepath

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"testing"
)

func TestRegistryHints(t *testing.T) {
	for _, tc := range []struct {
		key, sub, field, title, location, value, want string
	}{
		{gog, "100", "gameName", "Worms 2", "Path", `D:\Old games\Custom`, `D:\Old games\Custom`},
		{gog, "Worms2", "", "", "exe", `D:\GOG Games\Worms 2\worms2.exe`, `D:\GOG Games\Worms 2`},
		{gog, "102", "gameName", "Other game", "Path", `D:\Library\Other`, ""},
		{uninstall, "{id}", "DisplayName", "Worms 2 Plus", "InstallLocation", `"D:\Games\W2"`, `D:\Games\W2`},
		{uninstall, "Worms 2_is1", "", "", "DisplayIcon", `"C:\Games\W2\Icon.exe",0`, `C:\Games\W2`},
		{uninstall, "{id}", "DisplayName", "Worms 20", "InstallLocation", `D:\Games\W20`, ""},
		{uninstall, "{id}", "DisplayName", "Worms 2", "InstallLocation", `..\relative`, ""},
		{"", "", "", "", "InstallPath", `C:\Team17\Worms2`, `C:\Team17\Worms2`},
	} {
		values := map[string]string{tc.field: tc.title, tc.location: tc.value}
		got := gamePaths(tc.key, tc.sub, func(key string) string { return values[key] })
		if tc.want == "" && len(got) > 0 || tc.want != "" && !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s %s: got %v, want %q", tc.key, tc.sub, got, tc.want)
		}
	}
}

func TestDiscoveryFixedRootsAndDeduplication(t *testing.T) {
	want := []string{`C:\Program Files (x86)\GOG Galaxy\Games\Worms 2`, `D:\GOG Games\Worms 2`, `D:\Spiele\Worms 2 Plus`, `E:\Custom\Existing`, `E:\Apps\Team17\Worms2`}
	dirs := map[string]bool{}
	for _, p := range want {
		dirs[strings.ToLower(p)] = true
		dirs[strings.ToLower(filepath.Dir(p))] = true
	}
	dirs[`c:\windows\other\worms2`] = true // never searched recursively
	got := find([]string{want[3], strings.ToUpper(want[3]), `D:\Missing`}, []string{`C:\`, `D:\`}, []string{`E:\Apps`}, nil, func(path string) bool { return dirs[strings.ToLower(path)] })
	sort.Strings(want)
	sort.Strings(got)
	if !slices.Equal(want, got) {
		t.Fatalf("candidates %v", got)
	}
}

func TestLocalPathDoesNotFollowRedirects(t *testing.T) {
	for _, path := range []string{`\\server\share\Worms2`, `\\?\UNC\server\share`, `\\.\C:\Games`, `C:Games`, `C:\Games\NUL`, `C:\..\game`, `C:\w2:stream`, `Z:\mapped`, `C:\Games.\W2`} {
		if localPath(path, func(drive string) bool { return drive == `C:\` }, func(*uint16) (uint32, error) {
			t.Fatalf("must not inspect %s", path)
			return 0, nil
		}) {
			t.Errorf("accepted %q", path)
		}
	}
	for _, flag := range []uint32{syscall.FILE_ATTRIBUTE_REPARSE_POINT, fileAttributeOffline} {
		checks := 0
		if localPath(`C:\Games\Jump\Child`, func(string) bool { return true }, func(*uint16) (uint32, error) {
			checks++
			if checks == 2 {
				return flag, nil
			}
			return 0, nil
		}) || checks != 2 {
			t.Errorf("followed redirect %d", flag)
		}
	}
}

func TestOnlyImmediateGameCollections(t *testing.T) {
	home := t.TempDir()
	docs := filepath.Join(home, "Documents")
	one := filepath.Join(docs, "Collection", "Games", "Worms 2")
	for _, path := range []string{one, filepath.Join(docs, "Collection", "Nested", "Games", "Worms 2"), filepath.Join(docs, "OneDrive", "Games", "Worms 2")} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	found := find(nil, nil, nil, userParents(home), func(path string) bool {
		if !IsLocal(path) {
			return false
		}
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	})
	if !slices.Equal(found, []string{one}) {
		t.Fatalf("expected one local game collection, got %v", found)
	}
}
