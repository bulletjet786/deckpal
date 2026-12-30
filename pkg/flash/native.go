package flash

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const nativeRuffleVersion = "0.9.0-nightly.2026.12.26"

// NativeSession represents a running native Ruffle child process launched inside
// DeckPal's Gamescope / desktop session.
type NativeSession struct {
	Game         Game
	Cmd          *exec.Cmd
	LogPath      string
	VirtualInput *VirtualInput
	done         chan error
	once         sync.Once
}

// Wait blocks until the native Ruffle process exits and returns its exit error.
func (s *NativeSession) Wait() error {
	return <-s.done
}

// Stop gracefully terminates the native Ruffle child process (SIGTERM).
func (s *NativeSession) Stop() {
	s.once.Do(func() {
		if s.Cmd != nil && s.Cmd.Process != nil {
			_ = s.Cmd.Process.Signal(syscall.SIGTERM)
		}
	})
}

// NativeRuffleBinPath returns the extracted native Ruffle executable path (~/.local/share/deckpal/bin/ruffle).
func NativeRuffleBinPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "deckpal", "bin", "ruffle")
}

// BuiltinRomsDir returns the internal directory used to materialize embedded .swf ROMs for native Ruffle.
func BuiltinRomsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "deckpal", "flash", "builtin")
}

// ExtractNativeRuffle unpacks the embedded Linux Ruffle binary atomically if missing or outdated.
func ExtractNativeRuffle() (string, error) {
	if !HasEmbeddedNativeRuffle || len(RuffleLinuxGz) == 0 {
		return "", fmt.Errorf("native Ruffle binary is not embedded on this platform")
	}

	binPath := NativeRuffleBinPath()
	verPath := binPath + ".ver"
	if fi, err := os.Stat(binPath); err == nil && fi.Size() > 0 {
		if verBytes, err := os.ReadFile(verPath); err == nil && strings.TrimSpace(string(verBytes)) == nativeRuffleVersion {
			return binPath, nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(binPath), 0755); err != nil {
		return "", fmt.Errorf("create ruffle bin dir: %w", err)
	}

	gz, err := gzip.NewReader(bytes.NewReader(RuffleLinuxGz))
	if err != nil {
		return "", fmt.Errorf("open ruffle-linux.gz: %w", err)
	}
	defer gz.Close()

	tmpPath := binPath + ".tmp"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return "", fmt.Errorf("create temp ruffle binary: %w", err)
	}
	if _, err := io.Copy(out, gz); err != nil {
		out.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("decompress ruffle binary: %w", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Chmod(tmpPath, 0755); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, binPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("install ruffle binary: %w", err)
	}
	_ = os.WriteFile(verPath, []byte(nativeRuffleVersion+"\n"), 0644)
	return binPath, nil
}

// MaterializeROM returns an on-disk .swf path for the given Game (extracting embedded built-in ROMs if needed).
func MaterializeROM(game Game) (string, error) {
	if !game.Builtin {
		if game.FilePath == "" {
			return "", fmt.Errorf("custom game %q missing file path", game.ID)
		}
		return game.FilePath, nil
	}

	var data []byte
	switch game.ID {
	case "yanlong1":
		data = Yanlong1SWF
	case "goldminer":
		data = GoldMinerSWF
	default:
		return "", fmt.Errorf("unknown built-in ROM %q", game.ID)
	}
	if err := ValidateSWFHeader(data); err != nil {
		return "", err
	}

	dir := BuiltinRomsDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("create builtin roms dir: %w", err)
	}
	swfPath := filepath.Join(dir, game.ID+".swf")
	if fi, err := os.Stat(swfPath); err == nil && fi.Size() == int64(len(data)) {
		return swfPath, nil
	}

	tmpPath := swfPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return "", fmt.Errorf("write builtin rom: %w", err)
	}
	if err := os.Rename(tmpPath, swfPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return swfPath, nil
}

// BuildNativeRuffleArgs constructs the fullscreen CLI argument list for native Ruffle.
// Always sets --spoof-url http://deckpal.local/<id>.swf so ActionScript SharedObject.getLocal()
// never trips over file:///home/deck/.local/... hidden path segments (fixes Yanlong green screen).
// When includeGamepadFlags is false (uinput virtual input active), -B flags are omitted to prevent double input.
func BuildNativeRuffleArgs(game Game, swfPath, homeDir string, includeGamepadFlags bool) []string {
	savesDir := filepath.Join(homeDir, ".local", "share", "deckpal", "flash", "saves")
	configDir := filepath.Join(homeDir, ".config", "deckpal", "ruffle")
	cacheDir := filepath.Join(homeDir, ".cache", "deckpal", "ruffle")
	spoofID := game.ID
	if spoofID == "" {
		spoofID = "game"
	}

	args := []string{
		"--fullscreen",
		"--no-gui",
		"--letterbox", "on",
		"--quality", "high",
		"--open-url-mode", "deny",
		"--storage", "disk",
		"--save-directory", savesDir,
		"--config", configDir,
		"--cache-directory", cacheDir,
		"--spoof-url", fmt.Sprintf("http://deckpal.local/%s.swf", spoofID),
	}

	if includeGamepadFlags {
		seenBtn := make(map[string]bool)
		for _, b := range game.Keymap {
			rBtn, ok := ruffleButtonName(b.Gamepad)
			if !ok || seenBtn[rBtn] {
				continue
			}
			rKey, ok := ruffleKeyName(b.Key)
			if !ok {
				continue
			}
			seenBtn[rBtn] = true
			args = append(args, "-B", fmt.Sprintf("%s=%s", rBtn, rKey))
		}
	}

	args = append(args, "--", swfPath)
	return args
}

func ruffleButtonName(pad string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(pad)) {
	case "dpad_up":
		return "d-pad-up", true
	case "dpad_down":
		return "d-pad-down", true
	case "dpad_left":
		return "d-pad-left", true
	case "dpad_right":
		return "d-pad-right", true
	case "a":
		return "south", true
	case "b":
		return "east", true
	case "x":
		return "west", true
	case "y":
		return "north", true
	case "l1":
		return "left-trigger", true
	case "l2":
		return "left-trigger2", true
	case "r1":
		return "right-trigger", true
	case "r2":
		return "right-trigger2", true
	case "start":
		return "start", true
	case "select":
		return "select", true
	default:
		return "", false
	}
}

func ruffleKeyName(key string) (string, bool) {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" && key == " " {
		return "space", true
	}
	switch k {
	case "enter", "return":
		return "return", true
	case "space", " ":
		return "space", true
	case "arrowup", "up":
		return "up", true
	case "arrowdown", "down":
		return "down", true
	case "arrowleft", "left":
		return "left", true
	case "arrowright", "right":
		return "right", true
	}
	if len(k) == 1 && k[0] >= 'a' && k[0] <= 'z' {
		return k, true
	}
	if len(k) == 1 && k[0] >= '0' && k[0] <= '9' {
		return "key" + k, true
	}
	return "", false
}

// LaunchNative extracts the embedded native Ruffle runtime and ROM if needed, then spawns
// a fullscreen Ruffle child process inside DeckPal's own Gamescope / desktop session.
func LaunchNative(game Game, onExit func(error)) (*NativeSession, error) {
	binPath, err := ExtractNativeRuffle()
	if err != nil {
		return nil, err
	}
	swfPath, err := MaterializeROM(game)
	if err != nil {
		return nil, err
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve user home: %w", err)
	}

	for _, dir := range []string{
		filepath.Join(home, ".local", "share", "deckpal", "flash", "saves"),
		filepath.Join(home, ".config", "deckpal", "ruffle"),
		filepath.Join(home, ".cache", "deckpal", "ruffle"),
	} {
		_ = os.MkdirAll(dir, 0755)
	}

	vinput, vinputErr := OpenVirtualInput(game)
	useRuffleGamepadFlags := vinputErr != nil

	args := BuildNativeRuffleArgs(game, swfPath, home, useRuffleGamepadFlags)
	cmd := exec.Command(binPath, args...)
	cmd.Dir = filepath.Dir(swfPath)

	logPath := filepath.Join(home, ".cache", "deckpal", "ruffle", "last-run.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err == nil {
		if vinputErr != nil {
			_, _ = fmt.Fprintf(logFile, "[deckpal] uinput unavailable (%v), falling back to Ruffle -B flags\n", vinputErr)
		} else {
			_, _ = fmt.Fprintf(logFile, "[deckpal] uinput virtual keyboard+mouse active (Right Stick=Mouse, L2/R3=LeftClick)\n")
		}
		_, _ = fmt.Fprintf(logFile, "Launching: %s %s\n", binPath, strings.Join(args, " "))
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}

	if err := cmd.Start(); err != nil {
		if vinput != nil {
			vinput.Close()
		}
		if logFile != nil {
			_ = logFile.Close()
		}
		return nil, fmt.Errorf("start native ruffle: %w", err)
	}

	sess := &NativeSession{
		Game:         game,
		Cmd:          cmd,
		LogPath:      logPath,
		VirtualInput: vinput,
		done:         make(chan error, 1),
	}

	go func() {
		waitErr := cmd.Wait()
		if vinput != nil {
			vinput.Close()
		}
		if logFile != nil {
			_ = logFile.Close()
		}
		sess.done <- waitErr
		close(sess.done)
		if onExit != nil {
			onExit(waitErr)
		}
	}()

	return sess, nil
}
