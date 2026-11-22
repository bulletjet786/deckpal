package steam

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	vdfTypeMap    byte = 0x00
	vdfTypeString byte = 0x01
	vdfTypeUint32 byte = 0x02
	vdfTypeEnd    byte = 0x08
)

// vdfEntry represents a single field in a binary VDF map, preserving original order and unknown keys.
type vdfEntry struct {
	Type   byte
	Key    string
	StrVal string
	IntVal uint32
	MapVal []*vdfEntry
}

// Shortcut describes a Non-Steam Game entry to add or update in shortcuts.vdf.
type Shortcut struct {
	AppName       string
	Exe           string
	StartDir      string
	Icon          string
	LaunchOptions string
}

// CalcShortcutAppID computes the standard Steam shortcut AppID: CRC32(Exe + AppName) | 0x80000000.
func CalcShortcutAppID(exe, appName string) uint32 {
	crc := crc32.ChecksumIEEE([]byte(exe + appName))
	return crc | 0x80000000
}

func readCString(r *bytes.Reader) (string, error) {
	var buf []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if b == 0x00 {
			return string(buf), nil
		}
		buf = append(buf, b)
	}
}

func parseVDFMap(r *bytes.Reader) ([]*vdfEntry, error) {
	var entries []*vdfEntry
	for {
		typ, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if typ == vdfTypeEnd {
			return entries, nil
		}
		key, err := readCString(r)
		if err != nil {
			return nil, fmt.Errorf("failed reading VDF key: %w", err)
		}
		switch typ {
		case vdfTypeMap:
			sub, err := parseVDFMap(r)
			if err != nil {
				return nil, fmt.Errorf("failed reading VDF map %q: %w", key, err)
			}
			entries = append(entries, &vdfEntry{Type: vdfTypeMap, Key: key, MapVal: sub})
		case vdfTypeString:
			val, err := readCString(r)
			if err != nil {
				return nil, fmt.Errorf("failed reading VDF string %q: %w", key, err)
			}
			entries = append(entries, &vdfEntry{Type: vdfTypeString, Key: key, StrVal: val})
		case vdfTypeUint32:
			var v uint32
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, fmt.Errorf("failed reading VDF uint32 %q: %w", key, err)
			}
			entries = append(entries, &vdfEntry{Type: vdfTypeUint32, Key: key, IntVal: v})
		default:
			return nil, fmt.Errorf("unsupported binary VDF type 0x%02x for key %q", typ, key)
		}
	}
}

func encodeVDFMap(w *bytes.Buffer, entries []*vdfEntry) {
	for _, e := range entries {
		w.WriteByte(e.Type)
		w.WriteString(e.Key)
		w.WriteByte(0x00)
		switch e.Type {
		case vdfTypeMap:
			encodeVDFMap(w, e.MapVal)
		case vdfTypeString:
			w.WriteString(e.StrVal)
			w.WriteByte(0x00)
		case vdfTypeUint32:
			_ = binary.Write(w, binary.LittleEndian, e.IntVal)
		}
	}
	w.WriteByte(vdfTypeEnd)
}

func buildShortcutEntries(sc Shortcut) []*vdfEntry {
	quotedExe := sc.Exe
	if !strings.HasPrefix(quotedExe, `"`) {
		quotedExe = `"` + quotedExe + `"`
	}
	quotedDir := sc.StartDir
	if quotedDir == "" {
		quotedDir = filepath.Dir(strings.Trim(sc.Exe, `"`))
	}
	if !strings.HasPrefix(quotedDir, `"`) {
		quotedDir = `"` + quotedDir + `"`
	}

	appID := CalcShortcutAppID(quotedExe, sc.AppName)

	return []*vdfEntry{
		{Type: vdfTypeUint32, Key: "appid", IntVal: appID},
		{Type: vdfTypeString, Key: "AppName", StrVal: sc.AppName},
		{Type: vdfTypeString, Key: "Exe", StrVal: quotedExe},
		{Type: vdfTypeString, Key: "StartDir", StrVal: quotedDir},
		{Type: vdfTypeString, Key: "icon", StrVal: sc.Icon},
		{Type: vdfTypeString, Key: "ShortcutPath", StrVal: ""},
		{Type: vdfTypeString, Key: "LaunchOptions", StrVal: sc.LaunchOptions},
		{Type: vdfTypeUint32, Key: "IsHidden", IntVal: 0},
		{Type: vdfTypeUint32, Key: "AllowDesktopConfig", IntVal: 1},
		{Type: vdfTypeUint32, Key: "AllowOverlay", IntVal: 1},
		{Type: vdfTypeUint32, Key: "OpenVR", IntVal: 0},
		{Type: vdfTypeUint32, Key: "Devkit", IntVal: 0},
		{Type: vdfTypeString, Key: "DevkitGameID", StrVal: ""},
		{Type: vdfTypeUint32, Key: "DevkitOverrideAppID", IntVal: 0},
		{Type: vdfTypeUint32, Key: "LastPlayTime", IntVal: 0},
		{Type: vdfTypeString, Key: "FlatpakAppID", StrVal: ""},
		{Type: vdfTypeMap, Key: "tags", MapVal: nil},
	}
}

func getStringField(entries []*vdfEntry, key string) string {
	for _, e := range entries {
		if e.Type == vdfTypeString && strings.EqualFold(e.Key, key) {
			return e.StrVal
		}
	}
	return ""
}

func setStringField(entries []*vdfEntry, key, val string) {
	for _, e := range entries {
		if e.Type == vdfTypeString && strings.EqualFold(e.Key, key) {
			e.StrVal = val
			return
		}
	}
}

// AddOrUpdateShortcut losslessly adds or updates a Non-Steam Game shortcut in shortcuts.vdf.
// Returns (changed, error). Existing shortcuts and unknown fields are preserved intact.
func AddOrUpdateShortcut(vdfPath string, sc Shortcut) (bool, error) {
	var root []*vdfEntry
	data, err := os.ReadFile(vdfPath)
	if err == nil && len(data) > 0 {
		root, err = parseVDFMap(bytes.NewReader(data))
		if err != nil {
			return false, fmt.Errorf("failed parsing %s: %w", vdfPath, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return false, err
	}

	var shortcutsNode *vdfEntry
	for _, e := range root {
		if e.Type == vdfTypeMap && strings.EqualFold(e.Key, "shortcuts") {
			shortcutsNode = e
			break
		}
	}
	if shortcutsNode == nil {
		shortcutsNode = &vdfEntry{Type: vdfTypeMap, Key: "shortcuts"}
		root = append(root, shortcutsNode)
	}

	cleanTargetExe := strings.Trim(sc.Exe, `"`)
	quotedExe := `"` + cleanTargetExe + `"`
	startDir := sc.StartDir
	if startDir == "" {
		startDir = filepath.Dir(cleanTargetExe)
	}
	quotedDir := `"` + strings.Trim(startDir, `"`) + `"`

	// Check if shortcut already exists (match by AppName or Exe)
	for _, item := range shortcutsNode.MapVal {
		if item.Type != vdfTypeMap {
			continue
		}
		existingName := getStringField(item.MapVal, "AppName")
		existingExe := strings.Trim(getStringField(item.MapVal, "Exe"), `"`)
		if strings.EqualFold(existingName, sc.AppName) || existingExe == cleanTargetExe {
			if existingName == sc.AppName && existingExe == cleanTargetExe && getStringField(item.MapVal, "StartDir") == quotedDir {
				return false, nil // already up to date
			}
			setStringField(item.MapVal, "AppName", sc.AppName)
			setStringField(item.MapVal, "Exe", quotedExe)
			setStringField(item.MapVal, "StartDir", quotedDir)
			return true, writeVDFAtomically(vdfPath, data, root)
		}
	}

	// Append as new shortcut entry with next integer index
	nextIdx := strconv.Itoa(len(shortcutsNode.MapVal))
	shortcutsNode.MapVal = append(shortcutsNode.MapVal, &vdfEntry{
		Type:   vdfTypeMap,
		Key:    nextIdx,
		MapVal: buildShortcutEntries(sc),
	})

	return true, writeVDFAtomically(vdfPath, data, root)
}

func writeVDFAtomically(vdfPath string, originalData []byte, root []*vdfEntry) error {
	if err := os.MkdirAll(filepath.Dir(vdfPath), 0755); err != nil {
		return err
	}
	// Backup original shortcuts.vdf once before modifying
	if len(originalData) > 0 {
		_ = os.WriteFile(vdfPath+".bak", originalData, 0644)
	}

	var out bytes.Buffer
	encodeVDFMap(&out, root)

	tmpPath := vdfPath + ".tmp"
	if err := os.WriteFile(tmpPath, out.Bytes(), 0644); err != nil {
		return err
	}
	return os.Rename(tmpPath, vdfPath)
}

// RegisterDeckHeroInSteam adds DeckHero to shortcuts.vdf for all numeric Steam user accounts.
func RegisterDeckHeroInSteam(steamRoot, exePath string) (int, error) {
	if steamRoot == "" {
		var err error
		steamRoot, err = FindSteamRoot()
		if err != nil {
			return 0, err
		}
	}
	userdataDir := filepath.Join(steamRoot, "userdata")
	entries, err := os.ReadDir(userdataDir)
	if err != nil {
		return 0, fmt.Errorf("failed reading Steam userdata: %w", err)
	}

	sc := Shortcut{
		AppName:  "DeckHero",
		Exe:      exePath,
		StartDir: filepath.Dir(exePath),
	}

	updated := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == "0" {
			continue
		}
		if _, err := strconv.ParseUint(name, 10, 64); err != nil {
			continue
		}
		vdfPath := filepath.Join(userdataDir, name, "config", "shortcuts.vdf")
		changed, err := AddOrUpdateShortcut(vdfPath, sc)
		if err != nil {
			return updated, err
		}
		if changed {
			updated++
		}
	}
	return updated, nil
}

// EnsureDesktopEntry writes ~/.local/share/applications/deckhero.desktop on Linux.
func EnsureDesktopEntry(exePath string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	appsDir := filepath.Join(home, ".local", "share", "applications")
	if err := os.MkdirAll(appsDir, 0755); err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Name=DeckHero
Comment=Steam Deck Gaming Roulette & Network Acceleration Toolbox
Exec=%s
Icon=steam
Terminal=false
Type=Application
Categories=Game;Utility;
`, exePath)
	desktopPath := filepath.Join(appsDir, "deckhero.desktop")
	return os.WriteFile(desktopPath, []byte(content), 0755)
}
