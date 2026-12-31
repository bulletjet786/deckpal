package flash

import (
	"fmt"
	"strings"
)

// KeyBinding maps a Steam Deck gamepad control to a Flash keyboard key (dispatched via uinput).
type KeyBinding struct {
	Gamepad string `json:"gamepad"` // e.g. dpad_up, dpad_down, dpad_left, dpad_right, a, b, x, y, l1, r1, r2, start
	Key     string `json:"key"`     // key name mapped by linuxKeyCode
	Label   string `json:"label"`   // Human-readable action label in Chinese
}

// Catalog is the lightweight remote index at <BaseURL>/catalog.json used to render the grid view.
// Per-game details such as keymap and sha256 live inside each game's own directory (games/<id>/game.json).
type Catalog struct {
	Version int            `json:"version"`
	Games   []CatalogEntry `json:"games"`
}

// CatalogEntry holds the minimal display metadata for a single game card in catalog.json.
type CatalogEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Badge       string `json:"badge"`
	Subtitle    string `json:"subtitle"`
	AccentColor string `json:"accentColor"`
	Version     int    `json:"version"`
	SWFSize     int64  `json:"swfSize"`
	Cover       string `json:"cover"`    // relative path e.g. "games/yanlong1/cover.jpg"
	Manifest    string `json:"manifest"` // relative path e.g. "games/yanlong1/game.json"
}

// GameManifest is the self-contained per-game configuration stored at games/<id>/game.json
// both on R2 and locally in ~/.local/share/deckpal/flash/games/<id>/game.json.
type GameManifest struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Badge          string       `json:"badge"`
	Subtitle       string       `json:"subtitle"`
	AccentColor    string       `json:"accentColor"`
	Version        int          `json:"version"`
	SWF            string       `json:"swf"` // filename inside game dir, e.g. "game.swf"
	SWFSize        int64        `json:"swfSize"`
	SHA256         string       `json:"sha256"`
	ControlSummary string       `json:"controlSummary"`
	Keymap         []KeyBinding `json:"keymap"`
}

// Game represents a merged runtime entry shown in DeckPal's Flash Grid View.
type Game struct {
	ID               string
	Name             string
	Badge            string
	Subtitle         string
	AccentColor      string
	Version          int   // latest known remote version (0 for custom-only ROMs)
	InstalledVersion int   // local installed game.json version
	SWFSize          int64 // expected or on-disk SWF size in bytes
	CoverRelPath     string
	ManifestRelPath  string
	CoverPath        string // local cached cover image path if present
	FilePath         string // local on-disk .swf path when installed or custom
	Installed        bool
	HasUpdate        bool
	Custom           bool
	ControlSummary   string
	Keymap           []KeyBinding
}

// GenericFlashKeymap returns a sensible default keymap for user-supplied drop-in .swf files.
func GenericFlashKeymap() []KeyBinding {
	return []KeyBinding{
		{Gamepad: "dpad_up", Key: "ArrowUp", Label: "上"},
		{Gamepad: "dpad_down", Key: "ArrowDown", Label: "下"},
		{Gamepad: "dpad_left", Key: "ArrowLeft", Label: "左"},
		{Gamepad: "dpad_right", Key: "ArrowRight", Label: "右"},
		{Gamepad: "x", Key: "j", Label: "主动作(J)"},
		{Gamepad: "a", Key: " ", Label: "跳跃/确认"},
		{Gamepad: "b", Key: "k", Label: "次动作(K)"},
		{Gamepad: "y", Key: "l", Label: "技能(L)"},
		{Gamepad: "start", Key: "Enter", Label: "开始/暂停"},
	}
}

func sanitizeGameID(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '.' {
			b.WriteRune('_')
		}
	}
	return strings.Trim(b.String(), "_-")
}

// ValidateSWFHeader verifies that data starts with a valid SWF signature (FWS, CWS, or ZWS).
func ValidateSWFHeader(data []byte) error {
	if len(data) < 8 {
		return fmt.Errorf("SWF payload too short (%d bytes)", len(data))
	}
	sig := string(data[:3])
	switch sig {
	case "FWS", "CWS", "ZWS":
		return nil
	default:
		return fmt.Errorf("invalid SWF magic header %q", sig)
	}
}

// FormatBytes formats a byte size cleanly for Flash game card badges (e.g. "115 KB", "4.7 MB").
func FormatBytes(n int64) string {
	if n <= 0 {
		return ""
	}
	const mb = 1024 * 1024
	const kb = 1024
	if n >= mb {
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	}
	if n >= kb {
		return fmt.Sprintf("%d KB", (n+kb/2)/kb)
	}
	return fmt.Sprintf("%d B", n)
}
