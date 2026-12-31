package flash

import (
	"slices"
	"strings"
	"testing"
)

func TestBuildNativeRuffleArgs(t *testing.T) {
	game := Game{ID: "yanlong1", Name: "炎龙传说 1.0"}
	args := BuildNativeRuffleArgs(game, "/home/deck/.local/share/deckpal/flash/games/yanlong1/game.swf", "/home/deck")
	joined := strings.Join(args, " ")

	expectedTokens := []string{
		"--fullscreen",
		"--no-gui",
		"--letterbox on",
		"--open-url-mode deny",
		"--save-directory /home/deck/.local/share/deckpal/flash/saves",
		"--spoof-url http://deckpal.local/yanlong1.swf",
		"-- /home/deck/.local/share/deckpal/flash/games/yanlong1/game.swf",
	}
	for _, tok := range expectedTokens {
		if !strings.Contains(joined, tok) {
			t.Errorf("expected native ruffle args to contain %q, got: %s", tok, joined)
		}
	}
	if slices.Contains(args, "-B") {
		t.Errorf("expected no -B flags in native ruffle args, got: %s", joined)
	}
	if args[len(args)-1] != "/home/deck/.local/share/deckpal/flash/games/yanlong1/game.swf" {
		t.Errorf("expected SWF path as final arg, got %q", args[len(args)-1])
	}
}

func TestLinuxKeyMappings(t *testing.T) {
	if code, ok := linuxKeyCode("ArrowDown"); !ok || code != 108 {
		t.Fatalf("expected ArrowDown=108, got %d (%v)", code, ok)
	}
	if code, ok := linuxKeyCode("j"); !ok || code != 36 {
		t.Fatalf("expected j=36, got %d (%v)", code, ok)
	}
	if code, ok := linuxKeyCode(" "); !ok || code != 57 {
		t.Fatalf("expected Space=57, got %d (%v)", code, ok)
	}
	if FormatBytes(4968469) != "4.7 MB" {
		t.Fatalf("unexpected FormatBytes MB: %q", FormatBytes(4968469))
	}
	if FormatBytes(117348) != "115 KB" {
		t.Fatalf("unexpected FormatBytes KB: %q", FormatBytes(117348))
	}
}
