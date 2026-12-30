package flash

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// KeyBinding maps a Steam Deck gamepad control to a Flash keyboard key (dispatched via uinput).
type KeyBinding struct {
	Gamepad string // e.g. dpad_up, dpad_down, dpad_left, dpad_right, a, b, x, y, l1, r1, r2, start
	Key     string // key name mapped by linuxKeyCode
	Label   string // Human-readable action label in Chinese
}

// Game represents a playable Flash ROM launched via the embedded native Ruffle runtime.
type Game struct {
	ID             string
	Name           string
	Badge          string
	Subtitle       string
	AccentColor    string
	Builtin        bool
	FilePath       string
	ControlSummary string
	Keymap         []KeyBinding
}

// DefaultRomsDir returns the local directory where users can drop custom .swf files.
func DefaultRomsDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "deckpal", "flash", "roms")
}

// Yanlong1Keymap returns the verified keyboard mapping for 《炎龙传说 1.0》:
// WASD move, J attack, K jump, L sub-attack, I skill panel.
func Yanlong1Keymap() []KeyBinding {
	return []KeyBinding{
		{Gamepad: "dpad_up", Key: "w", Label: "上"},
		{Gamepad: "dpad_down", Key: "s", Label: "下"},
		{Gamepad: "dpad_left", Key: "a", Label: "左"},
		{Gamepad: "dpad_right", Key: "d", Label: "右"},
		{Gamepad: "x", Key: "j", Label: "攻击"},
		{Gamepad: "a", Key: "k", Label: "跳跃"},
		{Gamepad: "b", Key: "l", Label: "副攻击"},
		{Gamepad: "y", Key: "i", Label: "技能面板"},
		{Gamepad: "r1", Key: "j", Label: "攻击"},
		{Gamepad: "r2", Key: "l", Label: "副攻击"},
		{Gamepad: "l1", Key: "i", Label: "技能面板"},
		{Gamepad: "start", Key: "Enter", Label: "确认/暂停"},
	}
}

// GenericFlashKeymap returns a sensible default keymap for user-supplied Flash games.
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

// GoldMinerKeymap returns the verified keyboard mapping for 《黄金矿工》中文版:
// ArrowDown drops the claw, ArrowUp throws dynamite.
func GoldMinerKeymap() []KeyBinding {
	return []KeyBinding{
		{Gamepad: "dpad_down", Key: "ArrowDown", Label: "放钩子"},
		{Gamepad: "a", Key: "ArrowDown", Label: "放钩子"},
		{Gamepad: "r2", Key: "ArrowDown", Label: "放钩子"},
		{Gamepad: "dpad_up", Key: "ArrowUp", Label: "丢炸药"},
		{Gamepad: "x", Key: "ArrowUp", Label: "丢炸药"},
		{Gamepad: "b", Key: "ArrowUp", Label: "丢炸药"},
		{Gamepad: "r1", Key: "ArrowUp", Label: "丢炸药"},
		{Gamepad: "start", Key: "Enter", Label: "确认"},
	}
}

// DefaultGames returns the built-in Flash games embedded in DeckPal.
func DefaultGames() []Game {
	return []Game{
		{
			ID:             "yanlong1",
			Name:           "炎龙传说 1.0",
			Badge:          "动作",
			Subtitle:       "经典国产横版动作格斗 · 内置 Ruffle 原生内核离线运行",
			AccentColor:    "#F97316",
			Builtin:        true,
			ControlSummary: "左摇杆/十字键=移动 · X=攻击 · A=跳跃 · B=副攻击 · Y=技能 · 右摇杆+L2=鼠标点击 · Select+Start=退出",
			Keymap:         Yanlong1Keymap(),
		},
		{
			ID:             "goldminer",
			Name:           "黄金矿工",
			Badge:          "休闲",
			Subtitle:       "经典中文挖矿小游戏 · 抓大金块赢高分",
			AccentColor:    "#EAB308",
			Builtin:        true,
			ControlSummary: "右摇杆+L2(或触屏)=点开始/买道具 · A/下=放钩子 · X/B/上=丢炸药 · Select+Start=退出",
			Keymap:         GoldMinerKeymap(),
		},
	}
}

// ListGames returns built-in games plus any valid .swf ROMs found in romsDir.
func ListGames(romsDir string) []Game {
	games := DefaultGames()
	if romsDir == "" {
		return games
	}

	entries, err := os.ReadDir(romsDir)
	if err != nil {
		return games
	}

	var custom []Game
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.EqualFold(filepath.Ext(name), ".swf") {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		id := sanitizeGameID(base)
		if id == "" || id == "yanlong1" || id == "goldminer" {
			continue
		}
		fullPath := filepath.Join(romsDir, name)
		custom = append(custom, Game{
			ID:             id,
			Name:           base,
			Badge:          "SWF",
			Subtitle:       "本地自定义 Flash ROM",
			AccentColor:    "#38BDF8",
			Builtin:        false,
			FilePath:       fullPath,
			ControlSummary: "方向键/左摇杆=移动 · X/A/B/Y=动作 · 右摇杆+L2=鼠标点击 · Select+Start=退出",
			Keymap:         GenericFlashKeymap(),
		})
	}

	sort.Slice(custom, func(i, j int) bool {
		return custom[i].Name < custom[j].Name
	})
	return append(games, custom...)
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
