package flash

import (
	"slices"
	"strings"
	"testing"
)

func TestBuildNativeRuffleArgs(t *testing.T) {
	games := DefaultGames()
	if len(games) < 2 {
		t.Fatalf("expected at least 2 default games (yanlong1, goldminer), got %d", len(games))
	}

	args := BuildNativeRuffleArgs(games[0], "/home/deck/.local/share/deckpal/flash/builtin/yanlong1.swf", "/home/deck", true)
	joined := strings.Join(args, " ")

	expectedTokens := []string{
		"--fullscreen",
		"--no-gui",
		"--letterbox on",
		"--open-url-mode deny",
		"--save-directory /home/deck/.local/share/deckpal/flash/saves",
		"--spoof-url http://deckpal.local/yanlong1.swf",
		"-B d-pad-up=w",
		"-B d-pad-down=s",
		"-B d-pad-left=a",
		"-B d-pad-right=d",
		"-B west=j",
		"-B south=k",
		"-B east=l",
		"-B north=i",
		"-B start=return",
		"-- /home/deck/.local/share/deckpal/flash/builtin/yanlong1.swf",
	}
	for _, tok := range expectedTokens {
		if !strings.Contains(joined, tok) {
			t.Errorf("expected native ruffle args to contain %q, got: %s", tok, joined)
		}
	}

	noGamepadArgs := strings.Join(BuildNativeRuffleArgs(games[0], "/home/deck/yanlong1.swf", "/home/deck", false), " ")
	if strings.Contains(noGamepadArgs, " -B ") {
		t.Errorf("expected no -B flags when uinput handles gamepad, got: %s", noGamepadArgs)
	}
	if !strings.Contains(noGamepadArgs, "--spoof-url http://deckpal.local/yanlong1.swf") {
		t.Errorf("missing --spoof-url when uinput active: %s", noGamepadArgs)
	}

	gmArgs := strings.Join(BuildNativeRuffleArgs(games[1], "/home/deck/goldminer.swf", "/home/deck", true), " ")
	for _, tok := range []string{"--spoof-url http://deckpal.local/goldminer.swf", "-B south=down", "-B d-pad-down=down", "-B west=up", "-B east=up", "-- /home/deck/goldminer.swf"} {
		if !strings.Contains(gmArgs, tok) {
			t.Errorf("expected goldminer args to contain %q, got: %s", tok, gmArgs)
		}
	}

	if args[len(args)-1] != "/home/deck/.local/share/deckpal/flash/builtin/yanlong1.swf" {
		t.Errorf("expected SWF path as final arg, got %q", args[len(args)-1])
	}
}

func TestMaterializeBuiltinROM(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	swfPath, err := MaterializeROM(DefaultGames()[0])
	if err != nil {
		t.Fatalf("MaterializeROM failed: %v", err)
	}
	if !strings.HasSuffix(swfPath, "yanlong1.swf") {
		t.Fatalf("unexpected swf path: %q", swfPath)
	}

	// Verify idempotent second call
	swfPath2, err := MaterializeROM(DefaultGames()[0])
	if err != nil || swfPath2 != swfPath {
		t.Fatalf("second MaterializeROM mismatch: %q, err=%v", swfPath2, err)
	}

	gmPath, err := MaterializeROM(DefaultGames()[1])
	if err != nil || !strings.HasSuffix(gmPath, "goldminer.swf") {
		t.Fatalf("MaterializeROM(goldminer) failed: %q, err=%v", gmPath, err)
	}
}

func TestRuffleKeyAndButtonMappings(t *testing.T) {
	if k, ok := ruffleKeyName(" "); !ok || k != "space" {
		t.Fatalf("expected space mapping, got %q (%v)", k, ok)
	}
	if k, ok := ruffleKeyName("ArrowUp"); !ok || k != "up" {
		t.Fatalf("expected up mapping, got %q (%v)", k, ok)
	}
	if k, ok := ruffleKeyName("5"); !ok || k != "key5" {
		t.Fatalf("expected key5 mapping, got %q (%v)", k, ok)
	}
	if b, ok := ruffleButtonName("east"); ok || b != "" {
		t.Fatalf("expected unknown raw name 'east' rejected, got %q", b)
	}
	validButtons := []string{"dpad_up", "dpad_down", "dpad_left", "dpad_right", "a", "b", "x", "y", "l1", "r1", "l2", "r2", "start", "select"}
	for _, vb := range validButtons {
		if _, ok := ruffleButtonName(vb); !ok {
			t.Errorf("expected valid button mapping for %q", vb)
		}
	}
	if !slices.Contains(BuildNativeRuffleArgs(DefaultGames()[0], "a.swf", "/tmp", true), "--fullscreen") {
		t.Fatal("missing --fullscreen flag")
	}
	if code, ok := linuxKeyCode("ArrowDown"); !ok || code != 108 {
		t.Fatalf("expected ArrowDown=108, got %d (%v)", code, ok)
	}
	if code, ok := linuxKeyCode("j"); !ok || code != 36 {
		t.Fatalf("expected j=36, got %d (%v)", code, ok)
	}
}
