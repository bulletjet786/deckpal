package steam

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCalcShortcutAppID(t *testing.T) {
	id := CalcShortcutAppID(`"/home/deck/.local/share/deckhero/deckhero"`, "DeckHero")
	if id&0x80000000 == 0 {
		t.Fatalf("expected high bit set on shortcut AppID, got 0x%x", id)
	}
}

func TestAddOrUpdateShortcut_NewAndDedupe(t *testing.T) {
	tmpDir := t.TempDir()
	vdfPath := filepath.Join(tmpDir, "shortcuts.vdf")

	sc := Shortcut{
		AppName:  "DeckHero",
		Exe:      "/home/deck/.local/share/deckhero/deckhero",
		StartDir: "/home/deck/.local/share/deckhero",
	}

	// 1. Add to non-existent shortcuts.vdf
	changed, err := AddOrUpdateShortcut(vdfPath, sc)
	if err != nil {
		t.Fatalf("first AddOrUpdateShortcut failed: %v", err)
	}
	if !changed {
		t.Fatal("expected changed=true on first add")
	}

	// 2. Adding identical shortcut again should be a no-op
	changed, err = AddOrUpdateShortcut(vdfPath, sc)
	if err != nil {
		t.Fatalf("second AddOrUpdateShortcut failed: %v", err)
	}
	if changed {
		t.Fatal("expected changed=false on duplicate add")
	}

	// 3. Add a second different shortcut and verify both exist intact
	sc2 := Shortcut{
		AppName:  "OtherTool",
		Exe:      "/home/deck/other",
		StartDir: "/home/deck",
	}
	changed, err = AddOrUpdateShortcut(vdfPath, sc2)
	if err != nil || !changed {
		t.Fatalf("adding second shortcut failed: changed=%v err=%v", changed, err)
	}

	raw, err := os.ReadFile(vdfPath)
	if err != nil {
		t.Fatalf("read shortcuts.vdf failed: %v", err)
	}
	root, err := parseVDFMap(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parseVDFMap failed: %v", err)
	}
	if len(root) != 1 || root[0].Key != "shortcuts" {
		t.Fatalf("unexpected root structure: %+v", root)
	}
	if len(root[0].MapVal) != 2 {
		t.Fatalf("expected 2 shortcuts, got %d", len(root[0].MapVal))
	}
	if getStringField(root[0].MapVal[0].MapVal, "AppName") != "DeckHero" {
		t.Errorf("expected first shortcut DeckHero, got %q", getStringField(root[0].MapVal[0].MapVal, "AppName"))
	}
	if getStringField(root[0].MapVal[1].MapVal, "AppName") != "OtherTool" {
		t.Errorf("expected second shortcut OtherTool, got %q", getStringField(root[0].MapVal[1].MapVal, "AppName"))
	}
}
