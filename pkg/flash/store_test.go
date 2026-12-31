package flash

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestStoreSyncInstallKeymapHotUpdateAndUninstall(t *testing.T) {
	swfPayload := append([]byte("CWS\x09\x10\x00\x00\x00"), make([]byte, 128)...)
	sum := sha256.Sum256(swfPayload)
	swfSHA := hex.EncodeToString(sum[:])
	coverPayload := []byte("\xff\xd8\xff\xe0fakejpeg")

	var swfDownloads atomic.Int32
	manifestVersion := 1
	var corruptSHA atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			cat := Catalog{
				Version: 1,
				Games: []CatalogEntry{
					{
						ID:          "yanlong1",
						Name:        "炎龙传说 1.0",
						Badge:       "动作",
						Subtitle:    "经典国产横版动作格斗",
						AccentColor: "#F97316",
						Version:     manifestVersion,
						SWFSize:     int64(len(swfPayload)),
						Cover:       "games/yanlong1/cover.jpg",
						Manifest:    "games/yanlong1/game.json",
					},
				},
			}
			_ = json.NewEncoder(w).Encode(cat)
		case "/games/yanlong1/game.json":
			sha := swfSHA
			if corruptSHA.Load() {
				sha = strings.Repeat("0", 64)
			}
			m := GameManifest{
				ID:             "yanlong1",
				Name:           "炎龙传说 1.0",
				Badge:          "动作",
				Subtitle:       "经典国产横版动作格斗",
				AccentColor:    "#F97316",
				Version:        manifestVersion,
				SWF:            "game.swf",
				SWFSize:        int64(len(swfPayload)),
				SHA256:         sha,
				ControlSummary: "X=攻击 · A=跳跃",
				Keymap: []KeyBinding{
					{Gamepad: "x", Key: "j", Label: "攻击"},
					{Gamepad: "a", Key: "k", Label: "跳跃"},
				},
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/games/yanlong1/game.swf":
			swfDownloads.Add(1)
			w.Header().Set("Content-Type", "application/x-shockwave-flash")
			_, _ = w.Write(swfPayload)
		case "/games/yanlong1/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(coverPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rootDir := t.TempDir()
	// Add a user custom drop-in ROM in roms/
	if err := os.MkdirAll(filepath.Join(rootDir, "roms"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "roms", "my_custom.swf"), []byte("FWS\x08\x08\x00\x00\x00"), 0644); err != nil {
		t.Fatal(err)
	}

	store := NewStore(srv.URL, rootDir)
	ctx := context.Background()

	// 1. Sync remote catalog (yanlong1 not installed + my_custom installed)
	games, err := store.SyncCatalog(ctx)
	if err != nil {
		t.Fatalf("SyncCatalog failed: %v", err)
	}
	if len(games) != 2 || games[0].ID != "yanlong1" || games[0].Installed || games[1].ID != "my_custom" || !games[1].Custom {
		t.Fatalf("unexpected synced games: %+v", games)
	}

	// 2. EnsureCover downloads and caches cover
	coverPath, err := store.EnsureCover(ctx, games[0])
	if err != nil || coverPath == "" {
		t.Fatalf("EnsureCover failed: %q err=%v", coverPath, err)
	}

	// 3. Reject corrupted sha256 without leaving partial game.swf
	corruptSHA.Store(true)
	if _, err := store.InstallGame(ctx, games[0], nil); err == nil {
		t.Fatal("expected sha256 mismatch error")
	}
	if _, err := os.Stat(filepath.Join(store.GameDir("yanlong1"), "game.swf")); err == nil {
		t.Fatal("corrupted game.swf should not have been installed")
	}
	corruptSHA.Store(false)

	// 4. Clean install downloads SWF + game.json
	var lastDownloaded int64
	installed, err := store.InstallGame(ctx, games[0], func(d, total int64) {
		lastDownloaded = d
	})
	if err != nil {
		t.Fatalf("InstallGame failed: %v", err)
	}
	if !installed.Installed || installed.InstalledVersion != 1 || len(installed.Keymap) != 2 || lastDownloaded != int64(len(swfPayload)) {
		t.Fatalf("unexpected installed game: %+v (lastDownloaded=%d)", installed, lastDownloaded)
	}
	if got := swfDownloads.Load(); got != 2 { // 1 failed corrupt attempt + 1 valid install
		t.Fatalf("expected 2 swf downloads so far, got %d", got)
	}

	// 5. Keymap-only hot update (version 1 -> 2, same sha256) must NOT re-download SWF!
	manifestVersion = 2
	games2, err := store.SyncCatalog(ctx)
	if err != nil {
		t.Fatalf("second SyncCatalog failed: %v", err)
	}
	if !games2[0].HasUpdate {
		t.Fatalf("expected HasUpdate=true when remote version bumped to 2: %+v", games2[0])
	}
	updated, err := store.InstallGame(ctx, games2[0], nil)
	if err != nil {
		t.Fatalf("keymap hot-update InstallGame failed: %v", err)
	}
	if updated.InstalledVersion != 2 || updated.HasUpdate {
		t.Fatalf("expected updated version 2 without HasUpdate: %+v", updated)
	}
	if got := swfDownloads.Load(); got != 2 {
		t.Fatalf("expected keymap-only update to skip SWF download (still 2), got %d", got)
	}

	// 6. Offline LoadLocalGames + ResolveForLaunch work with zero network
	offlineStore := NewStore("http://127.0.0.1:1", rootDir)
	offlineGames := offlineStore.LoadLocalGames()
	if len(offlineGames) != 2 || !offlineGames[0].Installed {
		t.Fatalf("expected offline LoadLocalGames to preserve installed yanlong1: %+v", offlineGames)
	}
	launchable, err := offlineStore.ResolveForLaunch(offlineGames[0])
	if err != nil || len(launchable.Keymap) != 2 {
		t.Fatalf("ResolveForLaunch failed: %v %+v", err, launchable)
	}

	// 7. Uninstall removes local files while catalog entry remains downloadable
	if err := store.UninstallGame("yanlong1"); err != nil {
		t.Fatalf("UninstallGame failed: %v", err)
	}
	afterUninstall := store.LoadLocalGames()
	if afterUninstall[0].Installed {
		t.Fatalf("expected yanlong1 Installed=false after uninstall: %+v", afterUninstall[0])
	}
}

func TestStoreRangeResumeDownload(t *testing.T) {
	swfPayload := append([]byte("CWS\x09\x10\x00\x00\x00"), make([]byte, 4096)...)
	for i := 8; i < len(swfPayload); i++ {
		swfPayload[i] = byte(i % 251)
	}
	sum := sha256.Sum256(swfPayload)
	swfSHA := hex.EncodeToString(sum[:])

	var rangeHeaderSeen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/games/demo/game.json":
			_ = json.NewEncoder(w).Encode(GameManifest{
				ID:      "demo",
				Name:    "Demo",
				Version: 1,
				SWF:     "game.swf",
				SWFSize: int64(len(swfPayload)),
				SHA256:  swfSHA,
			})
		case "/games/demo/game.swf":
			rangeHeaderSeen = r.Header.Get("Range")
			if rangeHeaderSeen == "bytes=1024-" {
				w.Header().Set("Content-Type", "application/x-shockwave-flash")
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(swfPayload[1024:])
				return
			}
			_, _ = w.Write(swfPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rootDir := t.TempDir()
	store := NewStore(srv.URL, rootDir)

	// Pre-populate a 1024-byte partial .tmp file simulating an interrupted download
	if err := os.MkdirAll(store.GameDir("demo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.GameDir("demo"), "game.swf.tmp"), swfPayload[:1024], 0644); err != nil {
		t.Fatal(err)
	}

	inst, err := store.InstallGame(context.Background(), Game{
		ID:              "demo",
		Name:            "Demo",
		ManifestRelPath: "games/demo/game.json",
	}, nil)
	if err != nil {
		t.Fatalf("InstallGame with Range resume failed: %v", err)
	}
	if rangeHeaderSeen != "bytes=1024-" {
		t.Fatalf("expected Range: bytes=1024-, got %q", rangeHeaderSeen)
	}
	if !inst.Installed || inst.FilePath == "" {
		t.Fatalf("expected installed game after resume: %+v", inst)
	}
}
