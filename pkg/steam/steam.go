package steam

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Game represents an installed Steam game.
type Game struct {
	AppID      string `json:"appid"`
	Name       string `json:"name"`
	InstallDir string `json:"installdir"`
	Path       string `json:"path"`      // Library folder path
	CoverPath  string `json:"cover_path"` // Path to vertical capsule cover (library_600x900.jpg)
	HasCover   bool   `json:"has_cover"`
}

// SystemPaths contains standard Steam installation roots across OSes.
func GetSteamRootPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	switch runtime.GOOS {
	case "linux":
		return []string{
			filepath.Join(home, ".local/share/Steam"),
			filepath.Join(home, ".steam/steam"),
			filepath.Join(home, ".steam/root"),
			filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam"), // Flatpak
		}
	case "darwin":
		return []string{
			filepath.Join(home, "Library/Application Support/Steam"),
		}
	case "windows":
		return []string{
			`C:\Program Files (x86)\Steam`,
			`C:\Program Files\Steam`,
		}
	default:
		return []string{filepath.Join(home, ".local/share/Steam")}
	}
}

// FindSteamRoot returns the first existing Steam root directory.
func FindSteamRoot() (string, error) {
	for _, p := range GetSteamRootPaths() {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("steam installation directory not found")
}

// FindLibraryFolders finds all Steam library folders including SD cards on Steam Deck.
func FindLibraryFolders(steamRoot string) []string {
	var folders []string
	mainSteamApps := filepath.Join(steamRoot, "steamapps")
	if fi, err := os.Stat(mainSteamApps); err == nil && fi.IsDir() {
		folders = append(folders, steamRoot)
	}

	vdfPath := filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf")
	data, err := os.ReadFile(vdfPath)
	if err != nil {
		return folders
	}

	// Parse "path" "..." entries inside libraryfolders.vdf
	// Simple regex scanner for "path" "\s*"([^"]+)"
	re := regexp.MustCompile(`"(?:path|Path)"\s+"([^"]+)"`)
	matches := re.FindAllStringSubmatch(string(data), -1)
	seen := make(map[string]bool)
	for _, folder := range folders {
		seen[folder] = true
	}

	for _, m := range matches {
		if len(m) > 1 {
			p := filepath.Clean(m[1])
			if !seen[p] {
				// Verify if steamapps exists under this path
				sub := filepath.Join(p, "steamapps")
				if fi, err := os.Stat(sub); err == nil && fi.IsDir() {
					folders = append(folders, p)
					seen[p] = true
				}
			}
		}
	}

	return folders
}

// isIgnoredApp checks whether the given app name/id is a non-game utility (like Proton runtime).
func isIgnoredApp(appid, name string) bool {
	lower := strings.ToLower(name)
	ignoredPrefixes := []string{
		"proton",
		"steam linux runtime",
		"steamworks common",
		"steamvr",
		"soundtrack",
		"steam controller config",
	}

	for _, prefix := range ignoredPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}

	// Known utility AppIDs:
	// 228980 = Steamworks Common Redistributables
	// 1070560 = Steam Linux Runtime
	// 1391110 = Steam Linux Runtime - Soldier
	// 1628350 = Steam Linux Runtime - Sniper
	switch appid {
	case "228980", "1070560", "1391110", "1628350", "894760", "1887720", "2348590", "2805730":
		return true
	}

	return false
}

// parseACF parses an appmanifest_<appid>.acf file.
func parseACF(path string) (*Game, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var appid, name, installdir string
	scanner := bufio.NewScanner(file)
	kvRe := regexp.MustCompile(`^\s*"([^"]+)"\s+"([^"]*)"`)

	for scanner.Scan() {
		line := scanner.Text()
		m := kvRe.FindStringSubmatch(line)
		if len(m) == 3 {
			key := strings.ToLower(m[1])
			val := m[2]
			switch key {
			case "appid":
				appid = val
			case "name":
				name = val
			case "installdir":
				installdir = val
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	if appid == "" || name == "" {
		return nil, fmt.Errorf("invalid acf file: missing appid or name")
	}

	if isIgnoredApp(appid, name) {
		return nil, nil // Ignored app
	}

	return &Game{
		AppID:      appid,
		Name:       name,
		InstallDir: installdir,
	}, nil
}

// ScanInstalledGames finds all installed Steam games across all library folders.
func ScanInstalledGames(steamRoot string) ([]Game, error) {
	folders := FindLibraryFolders(steamRoot)
	if len(folders) == 0 {
		return nil, fmt.Errorf("no steam library folders found")
	}

	var games []Game
	seen := make(map[string]bool)

	for _, folder := range folders {
		steamapps := filepath.Join(folder, "steamapps")
		entries, err := os.ReadDir(steamapps)
		if err != nil {
			continue
		}

		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), "appmanifest_") || !strings.HasSuffix(e.Name(), ".acf") {
				continue
			}

			acfPath := filepath.Join(steamapps, e.Name())
			game, err := parseACF(acfPath)
			if err != nil || game == nil {
				continue
			}

			if seen[game.AppID] {
				continue
			}
			seen[game.AppID] = true
			game.Path = folder

			// Check for cover art
			coverCandidates := []string{
				filepath.Join(steamRoot, "appcache", "librarycache", game.AppID, "library_600x900.jpg"),
				filepath.Join(steamRoot, "appcache", "librarycache", game.AppID, "library_600x900_2x.jpg"),
				filepath.Join(steamRoot, "appcache", "librarycache", game.AppID, "library_capsule.jpg"),
				filepath.Join(steamRoot, "appcache", "librarycache", game.AppID, "header.jpg"),
			}

			for _, c := range coverCandidates {
				if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
					game.CoverPath = c
					game.HasCover = true
					break
				}
			}

			games = append(games, *game)
		}
	}

	return games, nil
}

// LaunchGame launches a game via the Steam URL scheme steam://rungameid/<appid>.
func LaunchGame(appid string) error {
	url := fmt.Sprintf("steam://rungameid/%s", appid)

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		// On Steam Deck / Linux, try steam first, fallback to xdg-open
		if _, err := exec.LookPath("steam"); err == nil {
			cmd = exec.Command("steam", url)
		} else {
			cmd = exec.Command("xdg-open", url)
		}
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}

	return cmd.Start()
}

// PickRandomGame picks a random game from the list.
func PickRandomGame(games []Game, excludeAppID string) *Game {
	if len(games) == 0 {
		return nil
	}
	if len(games) == 1 {
		return &games[0]
	}

	candidates := make([]int, 0, len(games))
	for i, g := range games {
		if g.AppID != excludeAppID {
			candidates = append(candidates, i)
		}
	}
	if len(candidates) == 0 {
		candidates = append(candidates, 0)
	}

	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	idx := candidates[r.Intn(len(candidates))]
	return &games[idx]
}

// MockGames provides realistic demo games for local testing or when Steam library is empty.
func MockGames() []Game {
	return []Game{
		{
			AppID:      "1245620",
			Name:       "ELDEN RING",
			InstallDir: "ELDEN RING",
		},
		{
			AppID:      "1145360",
			Name:       "Hades II",
			InstallDir: "Hades II",
		},
		{
			AppID:      "1091500",
			Name:       "Cyberpunk 2077",
			InstallDir: "Cyberpunk 2077",
		},
		{
			AppID:      "2379780",
			Name:       "Balatro",
			InstallDir: "Balatro",
		},
		{
			AppID:      "367520",
			Name:       "Hollow Knight",
			InstallDir: "Hollow Knight",
		},
		{
			AppID:      "1086940",
			Name:       "Baldur's Gate 3",
			InstallDir: "Baldur's Gate 3",
		},
		{
			AppID:      "413150",
			Name:       "Stardew Valley",
			InstallDir: "Stardew Valley",
		},
		{
			AppID:      "883710",
			Name:       "Resident Evil 2",
			InstallDir: "Resident Evil 2",
		},
	}
}
