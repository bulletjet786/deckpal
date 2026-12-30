package flash

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEmbeddedROMsAndCustomDiscovery(t *testing.T) {
	if err := ValidateSWFHeader(Yanlong1SWF); err != nil {
		t.Fatalf("embedded yanlong1.swf invalid: %v", err)
	}
	if err := ValidateSWFHeader(GoldMinerSWF); err != nil {
		t.Fatalf("embedded goldminer.swf invalid: %v", err)
	}

	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "demo_test.swf"), []byte("FWS\x09\x08\x00\x00\x00"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "readme.txt"), []byte("ignore"), 0644); err != nil {
		t.Fatal(err)
	}

	games := ListGames(tmpDir)
	if len(games) != 3 || games[0].ID != "yanlong1" || games[1].ID != "goldminer" || games[2].ID != "demo_test" {
		t.Fatalf("unexpected games list: %+v", games)
	}
}

func TestBuildNativeRuffleArgs(t *testing.T) {
	games := DefaultGames()
	if len(games) < 2 {
		t.Fatalf("expected at least 2 default games (yanlong1, goldminer), got %d", len(games))
	}

	args := BuildNativeRuffleArgs(games[0], "/home/deck/.local/share/deckpal/flash/builtin/yanlong1.swf", "/home/deck")
	joined := strings.Join(args, " ")

	expectedTokens := []string{
		"--fullscreen",
		"--no-gui",
		"--letterbox on",
		"--open-url-mode deny",
		"--save-directory /home/deck/.local/share/deckpal/flash/saves",
		"--spoof-url http://deckpal.local/yanlong1.swf",
		"-- /home/deck/.local/share/deckpal/flash/builtin/yanlong1.swf",
	}
	for _, tok := range expectedTokens {
		if !strings.Contains(joined, tok) {
			t.Errorf("expected native ruffle args to contain %q, got: %s", tok, joined)
		}
	}
	if slices.Contains(args, "-B") {
		t.Errorf("expected no -B flags in native ruffle args, got: %s", joined)
	}

	gmArgs := strings.Join(BuildNativeRuffleArgs(games[1], "/home/deck/goldminer.swf", "/home/deck"), " ")
	for _, tok := range []string{"--spoof-url http://deckpal.local/goldminer.swf", "-- /home/deck/goldminer.swf"} {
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
}
