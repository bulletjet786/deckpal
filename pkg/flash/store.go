package flash

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultBaseURL is the Cloudflare R2 custom domain hosting the Flash catalog and game packages.
const DefaultBaseURL = "https://deckpal.gamedev.tools/flash"

// Store manages the remote Flash catalog, cover cache, installed per-game directories,
// and user drop-in custom .swf ROMs under ~/.local/share/deckpal/flash/.
type Store struct {
	BaseURL string
	RootDir string
	Client  *http.Client
}

// DefaultRootDir returns ~/.local/share/deckpal/flash.
func DefaultRootDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "deckpal", "flash")
}

// DefaultRomsDir returns ~/.local/share/deckpal/flash/roms (user drop-in custom .swf folder).
func DefaultRomsDir() string {
	root := DefaultRootDir()
	if root == "" {
		return ""
	}
	return filepath.Join(root, "roms")
}

// NewStore creates a Store targeting baseURL (defaults to DefaultBaseURL) and rootDir (defaults to DefaultRootDir).
func NewStore(baseURL, rootDir string) *Store {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.TrimSpace(rootDir) == "" {
		rootDir = DefaultRootDir()
	}
	return &Store{
		BaseURL: baseURL,
		RootDir: rootDir,
		Client: &http.Client{
			Transport: &http.Transport{
				ResponseHeaderTimeout: 15 * time.Second,
				IdleConnTimeout:       60 * time.Second,
			},
		},
	}
}

func (s *Store) catalogCachePath() string { return filepath.Join(s.RootDir, "catalog.cache.json") }
func (s *Store) coversDir() string        { return filepath.Join(s.RootDir, "covers") }
func (s *Store) gamesDir() string         { return filepath.Join(s.RootDir, "games") }
func (s *Store) romsDir() string          { return filepath.Join(s.RootDir, "roms") }

// GameDir returns the local self-contained directory for an installed catalog game.
func (s *Store) GameDir(id string) string {
	return filepath.Join(s.gamesDir(), sanitizeGameID(id))
}

func (s *Store) resolveURL(rel string) string {
	cleaned := strings.TrimLeft(strings.TrimSpace(rel), "/")
	return s.BaseURL + "/" + cleaned
}

// LoadLocalGames immediately builds the game list from cached catalog + installed games + custom ROMs
// with zero network I/O (safe for instant UI render and full offline use).
func (s *Store) LoadLocalGames() []Game {
	var cat *Catalog
	if data, err := os.ReadFile(s.catalogCachePath()); err == nil {
		var parsed Catalog
		if json.Unmarshal(data, &parsed) == nil {
			cat = &parsed
		}
	}
	return s.mergeGames(cat)
}

// SyncCatalog fetches <BaseURL>/catalog.json, caches it locally, and returns the merged game list.
func (s *Store) SyncCatalog(ctx context.Context) ([]Game, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	data, err := s.fetchBytesWithRetry(reqCtx, s.resolveURL("catalog.json"), 2)
	if err != nil {
		return s.LoadLocalGames(), fmt.Errorf("fetch catalog.json: %w", err)
	}

	var cat Catalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return s.LoadLocalGames(), fmt.Errorf("parse catalog.json: %w", err)
	}

	if err := os.MkdirAll(s.RootDir, 0755); err == nil {
		_ = atomicWriteFile(s.catalogCachePath(), data, 0644)
	}
	return s.mergeGames(&cat), nil
}

// EnsureCover returns the local cached cover image path for a game, downloading it from R2 if missing.
func (s *Store) EnsureCover(ctx context.Context, game Game) (string, error) {
	if game.CoverPath != "" {
		if fi, err := os.Stat(game.CoverPath); err == nil && fi.Size() > 0 {
			return game.CoverPath, nil
		}
	}
	if game.CoverRelPath == "" {
		return "", nil
	}

	id := sanitizeGameID(game.ID)
	if id == "" {
		return "", fmt.Errorf("invalid game id %q", game.ID)
	}
	ext := strings.ToLower(path.Ext(game.CoverRelPath))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" {
		ext = ".jpg"
	}

	dst := filepath.Join(s.coversDir(), id+ext)
	if fi, err := os.Stat(dst); err == nil && fi.Size() > 0 {
		return dst, nil
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	data, err := s.fetchBytesWithRetry(reqCtx, s.resolveURL(game.CoverRelPath), 2)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.coversDir(), 0755); err != nil {
		return "", err
	}
	if err := atomicWriteFile(dst, data, 0644); err != nil {
		return "", err
	}
	return dst, nil
}

// InstallGame downloads games/<id>/game.json (and game.swf if missing or sha256 changed) into
// ~/.local/share/deckpal/flash/games/<id>/, verifying SWF header and SHA-256 checksum.
func (s *Store) InstallGame(ctx context.Context, game Game, onProgress func(downloaded, total int64)) (Game, error) {
	id := sanitizeGameID(game.ID)
	if id == "" {
		return game, fmt.Errorf("invalid game id %q", game.ID)
	}

	manifestRel := game.ManifestRelPath
	if manifestRel == "" {
		manifestRel = fmt.Sprintf("games/%s/game.json", id)
	}

	// 1. Fetch per-game game.json manifest (metadata + keymap + sha256)
	mCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	manifestBytes, err := s.fetchBytesWithRetry(mCtx, s.resolveURL(manifestRel), 2)
	cancel()
	if err != nil {
		return game, fmt.Errorf("下载游戏配置失败: %w", err)
	}

	var manifest GameManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return game, fmt.Errorf("解析游戏配置失败: %w", err)
	}
	if manifest.ID == "" {
		manifest.ID = id
	}
	if sanitizeGameID(manifest.ID) != id {
		return game, fmt.Errorf("游戏配置 ID 不匹配: %q vs %q", manifest.ID, id)
	}
	swfName := filepath.Base(strings.TrimSpace(manifest.SWF))
	if swfName == "" || swfName == "." || swfName == "/" || !strings.EqualFold(filepath.Ext(swfName), ".swf") {
		swfName = "game.swf"
	}

	gameDir := s.GameDir(id)
	if err := os.MkdirAll(gameDir, 0755); err != nil {
		return game, fmt.Errorf("创建游戏目录失败: %w", err)
	}
	swfDst := filepath.Join(gameDir, swfName)

	// 2. Skip SWF download if existing local SWF already matches sha256 (keymap-only hot update!)
	needDownloadSWF := true
	if manifest.SHA256 != "" {
		if existingSum, err := fileSHA256(swfDst); err == nil && strings.EqualFold(existingSum, manifest.SHA256) {
			needDownloadSWF = false
		}
	}

	if needDownloadSWF {
		manifestDir := path.Dir(strings.TrimLeft(manifestRel, "/"))
		swfURL := s.resolveURL(path.Join(manifestDir, swfName))
		if err := s.downloadVerifiedSWF(ctx, swfURL, swfDst, manifest.SWFSize, manifest.SHA256, onProgress); err != nil {
			return game, err
		}
	} else if onProgress != nil && manifest.SWFSize > 0 {
		onProgress(manifest.SWFSize, manifest.SWFSize)
	}

	// 3. Persist local game.json atomically
	manifestDst := filepath.Join(gameDir, "game.json")
	if err := atomicWriteFile(manifestDst, manifestBytes, 0644); err != nil {
		return game, fmt.Errorf("写入本地 game.json 失败: %w", err)
	}

	// 4. Mirror cover into game directory if already cached (best-effort)
	if coverPath, err := s.EnsureCover(ctx, game); err == nil && coverPath != "" {
		ext := filepath.Ext(coverPath)
		if coverBytes, err := os.ReadFile(coverPath); err == nil {
			_ = atomicWriteFile(filepath.Join(gameDir, "cover"+ext), coverBytes, 0644)
		}
		game.CoverPath = coverPath
	}

	// Return refreshed installed Game
	updated := gameFromManifest(manifest, gameDir, swfDst, game.CoverPath)
	updated.Version = max(game.Version, manifest.Version)
	updated.CoverRelPath = game.CoverRelPath
	updated.ManifestRelPath = manifestRel
	updated.HasUpdate = false
	return updated, nil
}

// UninstallGame removes the local installed directory ~/.local/share/deckpal/flash/games/<id>/.
func (s *Store) UninstallGame(id string) error {
	clean := sanitizeGameID(id)
	if clean == "" {
		return fmt.Errorf("invalid game id %q", id)
	}
	return os.RemoveAll(s.GameDir(clean))
}

// ResolveForLaunch reloads a local game's game.json (picking up any local keymap edits)
// and verifies its .swf file is ready to launch.
func (s *Store) ResolveForLaunch(game Game) (Game, error) {
	if game.Custom {
		if game.FilePath == "" {
			return game, fmt.Errorf("自定义 ROM 路径为空")
		}
		if err := validateSWFFile(game.FilePath); err != nil {
			return game, err
		}
		if len(game.Keymap) == 0 {
			game.Keymap = GenericFlashKeymap()
		}
		return game, nil
	}

	gameDir := s.GameDir(game.ID)
	manifest, swfPath, err := loadInstalledManifest(gameDir)
	if err != nil {
		return game, fmt.Errorf("游戏尚未安装或本地文件已损坏: %w", err)
	}
	if err := validateSWFFile(swfPath); err != nil {
		return game, fmt.Errorf("本地 SWF 校验失败: %w", err)
	}

	resolved := gameFromManifest(manifest, gameDir, swfPath, game.CoverPath)
	resolved.Version = max(game.Version, manifest.Version)
	resolved.CoverRelPath = game.CoverRelPath
	resolved.ManifestRelPath = game.ManifestRelPath
	resolved.HasUpdate = resolved.Version > resolved.InstalledVersion
	return resolved, nil
}

func (s *Store) mergeGames(cat *Catalog) []Game {
	installedByID := make(map[string]Game)
	if entries, err := os.ReadDir(s.gamesDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(s.gamesDir(), e.Name())
			manifest, swfPath, err := loadInstalledManifest(dir)
			if err != nil {
				continue
			}
			coverPath := s.findCachedCover(manifest.ID, dir)
			installedByID[manifest.ID] = gameFromManifest(manifest, dir, swfPath, coverPath)
		}
	}

	var result []Game
	seen := make(map[string]bool)

	// 1. Remote catalog order first
	if cat != nil {
		for _, entry := range cat.Games {
			id := sanitizeGameID(entry.ID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true

			coverRel := entry.Cover
			if coverRel == "" {
				coverRel = fmt.Sprintf("games/%s/cover.jpg", id)
			}
			manifestRel := entry.Manifest
			if manifestRel == "" {
				manifestRel = fmt.Sprintf("games/%s/game.json", id)
			}

			if inst, ok := installedByID[id]; ok {
				inst.Name = firstNonEmpty(entry.Name, inst.Name)
				inst.Badge = firstNonEmpty(entry.Badge, inst.Badge)
				inst.Subtitle = firstNonEmpty(entry.Subtitle, inst.Subtitle)
				inst.AccentColor = firstNonEmpty(entry.AccentColor, inst.AccentColor)
				inst.Version = entry.Version
				if entry.SWFSize > 0 {
					inst.SWFSize = entry.SWFSize
				}
				inst.CoverRelPath = coverRel
				inst.ManifestRelPath = manifestRel
				inst.HasUpdate = entry.Version > inst.InstalledVersion
				if inst.CoverPath == "" {
					inst.CoverPath = s.findCachedCover(id, s.GameDir(id))
				}
				result = append(result, inst)
			} else {
				result = append(result, Game{
					ID:              id,
					Name:            firstNonEmpty(entry.Name, id),
					Badge:           firstNonEmpty(entry.Badge, "Flash"),
					Subtitle:        entry.Subtitle,
					AccentColor:     firstNonEmpty(entry.AccentColor, "#38BDF8"),
					Version:         entry.Version,
					SWFSize:         entry.SWFSize,
					CoverRelPath:    coverRel,
					ManifestRelPath: manifestRel,
					CoverPath:       s.findCachedCover(id, ""),
					Installed:       false,
					ControlSummary:  "按 A 从云端下载游戏与专属手柄配置",
				})
			}
		}
	}

	// 2. Installed games not present in current catalog (e.g. fully offline before first catalog cache)
	var offlineOnly []Game
	for id, inst := range installedByID {
		if !seen[id] {
			seen[id] = true
			offlineOnly = append(offlineOnly, inst)
		}
	}
	sort.Slice(offlineOnly, func(i, j int) bool { return offlineOnly[i].Name < offlineOnly[j].Name })
	result = append(result, offlineOnly...)

	// 3. User custom drop-in .swf ROMs in ~/.local/share/deckpal/flash/roms/
	if entries, err := os.ReadDir(s.romsDir()); err == nil {
		var custom []Game
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".swf") {
				continue
			}
			base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			id := sanitizeGameID(base)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			fullPath := filepath.Join(s.romsDir(), e.Name())
			var sz int64
			if fi, err := e.Info(); err == nil {
				sz = fi.Size()
			}
			custom = append(custom, Game{
				ID:             id,
				Name:           base,
				Badge:          "本地",
				Subtitle:       "自定义本地 Flash ROM",
				AccentColor:    "#38BDF8",
				SWFSize:        sz,
				FilePath:       fullPath,
				Installed:      true,
				Custom:         true,
				ControlSummary: "方向键/左摇杆=移动 · X/A/B/Y=动作 · 右摇杆+L2=鼠标点击 · Select+Start=退出",
				Keymap:         GenericFlashKeymap(),
			})
		}
		sort.Slice(custom, func(i, j int) bool { return custom[i].Name < custom[j].Name })
		result = append(result, custom...)
	}

	return result
}

func (s *Store) findCachedCover(id, gameDir string) string {
	clean := sanitizeGameID(id)
	if clean == "" {
		return ""
	}
	candidates := make([]string, 0, 6)
	if gameDir != "" {
		candidates = append(candidates,
			filepath.Join(gameDir, "cover.jpg"),
			filepath.Join(gameDir, "cover.png"),
			filepath.Join(gameDir, "cover.jpeg"),
		)
	}
	candidates = append(candidates,
		filepath.Join(s.coversDir(), clean+".jpg"),
		filepath.Join(s.coversDir(), clean+".png"),
		filepath.Join(s.coversDir(), clean+".jpeg"),
	)
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			return p
		}
	}
	return ""
}

func loadInstalledManifest(gameDir string) (GameManifest, string, error) {
	var m GameManifest
	data, err := os.ReadFile(filepath.Join(gameDir, "game.json"))
	if err != nil {
		return m, "", err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, "", err
	}
	swfName := filepath.Base(strings.TrimSpace(m.SWF))
	if swfName == "" || swfName == "." || swfName == "/" {
		swfName = "game.swf"
	}
	swfPath := filepath.Join(gameDir, swfName)
	fi, err := os.Stat(swfPath)
	if err != nil || fi.IsDir() || fi.Size() < 8 {
		return m, "", fmt.Errorf("missing swf %s", swfPath)
	}
	if m.SWFSize == 0 {
		m.SWFSize = fi.Size()
	}
	return m, swfPath, nil
}

func gameFromManifest(m GameManifest, gameDir, swfPath, coverPath string) Game {
	keymap := m.Keymap
	if len(keymap) == 0 {
		keymap = GenericFlashKeymap()
	}
	return Game{
		ID:               sanitizeGameID(m.ID),
		Name:             firstNonEmpty(m.Name, m.ID),
		Badge:            firstNonEmpty(m.Badge, "Flash"),
		Subtitle:         m.Subtitle,
		AccentColor:      firstNonEmpty(m.AccentColor, "#38BDF8"),
		Version:          m.Version,
		InstalledVersion: m.Version,
		SWFSize:          m.SWFSize,
		CoverPath:        coverPath,
		FilePath:         swfPath,
		Installed:        true,
		ControlSummary:   m.ControlSummary,
		Keymap:           keymap,
	}
}

func (s *Store) fetchBytesWithRetry(ctx context.Context, rawURL string, retries int) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := s.Client.Do(req)
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
				resp.Body.Close()
				if readErr == nil {
					return body, nil
				}
				lastErr = readErr
			} else {
				resp.Body.Close()
				lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
				if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 429 {
					return nil, lastErr
				}
			}
		} else {
			lastErr = err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt < retries {
			time.Sleep(time.Duration(attempt+1) * 400 * time.Millisecond)
		}
	}
	return nil, lastErr
}

func (s *Store) downloadVerifiedSWF(ctx context.Context, rawURL, dstPath string, expectedSize int64, expectedSHA256 string, onProgress func(downloaded, total int64)) error {
	tmpPath := dstPath + ".tmp"
	var lastErr error
	for attempt := 0; attempt <= 3; attempt++ {
		lastErr = s.downloadSWFOnce(ctx, rawURL, tmpPath, dstPath, expectedSize, expectedSHA256, onProgress)
		if lastErr == nil {
			return nil
		}
		if ctx.Err() != nil || strings.Contains(lastErr.Error(), "校验失败") || strings.Contains(lastErr.Error(), "HTTP 404") {
			_ = os.Remove(tmpPath)
			return lastErr
		}
		if attempt < 3 {
			time.Sleep(time.Duration(attempt+1) * 800 * time.Millisecond)
		}
	}
	return lastErr
}

func (s *Store) downloadSWFOnce(ctx context.Context, rawURL, tmpPath, dstPath string, expectedSize int64, expectedSHA256 string, onProgress func(downloaded, total int64)) error {
	var offset int64
	if fi, err := os.Stat(tmpPath); err == nil && fi.Size() > 0 && (expectedSize <= 0 || fi.Size() < expectedSize) {
		offset = fi.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}

	resp, err := s.Client.Do(req)
	if err != nil {
		return fmt.Errorf("下载 SWF 连接失败: %w", err)
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	var downloaded int64
	total := expectedSize

	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		downloaded = offset
		if resp.ContentLength > 0 {
			total = offset + resp.ContentLength
		}
	case http.StatusOK:
		offset = 0
		downloaded = 0
		if resp.ContentLength > 0 {
			total = resp.ContentLength
		}
	case http.StatusRequestedRangeNotSatisfiable:
		// Stale .tmp larger than server file -> remove and retry fresh
		_ = os.Remove(tmpPath)
		return fmt.Errorf("下载 SWF 断点偏移失效，正在重试")
	default:
		return fmt.Errorf("下载 SWF 失败: HTTP %d", resp.StatusCode)
	}

	out, err := os.OpenFile(tmpPath, flags, 0644)
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}

	var lastTick time.Time
	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				_ = out.Close()
				return fmt.Errorf("写入 SWF 失败: %w", err)
			}
			downloaded += int64(n)
			if onProgress != nil {
				now := time.Now()
				if now.Sub(lastTick) >= 100*time.Millisecond || (total > 0 && downloaded >= total) {
					lastTick = now
					onProgress(downloaded, total)
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = out.Close()
			return fmt.Errorf("读取 SWF 流中断: %w", readErr)
		}
	}

	if err := out.Close(); err != nil {
		return err
	}

	if err := validateSWFFile(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("SWF 文件头校验失败: %w", err)
	}

	if expectedSHA256 != "" {
		actual, err := fileSHA256(tmpPath)
		if err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("计算 SHA-256 失败: %w", err)
		}
		if !strings.EqualFold(actual, strings.TrimSpace(expectedSHA256)) {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("SHA-256 校验失败: 期望 %s, 实际 %s", expectedSHA256, actual)
		}
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("安装 SWF 失败: %w", err)
	}
	return nil
}

func validateSWFFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var hdr [8]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil {
		return fmt.Errorf("读取 SWF 头失败: %w", err)
	}
	return ValidateSWFHeader(hdr[:n])
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func atomicWriteFile(dst string, data []byte, perm os.FileMode) error {
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
