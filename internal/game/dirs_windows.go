package game

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// installDirs lists folders the game may be in, existing or not.
func installDirs() []string {
	data := cmp.Or(os.Getenv("ProgramData"), `C:\ProgramData`)
	dirs := steamDirs(steamRoots())
	dirs = append(dirs, epicDirs(filepath.Join(data, "Epic"))...)
	for _, drive := range drives() {
		dirs = append(dirs, driveDirs(drive)...)
	}
	return dirs
}

// driveDirs lists where the stores' default folders would be on a drive.
func driveDirs(drive string) []string {
	var dirs []string
	for _, programs := range []string{"", "Program Files", "Program Files (x86)", "Games"} {
		base := filepath.Join(drive, programs)
		dirs = append(dirs,
			filepath.Join(base, "Epic Games", "DeadByDaylight"),
			filepath.Join(base, "DeadByDaylight"),
			steamDir(filepath.Join(base, "Steam")),
			steamDir(filepath.Join(base, "SteamLibrary")))
	}
	xbox := []string{"XboxGames"}
	if data, err := os.ReadFile(filepath.Join(drive, ".GamingRoot")); err == nil {
		xbox = append(xbox, gamingRoots(data)...)
	}
	for _, dir := range xbox {
		dirs = append(dirs, filepath.Join(drive, dir, "Dead by Daylight"))
	}
	return dirs
}

// drives lists the roots of the fixed drives.
func drives() []string {
	var roots []string
	mask, _ := windows.GetLogicalDrives()
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		name, err := windows.UTF16PtrFromString(root)
		if err == nil && windows.GetDriveType(name) == windows.DRIVE_FIXED {
			roots = append(roots, root)
		}
	}
	return roots
}

// gamingRoots reads a drive's .GamingRoot, where the Xbox app keeps its game
// folders: "RGBX", their number, and their names in UTF-16, each ending in 0.
func gamingRoots(data []byte) []string {
	if len(data) < 8 || string(data[:4]) != "RGBX" {
		return nil
	}
	var text []uint16
	for rest := data[8:]; len(rest) >= 2; rest = rest[2:] {
		text = append(text, binary.LittleEndian.Uint16(rest))
	}
	ends := func(r rune) bool { return r == 0 }
	return strings.FieldsFunc(string(utf16.Decode(text)), ends)
}

func steamDir(library string) string {
	return filepath.Join(library, "steamapps", "common", "Dead by Daylight")
}

// steamDirs lists the game's folder in Steam's own and its other libraries.
func steamDirs(roots []string) []string {
	var dirs []string
	for _, root := range roots {
		dirs = append(dirs, steamDir(root))
		data, _ := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf"))
		for _, m := range libraryPath.FindAllSubmatch(data, -1) {
			dirs = append(dirs, steamDir(strings.ReplaceAll(string(m[1]), `\\`, `\`)))
		}
	}
	return dirs
}

var libraryPath = regexp.MustCompile(`"path"\s+"([^"]+)"`)

// steamRoots asks the registry where Steam is.
func steamRoots() []string {
	var roots []string
	for _, at := range []struct {
		key         registry.Key
		path, value string
	}{
		{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"},
	} {
		key, err := registry.OpenKey(at.key, at.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if root, _, err := key.GetStringValue(at.value); err == nil && root != "" {
			roots = append(roots, filepath.Clean(root))
		}
		key.Close()
	}
	return roots
}

// epicDirs lists the install folders the Epic Games Launcher knows of, from
// its list of them and from the manifest of each.
func epicDirs(epic string) []string {
	type install struct{ InstallLocation string }
	var installs []install

	var list struct{ InstallationList []install }
	if data, err := os.ReadFile(filepath.Join(epic, "UnrealEngineLauncher", "LauncherInstalled.dat")); err == nil &&
		json.Unmarshal(data, &list) == nil {
		installs = list.InstallationList
	}
	manifests := filepath.Join(epic, "EpicGamesLauncher", "Data", "Manifests")
	files, _ := os.ReadDir(manifests)
	for _, file := range files {
		var in install
		if data, err := os.ReadFile(filepath.Join(manifests, file.Name())); err == nil && json.Unmarshal(data, &in) == nil {
			installs = append(installs, in)
		}
	}

	// Every game's folder is worth a look: the player can have renamed it.
	var dirs []string
	for _, in := range installs {
		if in.InstallLocation != "" {
			dirs = append(dirs, filepath.Clean(in.InstallLocation))
		}
	}
	return dirs
}
