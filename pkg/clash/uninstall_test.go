package clash

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUninstallAll_InstallUninstallReinstallWithoutClashService(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	desktopPath := filepath.Join(tmpHome, ".local", "share", "applications", "deckpal.desktop")
	desktopShortcutPath := filepath.Join(tmpHome, "Desktop", "DeckPal.desktop")

	simulateInstall := func(t *testing.T) {
		t.Helper()
		files := map[string]string{
			filepath.Join(GetDeckPalDir(), "deckpal"):                "#!/bin/sh\necho deckpal\n",
			filepath.Join(GetDeckPalDir(), "icon.png"):               "png-bytes",
			filepath.Join(GetDeckPalDir(), "bin", "deckpal-rootctl"): "rootctl-bytes",
			filepath.Join(GetDeckPalConfigDir(), "preferences.json"): `{"show_clash_tab":false}`,
			filepath.Join(tmpHome, ".cache", "deckpal", "tmp.dat"):   "cache-bytes",
			desktopPath:         "[Desktop Entry]\nName=Deck 搭子\n",
			desktopShortcutPath: "[Desktop Entry]\nName=Deck 搭子\n",
		}
		for p, content := range files {
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatalf("mkdir %s: %v", p, err)
			}
			if err := os.WriteFile(p, []byte(content), 0755); err != nil {
				t.Fatalf("write %s: %v", p, err)
			}
		}
	}

	assertClean := func(t *testing.T) {
		t.Helper()
		paths := []string{
			GetDeckPalDir(),
			GetDeckPalConfigDir(),
			filepath.Join(tmpHome, ".cache", "deckpal"),
			desktopPath,
			desktopShortcutPath,
		}
		for _, p := range paths {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("expected %s to be removed, stat err=%v", p, err)
			}
		}
	}

	// Cycle 1: Fresh install -> uninstall (no system clash service, no SUID root)
	simulateInstall(t)
	if err := UninstallAll(desktopPath); err != nil {
		t.Fatalf("first UninstallAll failed: %v", err)
	}
	assertClean(t)

	// Cycle 2: Reinstall -> uninstall (verify clean recovery & idempotency)
	simulateInstall(t)
	if err := UninstallAll(desktopPath); err != nil {
		t.Fatalf("second UninstallAll failed: %v", err)
	}
	assertClean(t)
}
