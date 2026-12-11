package game

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	install(t, path)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSteamDirs(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"),
		"\"libraryfolders\"\n{\n\t\"0\"\n\t{\n\t\t\"path\"\t\t\"D:\\\\Steam Games\"\n\t}\n}\n")
	want := []string{steamDir(root), `D:\Steam Games\steamapps\common\Dead by Daylight`}
	if got := steamDirs([]string{root}); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestEpicDirs(t *testing.T) {
	epic := t.TempDir()
	write(t, filepath.Join(epic, "UnrealEngineLauncher", "LauncherInstalled.dat"),
		`{"InstallationList":[{"InstallLocation":"D:\\Games\\DeadByDaylight","AppName":"x"}]}`)
	manifests := filepath.Join(epic, "EpicGamesLauncher", "Data", "Manifests")
	write(t, filepath.Join(manifests, "a.item"), `{"InstallLocation":"E:/Epic/DBD"}`)
	write(t, filepath.Join(manifests, "b.item"), `broken`)
	want := []string{`D:\Games\DeadByDaylight`, `E:\Epic\DBD`}
	if got := epicDirs(epic); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDriveDirs(t *testing.T) {
	drive := t.TempDir()
	write(t, filepath.Join(drive, ".GamingRoot"), "RGBX\x01\x00\x00\x00M\x00y\x00X\x00\x00\x00")
	got := driveDirs(drive)
	for _, want := range []string{
		filepath.Join(drive, "Program Files", "Epic Games", "DeadByDaylight"),
		filepath.Join(drive, "SteamLibrary", "steamapps", "common", "Dead by Daylight"),
		filepath.Join(drive, "XboxGames", "Dead by Daylight"),
		filepath.Join(drive, "MyX", "Dead by Daylight"),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, bad := range []string{"", "RGBX", "RGBX\x01\x00\x00\x00", "nope1234M\x00"} {
		if got := gamingRoots([]byte(bad)); len(got) != 0 {
			t.Errorf("gamingRoots(%q) = %v", bad, got)
		}
	}
}

func TestDrives(t *testing.T) {
	if got := drives(); !slices.Contains(got, `C:\`) {
		t.Errorf("drives = %v", got)
	}
}
