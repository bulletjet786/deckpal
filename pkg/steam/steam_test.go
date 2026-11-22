package steam

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseACF(t *testing.T) {
	tempDir := t.TempDir()
	acfPath := filepath.Join(tempDir, "appmanifest_1245620.acf")

	sampleContent := `"AppState"
{
	"appid"		"1245620"
	"Universe"		"1"
	"name"		"ELDEN RING"
	"StateFlags"		"4"
	"installdir"		"ELDEN RING"
	"LastUpdated"		"1690000000"
}
`
	if err := os.WriteFile(acfPath, []byte(sampleContent), 0644); err != nil {
		t.Fatalf("failed to write test acf: %v", err)
	}

	game, err := parseACF(acfPath)
	if err != nil {
		t.Fatalf("parseACF failed: %v", err)
	}
	if game == nil {
		t.Fatalf("expected game, got nil")
	}
	if game.AppID != "1245620" {
		t.Errorf("expected AppID 1245620, got %s", game.AppID)
	}
	if game.Name != "ELDEN RING" {
		t.Errorf("expected Name 'ELDEN RING', got %s", game.Name)
	}
	if game.InstallDir != "ELDEN RING" {
		t.Errorf("expected InstallDir 'ELDEN RING', got %s", game.InstallDir)
	}
}

func TestIgnoreProton(t *testing.T) {
	tempDir := t.TempDir()
	acfPath := filepath.Join(tempDir, "appmanifest_1887720.acf")

	sampleContent := `"AppState"
{
	"appid"		"1887720"
	"name"		"Proton 8.0"
	"installdir"		"Proton 8.0"
}
`
	if err := os.WriteFile(acfPath, []byte(sampleContent), 0644); err != nil {
		t.Fatalf("failed to write test acf: %v", err)
	}

	game, err := parseACF(acfPath)
	if err != nil {
		t.Fatalf("parseACF failed: %v", err)
	}
	if game != nil {
		t.Errorf("expected Proton 8.0 to be ignored, got %+v", game)
	}
}

func TestFindLibraryFolders(t *testing.T) {
	tempDir := t.TempDir()
	mainSteamApps := filepath.Join(tempDir, "steamapps")
	if err := os.MkdirAll(mainSteamApps, 0755); err != nil {
		t.Fatalf("failed to create main steamapps: %v", err)
	}

	extraDir := filepath.Join(tempDir, "sdcard")
	extraSteamApps := filepath.Join(extraDir, "steamapps")
	if err := os.MkdirAll(extraSteamApps, 0755); err != nil {
		t.Fatalf("failed to create extra steamapps: %v", err)
	}

	vdfContent := `"libraryfolders"
{
	"0"
	{
		"path"		"` + tempDir + `"
		"label"		""
	}
	"1"
	{
		"path"		"` + extraDir + `"
		"label"		"SD Card"
	}
}
`
	if err := os.WriteFile(filepath.Join(mainSteamApps, "libraryfolders.vdf"), []byte(vdfContent), 0644); err != nil {
		t.Fatalf("failed to write vdf: %v", err)
	}

	folders := FindLibraryFolders(tempDir)
	if len(folders) != 2 {
		t.Fatalf("expected 2 folders, got %d: %v", len(folders), folders)
	}
}

func TestPickRandomGame(t *testing.T) {
	games := []Game{
		{AppID: "1001", Name: "Game One"},
		{AppID: "1002", Name: "Game Two"},
		{AppID: "1003", Name: "Game Three"},
	}

	picked1 := PickRandomGame(games, "")
	if picked1 == nil {
		t.Fatal("expected picked game, got nil")
	}

	// Pick again excluding the first one
	picked2 := PickRandomGame(games, picked1.AppID)
	if picked2 == nil {
		t.Fatal("expected picked game, got nil")
	}
	if picked2.AppID == picked1.AppID {
		t.Errorf("expected different game when excluding %s", picked1.AppID)
	}
}
