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

// MaterializeROM validates that the game's on-disk .swf path exists and has a valid SWF header.
func MaterializeROM(game Game) (string, error) {
	if strings.TrimSpace(game.FilePath) == "" {
		return "", fmt.Errorf("游戏 %q 尚未下载到本地", game.Name)
	}
	if err := validateSWFFile(game.FilePath); err != nil {
		return "", fmt.Errorf("本地 SWF 文件无效: %w", err)
	}
	return game.FilePath, nil
}

// BuildNativeRuffleArgs constructs the fullscreen CLI argument list for native Ruffle.
// Always sets --spoof-url http://deckpal.local/<id>.swf so ActionScript SharedObject.getLocal()
// never trips over file:///home/deck/.local/... hidden path segments (fixes Yanlong green screen).
func BuildNativeRuffleArgs(game Game, swfPath, homeDir string) []string {
	savesDir := filepath.Join(homeDir, ".local", "share", "deckpal", "flash", "saves")
	configDir := filepath.Join(homeDir, ".config", "deckpal", "ruffle")
	cacheDir := filepath.Join(homeDir, ".cache", "deckpal", "ruffle")
	spoofID := game.ID
	if spoofID == "" {
		spoofID = "game"
	}

	return []string{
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
		"--", swfPath,
	}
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

	args := BuildNativeRuffleArgs(game, swfPath, home)
	cmd := exec.Command(binPath, args...)
	cmd.Dir = filepath.Dir(swfPath)

	logPath := filepath.Join(home, ".cache", "deckpal", "ruffle", "last-run.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err == nil {
		if vinputErr != nil {
			_, _ = fmt.Fprintf(logFile, "[deckpal] uinput unavailable (%v)\n", vinputErr)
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
