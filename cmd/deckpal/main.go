package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"deckpal/pkg/clash"
	"deckpal/pkg/files"
	"deckpal/pkg/flash"
	"deckpal/pkg/rootctl"
	"deckpal/pkg/sites"
	"deckpal/pkg/steam"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/game/gamepad"
	"github.com/egoist/mygo/plugins/preferences"
	"github.com/egoist/mygo/ui"
	"github.com/spf13/cobra"
)

// AppVersion is overridden at build time via -ldflags "-X main.AppVersion=vX.Y.Z".
var AppVersion = "v0.1.0"

const betaUpdateFeedURL = "https://deckpal.gamedev.tools/releases/beta/update-linux-amd64.json"

type urlUpdateSource struct {
	manifestURL string
}

func (s urlUpdateSource) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	return s.Open(ctx, s.manifestURL)
}

func (s urlUpdateSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

type Tab int

const (
	TabRoulette Tab = iota
	TabSites
	TabClash
	TabFiles
	TabFlash
	TabSettings
	TabCount
)

const siteGridCols = 3
const flashGridCols = 3
const flashGridVisibleRows = 2
const flashCoverMaxConcurrency = 4

var flashCategoryOrder = []string{"全部", "已安装", "动作", "格斗", "闯关", "街机", "竞速", "休闲"}

type AppState struct {
	win        *mygo.Window
	currentTab Tab
	statusMsg  string

	// Roulette Module
	games           []steam.Game
	selected        *steam.Game
	coverBitmap     *ui.Bitmap
	prevCoverBitmap *ui.Bitmap
	nextCoverBitmap *ui.Bitmap
	coverCache      map[string]*ui.Bitmap
	isRolling       bool
	gamesCount      int

	// Clash Module
	clashActive       bool
	clashEnabled      bool
	clashConfigured   bool
	clashBusy         bool
	rootctlAuthorized bool
	rootctlBusy       bool
	isDesktopMode     bool
	hasUserPassword   bool
	clashVersion      string
	subURL            string
	clashFocus        int // 0=打开控制面板, 1=启停加速, 2=开机自启, 3=手机扫码导入
	settingsFocus     int // 0=添加到 Steam, 1=Root 权限, 2=检查更新, 3=版本号, 4=开发者选项(或卸载), 5=卸载 Deck 搭子
	confirmUninstall  bool
	devMode           bool
	showClashTab      bool
	versionTapCount   int

	// Auto-update (mygo.Updater)
	updateChecking   bool
	updateInstalling bool
	updateReady      bool
	updateProgress   string
	pendingUpdate    *mygo.Update
	pushServer       *clash.PushServer
	qrBitmap         *ui.Bitmap
	qrURL            string
	qrOpen           bool

	// File Manager Module
	fmDir             string
	fmSteamRoot       string
	fmEntries         []files.Entry
	fmShortcuts       []files.Shortcut
	fmPinnedShortcuts []files.Shortcut
	fmPanel           int // 0=left shortcuts, 1=right file list
	fmShortcutIdx     int
	fmSelectedIdx     int
	fmClipPath        string
	fmClipOp          string // "", "copy", "move"
	fmActionOpen      bool
	fmActionIdx       int
	fmConfirmDelete   bool
	fmBusy            bool
	fmRecvServer      *files.ReceiveServer
	fmRecvQR          *ui.Bitmap
	fmRecvURL         string
	fmRecvDir         string
	fmRecvOpen        bool
	fmRecvRecent      []string

	// Sites Navigation Module
	sites     []sites.Site
	siteFocus int

	// Embedded Flash / Ruffle Module (Native Linux Vulkan + uinput on SteamOS, R2 on-demand ROMs)
	flashStore            *flash.Store
	flashGames            []flash.Game
	flashCategory         string
	flashFocus            int
	flashCoverCache       map[string]*ui.Bitmap
	flashCoverMu          sync.Mutex
	flashCoverInFlight    map[string]bool
	flashCoverSem         chan struct{}
	flashSyncing          bool
	flashDownloadingID    string
	flashDownloadProgress string
	flashSession          *flash.NativeSession
	flashLaunching        bool
	flashRomsDir          string
}

func newAppState() *AppState {
	fStore := flash.NewStore("", "")
	app := &AppState{
		currentTab:      TabFiles,
		statusMsg:       "",
		coverCache:      make(map[string]*ui.Bitmap),
		clashConfigured: clash.IsSystemServiceConfigured(),
		isDesktopMode:   clash.IsDesktopMode(),
		hasUserPassword: clash.HasUserPassword(),
		sites:           sites.DefaultSites(),
		flashStore:         fStore,
		flashRomsDir:       flash.DefaultRomsDir(),
		flashGames:         fStore.LoadLocalGames(),
		flashCategory:      "全部",
		flashCoverCache:    make(map[string]*ui.Bitmap),
		flashCoverInFlight: make(map[string]bool),
		flashCoverSem:      make(chan struct{}, flashCoverMaxConcurrency),
	}

	// 从 mygo/plugins/preferences 加载持久化设置（默认关闭开发者选项与网络加速界面）
	preferences.Get("developer_mode", &app.devMode)
	preferences.Get("show_clash_tab", &app.showClashTab)
	app.applyUpdateChannel()

	// 静默完成免密自举初始化：同步 SUID Root 执行器（已授权旧版会自动验签自升级）、写入桌面快捷方式；仅开启网络加速时按需解压内核/WebUI
	bootstrapLocalFiles()
	app.rootctlAuthorized = rootctl.IsAuthorized()
	app.clashConfigured = clash.IsSystemServiceConfigured()

	if app.showClashTab && clash.HasEmbeddedAssets {
		if err := clash.ExtractAssets(); err != nil {
			log.Printf("[clash] 资源提取警告: %v", err)
		}
	}

	if app.showClashTab {
		app.refreshClashStatus()
	}
	app.initFileManager()
	app.syncFlashCatalog(false)
	return app
}

func (app *AppState) visibleTabs() []Tab {
	if app.showClashTab {
		return []Tab{TabFiles, TabFlash, TabClash, TabSettings}
	}
	return []Tab{TabFiles, TabFlash, TabSettings}
}

func (app *AppState) switchTab(target Tab) {
	if target == app.currentTab {
		return
	}
	app.currentTab = target
	app.statusMsg = ""
	app.confirmUninstall = false
	app.fmActionOpen = false
	app.fmConfirmDelete = false
	app.closeQRPush()
	app.fmCloseReceive()
	mygo.Haptics.Selection()
	if target == TabFlash && len(app.flashGames) == 0 && !app.flashSyncing {
		app.syncFlashCatalog(false)
	}
}

func (app *AppState) switchTabByOffset(offset int) {
	tabs := app.visibleTabs()
	idx := 0
	for i, t := range tabs {
		if t == app.currentTab {
			idx = i
			break
		}
	}
	next := (idx + offset + len(tabs)) % len(tabs)
	app.switchTab(tabs[next])
}

func (app *AppState) loadGames() {
	root, err := steam.FindSteamRoot()
	if err == nil {
		games, err := steam.ScanInstalledGames(root)
		if err == nil && len(games) > 0 {
			app.games = games
			app.gamesCount = len(games)
			app.statusMsg = fmt.Sprintf("已成功识别 %d 款本地已安装游戏", len(games))
			app.pickInitial()
			return
		}
	}

	app.games = nil
	app.gamesCount = 0
	app.selected = nil
	app.coverBitmap = nil
	app.statusMsg = "未检测到已安装的 Steam 游戏，请在 Steam 中安装后点击刷新"
}

func (app *AppState) pickInitial() {
	if len(app.games) > 0 {
		app.selected = &app.games[0]
		app.loadCover(app.selected)
	}
}

func (app *AppState) decodeGameCover(g *steam.Game) *ui.Bitmap {
	if g == nil || !g.HasCover || g.CoverPath == "" {
		return nil
	}
	if app.coverCache != nil {
		if bm, ok := app.coverCache[g.AppID]; ok {
			return bm
		}
	}
	data, err := os.ReadFile(g.CoverPath)
	if err != nil {
		return nil
	}
	bm, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil
	}
	if app.coverCache != nil {
		app.coverCache[g.AppID] = bm
	}
	return bm
}

func (app *AppState) neighborGame(offset int) *steam.Game {
	if len(app.games) <= 1 || app.selected == nil {
		return nil
	}
	idx := app.selectedGameIndex() - 1
	if idx < 0 {
		idx = 0
	}
	nextIdx := (idx + offset + len(app.games)) % len(app.games)
	return &app.games[nextIdx]
}

func (app *AppState) loadCover(g *steam.Game) {
	app.coverBitmap = app.decodeGameCover(g)
	app.prevCoverBitmap = app.decodeGameCover(app.neighborGame(-1))
	app.nextCoverBitmap = app.decodeGameCover(app.neighborGame(1))
}

func (app *AppState) roll() {
	if app.isRolling || len(app.games) == 0 {
		return
	}
	app.isRolling = true
	app.statusMsg = "🎲 正在挑选幸运游戏..."

	go func() {
		steps := 12
		for i := 0; i < steps; i++ {
			candidate := steam.PickRandomGame(app.games, "")
			if app.win != nil {
				app.win.Update(func() {
					app.selected = candidate
					app.loadCover(candidate)
				})
			}
			time.Sleep(time.Duration(40+i*15) * time.Millisecond)
		}

		finalGame := steam.PickRandomGame(app.games, "")
		if app.win != nil {
			app.win.Update(func() {
				app.selected = finalGame
				app.loadCover(finalGame)
				app.isRolling = false
				app.statusMsg = fmt.Sprintf("🎉 抽中了《%s》！", finalGame.Name)
				mygo.Haptics.Success()
			})
		}
	}()
}

func (app *AppState) launch() {
	if app.selected == nil {
		return
	}
	err := steam.LaunchGame(app.selected.AppID)
	if err != nil {
		app.statusMsg = fmt.Sprintf("启动失败: %v", err)
	} else {
		app.statusMsg = fmt.Sprintf("🚀 已向 Steam 发送启动指令《%s》！", app.selected.Name)
	}
}

func (app *AppState) openSite(idx int) {
	if idx < 0 || idx >= len(app.sites) {
		return
	}
	site := app.sites[idx]
	if err := sites.OpenInSteamBrowser(site.URL); err != nil {
		app.statusMsg = fmt.Sprintf("打开「%s」失败: %v", site.Name, err)
	} else {
		app.statusMsg = fmt.Sprintf("已通过 Steam 内置浏览器打开「%s」", site.Name)
	}
}

func (app *AppState) filteredFlashGames() []flash.Game {
	cat := app.flashCategory
	if cat == "" || cat == "全部" {
		return app.flashGames
	}
	out := make([]flash.Game, 0, len(app.flashGames))
	for _, g := range app.flashGames {
		if cat == "已安装" {
			if g.Installed {
				out = append(out, g)
			}
		} else if g.Badge == cat {
			out = append(out, g)
		}
	}
	return out
}

func (app *AppState) flashCategoryCount(cat string) int {
	if cat == "" || cat == "全部" {
		return len(app.flashGames)
	}
	n := 0
	for _, g := range app.flashGames {
		if cat == "已安装" {
			if g.Installed {
				n++
			}
		} else if g.Badge == cat {
			n++
		}
	}
	return n
}

func (app *AppState) clampFlashFocus() {
	n := len(app.filteredFlashGames())
	if n == 0 {
		app.flashFocus = 0
		return
	}
	if app.flashFocus < 0 {
		app.flashFocus = 0
	} else if app.flashFocus >= n {
		app.flashFocus = n - 1
	}
}

func (app *AppState) setFlashCategory(cat string) {
	if cat == "" {
		cat = "全部"
	}
	if app.flashCategory == cat {
		return
	}
	app.flashCategory = cat
	app.flashFocus = 0
	mygo.Haptics.Selection()
}

func (app *AppState) cycleFlashCategory(delta int) {
	cur := 0
	for i, c := range flashCategoryOrder {
		if c == app.flashCategory {
			cur = i
			break
		}
	}
	next := (cur + delta + len(flashCategoryOrder)) % len(flashCategoryOrder)
	app.setFlashCategory(flashCategoryOrder[next])
}

func (app *AppState) syncFlashCatalog(userInitiated bool) {
	if app.flashStore == nil || app.flashSyncing {
		return
	}
	app.flashSyncing = true
	if userInitiated {
		app.statusMsg = "正在从云端同步 Flash 游戏目录..."
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		games, err := app.flashStore.SyncCatalog(ctx)
		if app.win != nil {
			app.win.Update(func() {
				app.flashSyncing = false
				app.flashGames = games
				app.clampFlashFocus()
				if err != nil {
					if userInitiated {
						app.statusMsg = fmt.Sprintf("云端目录同步失败，已显示本地缓存 (%v)", err)
					}
				} else if userInitiated {
					app.statusMsg = fmt.Sprintf("已同步 %d 款 Flash 游戏", len(games))
					mygo.Haptics.Light()
				}
			})
		} else {
			app.flashSyncing = false
			app.flashGames = games
		}
		app.loadFlashCovers(games)
	}()
}

func (app *AppState) loadFlashCovers(games []flash.Game) {
	if app.flashStore == nil || len(games) == 0 {
		return
	}
	go func() {
		for _, g := range games {
			game := g
			if game.CoverRelPath == "" && game.CoverPath == "" {
				continue
			}

			app.flashCoverMu.Lock()
			if app.flashCoverInFlight == nil {
				app.flashCoverInFlight = make(map[string]bool)
			}
			_, alreadyLoaded := app.flashCoverCache[game.ID]
			if alreadyLoaded || app.flashCoverInFlight[game.ID] {
				app.flashCoverMu.Unlock()
				continue
			}
			app.flashCoverInFlight[game.ID] = true
			app.flashCoverMu.Unlock()

			// Bounded concurrency (max 4 simultaneous cover downloads) to avoid saturating domestic R2 bandwidth.
			app.flashCoverSem <- struct{}{}
			go func() {
				defer func() {
					<-app.flashCoverSem
					app.flashCoverMu.Lock()
					delete(app.flashCoverInFlight, game.ID)
					app.flashCoverMu.Unlock()
				}()

				ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel()
				coverPath, err := app.flashStore.EnsureCover(ctx, game)
				if err != nil || coverPath == "" {
					return
				}
				data, err := os.ReadFile(coverPath)
				if err != nil {
					return
				}
				bm, err := ui.DecodeBitmap(data)
				if err != nil {
					return
				}
				if app.win != nil {
					app.win.Update(func() {
						app.flashCoverMu.Lock()
						if app.flashCoverCache == nil {
							app.flashCoverCache = make(map[string]*ui.Bitmap)
						}
						app.flashCoverCache[game.ID] = bm
						app.flashCoverMu.Unlock()
						for i := range app.flashGames {
							if app.flashGames[i].ID == game.ID {
								app.flashGames[i].CoverPath = coverPath
								break
							}
						}
					})
				}
			}()
		}
	}()
}

func (app *AppState) stopFlashNative() {
	if app.flashSession != nil {
		app.flashSession.Stop()
	}
}

func (app *AppState) triggerFlashPrimaryAction(idx int) {
	games := app.filteredFlashGames()
	if idx < 0 || idx >= len(games) {
		return
	}
	game := games[idx]

	if app.flashDownloadingID != "" {
		app.statusMsg = "正在下载游戏资源，请稍候..."
		return
	}

	// Not installed yet or remote has newer version -> download game.json + game.swf from R2
	if !game.Installed || game.HasUpdate {
		app.downloadFlashGame(game)
		return
	}

	// Installed -> resolve local game.json + launch native Ruffle fullscreen
	app.launchFlashGame(game)
}

func (app *AppState) downloadFlashGame(game flash.Game) {
	if app.flashStore == nil || app.flashDownloadingID != "" {
		return
	}
	app.flashDownloadingID = game.ID
	app.flashDownloadProgress = "连接中..."
	if game.HasUpdate {
		app.statusMsg = fmt.Sprintf("正在更新《%s》...", game.Name)
	} else {
		app.statusMsg = fmt.Sprintf("正在下载《%s》...", game.Name)
	}
	mygo.Haptics.Selection()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		installed, err := app.flashStore.InstallGame(ctx, game, func(downloaded, total int64) {
			progress := flash.FormatBytes(downloaded)
			if total > 0 {
				pct := downloaded * 100 / total
				progress = fmt.Sprintf("%d%% · %s / %s", pct, flash.FormatBytes(downloaded), flash.FormatBytes(total))
			}
			if app.win != nil {
				app.win.Update(func() {
					app.flashDownloadProgress = progress
					app.statusMsg = fmt.Sprintf("正在下载《%s》 %s", game.Name, progress)
				})
			}
		})

		refreshed := app.flashStore.LoadLocalGames()
		if app.win != nil {
			app.win.Update(func() {
				app.flashDownloadingID = ""
				app.flashDownloadProgress = ""
				app.flashGames = refreshed
				if err != nil {
					app.statusMsg = fmt.Sprintf("下载《%s》失败: %v", game.Name, err)
					return
				}
				app.statusMsg = fmt.Sprintf("《%s》已就绪！再次按 A 立即全屏游玩", installed.Name)
				mygo.Haptics.Success()
			})
		}
		if err == nil {
			app.loadFlashCovers(refreshed)
		}
	}()
}

func (app *AppState) triggerFlashUninstall(idx int) {
	games := app.filteredFlashGames()
	if idx < 0 || idx >= len(games) {
		return
	}
	if app.flashDownloadingID != "" || app.flashSession != nil || app.flashLaunching {
		return
	}
	game := games[idx]
	if !game.Installed || game.Custom {
		return
	}
	if err := app.flashStore.UninstallGame(game.ID); err != nil {
		app.statusMsg = fmt.Sprintf("删除《%s》失败: %v", game.Name, err)
		return
	}
	app.flashGames = app.flashStore.LoadLocalGames()
	app.clampFlashFocus()
	app.statusMsg = fmt.Sprintf("已清理《%s》本地文件，可随时按 A 重新下载", game.Name)
	mygo.Haptics.Light()
}

func (app *AppState) launchFlashGame(game flash.Game) {
	if !flash.HasEmbeddedNativeRuffle {
		app.statusMsg = "当前构建未包含 Linux 原生 Ruffle 内核，请在 Steam Deck (SteamOS) 上运行"
		return
	}
	if app.flashLaunching || app.flashSession != nil {
		app.statusMsg = fmt.Sprintf("《%s》正在运行中，同时按 Select + Start 可退出返回", game.Name)
		return
	}
	resolved, err := app.flashStore.ResolveForLaunch(game)
	if err != nil {
		app.statusMsg = fmt.Sprintf("无法启动《%s》: %v", game.Name, err)
		return
	}

	app.flashLaunching = true
	app.statusMsg = fmt.Sprintf("正在启动《%s》（内置 Ruffle 原生全屏引擎）...", resolved.Name)
	mygo.Haptics.Selection()

	go func() {
		sess, err := flash.LaunchNative(resolved, func(exitErr error) {
			if app.win != nil {
				app.win.Update(func() {
					app.flashSession = nil
					app.flashLaunching = false
					if exitErr != nil {
						log.Printf("[flash] native ruffle exited: %v", exitErr)
					}
					app.statusMsg = fmt.Sprintf("已退出《%s》，欢迎回到 Deck 搭子", resolved.Name)
				})
			}
		})
		if app.win != nil {
			app.win.Update(func() {
				app.flashLaunching = false
				if err != nil {
					app.statusMsg = fmt.Sprintf("启动《%s》失败: %v", resolved.Name, err)
					return
				}
				app.flashSession = sess
				app.statusMsg = fmt.Sprintf("《%s》运行中 · 同时按 Select + Start 退出返回", resolved.Name)
				mygo.Haptics.Success()
			})
		}
	}()
}

func (app *AppState) forwardGamepadToNative(sess *flash.NativeSession, s, last gamepad.State, stickDir, lastStickDir int) {
	if sess == nil || sess.VirtualInput == nil {
		return
	}
	v := sess.VirtualInput
	setEdge := func(btn string, now, prev bool) {
		if now != prev {
			v.SetButton(btn, now)
		}
	}

	// Left Stick + D-Pad -> directional keys
	setEdge("dpad_left", s.Pressed(gamepad.Left) || stickDir == 1, last.Pressed(gamepad.Left) || lastStickDir == 1)
	setEdge("dpad_right", s.Pressed(gamepad.Right) || stickDir == 2, last.Pressed(gamepad.Right) || lastStickDir == 2)
	setEdge("dpad_up", s.Pressed(gamepad.Up) || stickDir == 3, last.Pressed(gamepad.Up) || lastStickDir == 3)
	setEdge("dpad_down", s.Pressed(gamepad.Down) || stickDir == 4, last.Pressed(gamepad.Down) || lastStickDir == 4)

	// Face buttons, shoulders, R2, Start -> game keys
	setEdge("a", s.Pressed(gamepad.South), last.Pressed(gamepad.South))
	setEdge("b", s.Pressed(gamepad.East), last.Pressed(gamepad.East))
	setEdge("x", s.Pressed(gamepad.West), last.Pressed(gamepad.West))
	setEdge("y", s.Pressed(gamepad.North), last.Pressed(gamepad.North))
	setEdge("l1", s.Pressed(gamepad.LeftShoulder), last.Pressed(gamepad.LeftShoulder))
	setEdge("r1", s.Pressed(gamepad.RightShoulder), last.Pressed(gamepad.RightShoulder))
	setEdge("r2", s.Pressed(gamepad.RightTrigger), last.Pressed(gamepad.RightTrigger))
	setEdge("start", s.Pressed(gamepad.Start), last.Pressed(gamepad.Start))

	// Right Stick -> smooth OS mouse cursor for Flash title menus & shops
	rx, ry := s.RightStick()
	const mouseDeadzone = 0.16
	const mouseMaxSpeed = 16.0
	var dx, dy int32
	if rx > mouseDeadzone || rx < -mouseDeadzone {
		dx = int32(rx * mouseMaxSpeed)
		if dx == 0 {
			if rx > 0 {
				dx = 1
			} else {
				dx = -1
			}
		}
	}
	if ry > mouseDeadzone || ry < -mouseDeadzone {
		dy = int32(ry * mouseMaxSpeed)
		if dy == 0 {
			if ry > 0 {
				dy = 1
			} else {
				dy = -1
			}
		}
	}
	if dx != 0 || dy != 0 {
		v.MoveMouse(dx, dy)
	}

	// L2 or R3 (Right Stick click) -> Left Mouse Button click
	clickNow := s.Pressed(gamepad.LeftTrigger) || s.Pressed(gamepad.RightStickButton)
	v.SetMouseLeft(clickNow)
}

func (app *AppState) refreshClashStatus() {
	go func() {
		rootAuth := rootctl.IsAuthorized()
		configured := clash.IsSystemServiceConfigured()
		desktop := clash.IsDesktopMode()
		hasPwd := clash.HasUserPassword()
		active := clash.IsServiceActive()
		enabled := clash.IsServiceEnabled()

		// Check REST API
		ver, apiRunning := clash.CheckController("127.0.0.1", 9090, "")
		versionStr := "未连接"
		if apiRunning {
			active = true
			if ver != nil && ver.Version != "" {
				versionStr = ver.Version
			} else {
				versionStr = "Mihomo (Active)"
			}
		}

		if app.win != nil {
			app.win.Update(func() {
				app.rootctlAuthorized = rootAuth
				app.clashConfigured = configured
				app.isDesktopMode = desktop
				app.hasUserPassword = hasPwd
				app.clashActive = active
				app.clashEnabled = enabled
				app.clashVersion = versionStr
			})
		}
	}()
}

// runClashAction executes a potentially blocking systemd/pkexec action in the background
// without freezing the GUI thread.
func (app *AppState) runClashAction(pendingMsg, successMsg string, fn func() error) {
	if app.clashBusy {
		return
	}
	app.clashBusy = true
	app.statusMsg = pendingMsg

	go func() {
		err := fn()
		if app.win != nil {
			app.win.Update(func() {
				app.clashBusy = false
				if err != nil {
					app.statusMsg = fmt.Sprintf("操作失败: %v", err)
				} else {
					app.statusMsg = successMsg
				}
			})
		}
		app.refreshClashStatus()
	}()
}

func (app *AppState) triggerClashOpenWebUI() {
	if err := clash.OpenWebUI(); err != nil {
		app.statusMsg = fmt.Sprintf("打开失败: %v", err)
	} else {
		app.statusMsg = "已打开本地 Clash 控制面板"
	}
}

func (app *AppState) triggerClashToggleService() {
	if !app.clashActive {
		if !app.clashConfigured && !app.isDesktopMode {
			app.statusMsg = "首次开启网络加速需先切换到桌面模式完成授权"
			return
		}
		app.runClashAction("正在启动网络加速服务...", "已启动网络加速守护进程", func() error {
			if !clash.IsSystemServiceConfigured() {
				if err := clash.SetupSystemService(); err != nil {
					return err
				}
			}
			return clash.StartService()
		})
	} else {
		app.runClashAction("正在停止网络加速服务...", "已停止网络加速守护进程", clash.StopService)
	}
}

func (app *AppState) triggerClashToggleAutoStart() {
	if !app.clashEnabled {
		if !app.clashConfigured {
			app.statusMsg = "请先点击「首次授权并启动」完成初始化"
			return
		}
		app.runClashAction("正在开启开机自启...", "已开启开机自启", clash.EnableService)
	} else {
		app.runClashAction("正在关闭开机自启...", "已关闭开机自启", clash.DisableService)
	}
}

func (app *AppState) triggerClashImportSub() {
	urlStr := app.subURL
	app.runClashAction("正在拉取并合并订阅配置...", "订阅导入成功并已应用", func() error {
		return clash.ImportSubscription(urlStr)
	})
}

func (app *AppState) openQRPush() {
	if app.qrOpen {
		app.closeQRPush()
		return
	}
	ps, err := clash.StartPushServer(func(msg string) {
		if app.win != nil {
			app.win.Update(func() {
				app.closeQRPush()
				app.statusMsg = msg
				mygo.Haptics.Selection()
			})
		}
		app.refreshClashStatus()
	})
	if err != nil {
		app.statusMsg = fmt.Sprintf("开启扫码服务失败: %v", err)
		return
	}
	bm, err := ui.DecodeBitmap(ps.QRPng)
	if err != nil {
		ps.Close()
		app.statusMsg = fmt.Sprintf("生成二维码图片失败: %v", err)
		return
	}
	app.pushServer = ps
	app.qrBitmap = bm
	app.qrURL = ps.URL
	app.qrOpen = true
	app.statusMsg = "请用手机扫描二维码推送订阅链接（与掌机同一 Wi-Fi）"
}

func (app *AppState) closeQRPush() {
	if app.pushServer != nil {
		app.pushServer.Close()
		app.pushServer = nil
	}
	app.qrBitmap = nil
	app.qrURL = ""
	app.qrOpen = false
}

func (app *AppState) triggerSettingsAddToSteam() {
	exePath, err := os.Executable()
	if err != nil {
		app.statusMsg = fmt.Sprintf("定位程序路径失败: %v", err)
		return
	}
	if err := steam.AddToSteam(exePath); err != nil {
		app.statusMsg = fmt.Sprintf("添加失败: %v", err)
	} else {
		app.statusMsg = "已添加到 Steam「非 Steam 游戏」库"
	}
}

func (app *AppState) triggerSettingsAuthorizeRootctl() {
	if app.rootctlAuthorized {
		app.statusMsg = "Root 权限已授权（SUID Root），游戏模式免密执行且 OTA 不失效"
		return
	}
	if app.rootctlBusy {
		return
	}
	if !app.isDesktopMode {
		app.statusMsg = "首次授权 Root 权限请先切换到桌面模式，授权一次后游戏模式永久免密"
		return
	}
	if !app.hasUserPassword {
		app.statusMsg = "当前账户尚未设置密码，请先在桌面系统设置中设置密码后再授权"
		return
	}
	app.rootctlBusy = true
	app.statusMsg = "正在授权 Root 权限，请在弹窗中输入密码..."

	go func() {
		err := rootctl.Authorize()
		auth := rootctl.IsAuthorized()
		configured := clash.IsSystemServiceConfigured()
		if app.win != nil {
			app.win.Update(func() {
				app.rootctlBusy = false
				app.rootctlAuthorized = auth
				app.clashConfigured = configured
				if err != nil {
					app.statusMsg = fmt.Sprintf("授权失败: %v", err)
				} else {
					app.statusMsg = "Root 权限授权成功！后续游戏模式与版本升级均自动免密继承"
					mygo.Haptics.Success()
				}
			})
		}
	}()
}

func (app *AppState) triggerSettingsUninstall() {
	if app.clashConfigured && !app.isDesktopMode && !app.rootctlAuthorized {
		app.confirmUninstall = false
		app.statusMsg = "已启用网络加速服务，请先在桌面模式授权 Root 权限后再卸载"
		return
	}
	if !app.confirmUninstall {
		app.confirmUninstall = true
		app.statusMsg = "再次点击或按 A 键将彻底卸载 Deck 搭子（含全部配置），按 B 取消"
		return
	}
	if app.clashBusy {
		return
	}
	app.clashBusy = true
	app.confirmUninstall = false
	app.statusMsg = "正在彻底卸载 Deck 搭子..."

	go func() {
		desktopPath, _ := steam.GetDesktopEntryPath()
		err := clash.UninstallAll(desktopPath)
		if err != nil {
			if app.win != nil {
				app.win.Update(func() {
					app.clashBusy = false
					app.statusMsg = fmt.Sprintf("卸载失败: %v", err)
				})
			}
			return
		}
		if userDataDir, err := mygo.App.Path(mygo.PathUserData); err == nil && userDataDir != "" {
			_ = os.RemoveAll(userDataDir)
		}
		os.Exit(0)
	}()
}

func (app *AppState) triggerSettingsVersionTap() {
	if app.devMode {
		app.statusMsg = fmt.Sprintf("Deck 搭子 %s · 开发者选项已开启", AppVersion)
		return
	}
	app.versionTapCount++
	const targetTaps = 13
	remaining := targetTaps - app.versionTapCount
	if remaining <= 0 {
		app.devMode = true
		app.versionTapCount = 0
		_ = preferences.Set("developer_mode", true)
		app.statusMsg = "已开启开发者选项"
		mygo.Haptics.Success()
		return
	}
	if remaining <= 5 {
		app.statusMsg = fmt.Sprintf("再点击 %d 次开启开发者选项", remaining)
	}
	mygo.Haptics.Light()
}

func (app *AppState) triggerSettingsToggleClashTab() {
	app.showClashTab = !app.showClashTab
	_ = preferences.Set("show_clash_tab", app.showClashTab)
	if app.showClashTab {
		if clash.HasEmbeddedAssets {
			go func() {
				if err := clash.ExtractAssets(); err != nil {
					log.Printf("[clash] 资源提取警告: %v", err)
				}
			}()
		}
		app.refreshClashStatus()
	} else {
		app.closeQRPush()
	}
	mygo.Haptics.Selection()
}

func (app *AppState) triggerSettingsUpdate() {
	if app.updateReady {
		app.statusMsg = "正在重启 Deck 搭子以应用新版本..."
		mygo.App.Relaunch()
		return
	}
	if app.updateChecking || app.updateInstalling {
		return
	}

	// Step 2: already found an update -> download, verify Ed25519 signature, and install atomically
	if app.pendingUpdate != nil {
		up := app.pendingUpdate
		app.updateInstalling = true
		app.updateProgress = "正在连接更新服务器..."
		app.statusMsg = fmt.Sprintf("正在下载 v%s 更新包...", up.Version)

		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()

			var lastTick time.Time
			err := up.Install(ctx, func(downloaded, total int64) {
				now := time.Now()
				if now.Sub(lastTick) < 120*time.Millisecond && downloaded < total {
					return
				}
				lastTick = now
				msg := fmt.Sprintf("已下载 %.1f MB", float64(downloaded)/(1024*1024))
				if total > 0 {
					pct := float64(downloaded) * 100 / float64(total)
					msg = fmt.Sprintf("已下载 %.1f / %.1f MB (%.0f%%)",
						float64(downloaded)/(1024*1024),
						float64(total)/(1024*1024),
						pct)
				}
				if app.win != nil {
					app.win.Update(func() {
						app.updateProgress = msg
					})
				}
			})

			if app.win != nil {
				app.win.Update(func() {
					app.updateInstalling = false
					if err != nil {
						app.updateProgress = ""
						app.statusMsg = fmt.Sprintf("更新安装失败: %v", err)
						return
					}
					app.pendingUpdate = nil
					app.updateReady = true
					app.updateProgress = ""
					app.statusMsg = fmt.Sprintf("v%s 安装完成！再次按 A 或点击立即重启生效", up.Version)
					mygo.Haptics.Success()
				})
			}
		}()
		return
	}

	// Step 1: check manifest for a newer version
	if !mygo.Updater.Enabled() {
		app.statusMsg = "当前构建未启用应用内自动更新（请使用官方发布包）"
		return
	}
	app.updateChecking = true
	app.statusMsg = "正在检查更新..."

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		up, err := mygo.Updater.Check(ctx)
		if app.win != nil {
			app.win.Update(func() {
				app.updateChecking = false
				if err != nil {
					app.statusMsg = fmt.Sprintf("检查更新失败: %v", err)
					return
				}
				if up == nil {
					app.statusMsg = fmt.Sprintf("当前已是最新版本 (%s)", AppVersion)
					mygo.Haptics.Light()
					return
				}
				app.pendingUpdate = up
				app.statusMsg = fmt.Sprintf("发现新版本 v%s！再次按 A 或点击立即下载安装", up.Version)
				mygo.Haptics.Success()
			})
		}
	}()
}

func (app *AppState) applyUpdateChannel() {
	if os.Getenv("DECKPAL_UPDATE_CHANNEL") == "beta" {
		mygo.Updater.SetSource(urlUpdateSource{manifestURL: betaUpdateFeedURL})
	} else {
		mygo.Updater.SetSource(nil)
	}
}

func (app *AppState) uninstallFocusIdx() int {
	if app.devMode {
		return 5
	}
	return 4
}

func (app *AppState) settingsMaxFocus() int {
	return app.uninstallFocusIdx()
}

func (app *AppState) startGamepadPoller() {
	go func() {
		ticker := time.NewTicker(16 * time.Millisecond) // 60Hz 采样
		defer ticker.Stop()

		var lastState gamepad.State
		var lastStickDir int // 0=center, 1=left, 2=right, 3=up, 4=down
		var repeatDir int    // 0=none, 3=up, 4=down
		var nextRepeat time.Time
		const repeatInitialDelay = 320 * time.Millisecond
		const repeatInterval = 70 * time.Millisecond

		for range ticker.C {
			pads := gamepad.Pads()
			if len(pads) == 0 {
				lastState = gamepad.State{}
				lastStickDir = 0
				repeatDir = 0
				continue
			}

			s := pads[0].State()

			// 解析左摇杆方向（带死区与边沿触发）
			lx, ly := s.LeftStick()
			stickDir := 0
			const stickThresh = 0.55
			if lx < -stickThresh {
				stickDir = 1
			} else if lx > stickThresh {
				stickDir = 2
			} else if ly < -stickThresh {
				stickDir = 3
			} else if ly > stickThresh {
				stickDir = 4
			}

			goLeft := s.JustPressed(lastState, gamepad.Left) || (stickDir == 1 && lastStickDir != 1)
			goRight := s.JustPressed(lastState, gamepad.Right) || (stickDir == 2 && lastStickDir != 2)
			goUp := s.JustPressed(lastState, gamepad.Up) || (stickDir == 3 && lastStickDir != 3)
			goDown := s.JustPressed(lastState, gamepad.Down) || (stickDir == 4 && lastStickDir != 4)
			// When native Ruffle is running in the foreground, forward controller input via uinput
			// (mouse + keyboard) and ignore DeckPal UI navigation; Select+Start exits back to DeckPal.
			if app.flashSession != nil || app.flashLaunching {
				chordNow := s.Pressed(gamepad.Back) && s.Pressed(gamepad.Start)
				chordPrev := lastState.Pressed(gamepad.Back) && lastState.Pressed(gamepad.Start)
				if chordNow && !chordPrev && app.flashSession != nil {
					log.Println("[flash] Select+Start exit chord detected, stopping native Ruffle")
					app.stopFlashNative()
					mygo.Haptics.Medium()
				} else if app.flashSession != nil {
					app.forwardGamepadToNative(app.flashSession, s, lastState, stickDir, lastStickDir)
				}
				lastStickDir = stickDir
				lastState = s
				continue
			}
			lastStickDir = stickDir

			// 长按上下方向键或左摇杆自动连发（首次延迟 320ms，随后每 70ms 触发一次）
			heldUp := s.Pressed(gamepad.Up) || stickDir == 3
			heldDown := s.Pressed(gamepad.Down) || stickDir == 4
			curVertDir := 0
			if heldUp && !heldDown {
				curVertDir = 3
			} else if heldDown && !heldUp {
				curVertDir = 4
			}
			if curVertDir == 0 {
				repeatDir = 0
			} else if curVertDir != repeatDir {
				repeatDir = curVertDir
				nextRepeat = time.Now().Add(repeatInitialDelay)
			} else if !time.Now().Before(nextRepeat) {
				if curVertDir == 3 {
					goUp = true
				} else {
					goDown = true
				}
				nextRepeat = time.Now().Add(repeatInterval)
			}

			// L1 / LB: 上一个可见 Tab
			if s.JustPressed(lastState, gamepad.LeftShoulder) {
				if app.win != nil {
					app.win.Update(func() {
						app.switchTabByOffset(-1)
					})
				}
			}

			// R1 / RB: 下一个可见 Tab
			if s.JustPressed(lastState, gamepad.RightShoulder) {
				if app.win != nil {
					app.win.Update(func() {
						app.switchTabByOffset(1)
					})
				}
			}

			// L2 / R2: Flash 游乐场快速切换分类筛选
			if app.currentTab == TabFlash {
				if s.JustPressed(lastState, gamepad.LeftTrigger) && app.win != nil {
					app.win.Update(func() {
						app.cycleFlashCategory(-1)
					})
				}
				if s.JustPressed(lastState, gamepad.RightTrigger) && app.win != nil {
					app.win.Update(func() {
						app.cycleFlashCategory(1)
					})
				}
			}

			// B 键 (East): 返回 / 取消
			if s.JustPressed(lastState, gamepad.East) {
				if app.win != nil {
					if app.confirmUninstall || app.qrOpen {
						app.win.Update(func() {
							if app.qrOpen {
								app.closeQRPush()
								app.statusMsg = "已关闭扫码推送服务"
							}
							if app.confirmUninstall {
								app.confirmUninstall = false
								app.statusMsg = "已取消卸载"
							}
							mygo.Haptics.Light()
						})
					} else if app.currentTab == TabFiles {
						app.win.Update(func() {
							if app.fmRecvOpen {
								app.fmCloseReceive()
								app.statusMsg = "已关闭局域网接收服务"
								mygo.Haptics.Light()
							} else if app.fmActionOpen {
								app.fmActionOpen = false
								app.fmConfirmDelete = false
								app.statusMsg = "已取消操作"
								mygo.Haptics.Light()
							} else {
								app.fmGoUp()
							}
						})
					}
				}
			}

			// Start 键: 文件管理页一键开启/关闭局域网接收文件
			if s.JustPressed(lastState, gamepad.Start) {
				if app.currentTab == TabFiles && app.win != nil {
					app.win.Update(func() {
						app.fmOpenReceive()
					})
				}
			}

			// X 键 (West): 文件管理页呼出当前项操作栏，或在左侧自定义快捷位置上移除；Flash 页刷新 ROM 列表
			if s.JustPressed(lastState, gamepad.West) {
				if app.currentTab == TabFiles && !app.fmRecvOpen && app.win != nil {
					app.win.Update(func() {
						if app.fmActionOpen {
							app.fmActionOpen = false
							app.fmConfirmDelete = false
						} else if app.fmPanel == 0 {
							app.fmRemoveFocusedShortcut()
						} else if app.fmPanel == 1 {
							app.fmOpenActionMenu()
						}
					})
				} else if app.currentTab == TabFlash && app.win != nil {
					app.win.Update(func() {
						app.syncFlashCatalog(true)
					})
				}
			}

			// A 键 (South): 根据当前页面触发主操作或确认焦点按钮
			if s.JustPressed(lastState, gamepad.South) {
				if app.win != nil {
					app.win.Update(func() {
						mygo.Haptics.Selection()
						switch app.currentTab {
						case TabRoulette:
							app.roll()
						case TabSites:
							app.openSite(app.siteFocus)
						case TabFlash:
							app.triggerFlashPrimaryAction(app.flashFocus)
						case TabClash:
							if app.qrOpen {
								return
							}
							switch app.clashFocus {
							case 0:
								app.triggerClashOpenWebUI()
							case 1:
								app.triggerClashToggleService()
							case 2:
								app.triggerClashToggleAutoStart()
							case 3:
								app.openQRPush()
							}
						case TabFiles:
							if app.fmRecvOpen {
								return
							}
							if app.fmActionOpen {
								actions := app.fmActionsForCurrent()
								if app.fmActionIdx >= 0 && app.fmActionIdx < len(actions) {
									app.fmExecuteAction(actions[app.fmActionIdx])
								}
							} else if app.fmPanel == 0 {
								if app.fmShortcutIdx >= 0 && app.fmShortcutIdx < len(app.fmShortcuts) {
									app.fmOpenDir(app.fmShortcuts[app.fmShortcutIdx].Path)
									app.fmPanel = 1
								}
							} else {
								if e := app.fmCurrentEntry(); e != nil {
									if e.IsDir {
										app.fmOpenDir(e.Path)
									} else {
										app.fmOpenActionMenu()
									}
								}
							}
						case TabSettings:
							switch app.settingsFocus {
							case 0:
								app.triggerSettingsAddToSteam()
							case 1:
								app.triggerSettingsAuthorizeRootctl()
							case 2:
								app.triggerSettingsUpdate()
							case 3:
								app.triggerSettingsVersionTap()
							case 4:
								if app.devMode {
									app.triggerSettingsToggleClashTab()
								} else {
									app.triggerSettingsUninstall()
								}
							case 5:
								if app.devMode {
									app.triggerSettingsUninstall()
								}
							}
						}
					})
				}
			}

			// Y 键 (North): 抽选页启动游戏；文件管理页粘贴剪贴板
			if s.JustPressed(lastState, gamepad.North) {
				switch app.currentTab {
				case TabRoulette:
					app.launch()
				case TabFiles:
					if app.win != nil && !app.fmActionOpen && !app.fmRecvOpen {
						app.win.Update(func() {
							app.fmPaste()
						})
					}
				case TabFlash:
					if app.win != nil {
						app.win.Update(func() {
							app.triggerFlashUninstall(app.flashFocus)
						})
					}
				}
			}

			// 方向键 / 左摇杆导航
			if goLeft || goRight || goUp || goDown {
				if app.win != nil {
					app.win.Update(func() {
						switch app.currentTab {
						case TabRoulette:
							if len(app.games) > 1 {
								if goLeft {
									app.navigateGame(-1)
								} else if goRight {
									app.navigateGame(1)
								}
							}
						case TabSites:
							if len(app.sites) > 0 {
								prev := app.siteFocus
								if goLeft && app.siteFocus > 0 {
									app.siteFocus--
								} else if goRight && app.siteFocus < len(app.sites)-1 {
									app.siteFocus++
								} else if goUp && app.siteFocus >= siteGridCols {
									app.siteFocus -= siteGridCols
								} else if goDown && app.siteFocus+siteGridCols < len(app.sites) {
									app.siteFocus += siteGridCols
								}
								if app.siteFocus != prev {
									mygo.Haptics.Selection()
								}
							}
						case TabFlash:
							fgames := app.filteredFlashGames()
							if len(fgames) > 0 {
								app.clampFlashFocus()
								prev := app.flashFocus
								if goLeft && app.flashFocus > 0 {
									app.flashFocus--
								} else if goRight && app.flashFocus < len(fgames)-1 {
									app.flashFocus++
								} else if goUp && app.flashFocus >= flashGridCols {
									app.flashFocus -= flashGridCols
								} else if goDown && app.flashFocus+flashGridCols < len(fgames) {
									app.flashFocus += flashGridCols
								} else if goDown && app.flashFocus/flashGridCols < (len(fgames)-1)/flashGridCols {
									// Pressing Down on the penultimate row when the final row is partial jumps cleanly to the last item
									app.flashFocus = len(fgames) - 1
								}
								if app.flashFocus != prev {
									mygo.Haptics.Selection()
								}
							}
						case TabClash:
							if app.qrOpen {
								return
							}
							// 整行列表：纯 ▲ / ▼ 上下顺滑移动焦点 (0..3)
							if goUp && app.clashFocus > 0 {
								app.clashFocus--
								mygo.Haptics.Selection()
							} else if goDown && app.clashFocus < 3 {
								app.clashFocus++
								mygo.Haptics.Selection()
							}
						case TabFiles:
							if app.fmRecvOpen {
								return
							}
							if app.fmActionOpen {
								actions := app.fmActionsForCurrent()
								if goLeft && app.fmActionIdx > 0 {
									app.fmActionIdx--
									app.fmConfirmDelete = false
									mygo.Haptics.Selection()
								} else if goRight && app.fmActionIdx < len(actions)-1 {
									app.fmActionIdx++
									app.fmConfirmDelete = false
									mygo.Haptics.Selection()
								}
							} else {
								if goLeft && app.fmPanel == 1 && len(app.fmShortcuts) > 0 {
									app.fmPanel = 0
									mygo.Haptics.Selection()
								} else if goRight && app.fmPanel == 0 {
									app.fmPanel = 1
									mygo.Haptics.Selection()
								} else if app.fmPanel == 0 {
									if goUp && app.fmShortcutIdx > 0 {
										app.fmShortcutIdx--
										mygo.Haptics.Selection()
									} else if goDown && app.fmShortcutIdx < len(app.fmShortcuts)-1 {
										app.fmShortcutIdx++
										mygo.Haptics.Selection()
									}
								} else {
									if goUp && app.fmSelectedIdx > 0 {
										app.fmSelectedIdx--
										mygo.Haptics.Selection()
									} else if goDown && app.fmSelectedIdx < len(app.fmEntries)-1 {
										app.fmSelectedIdx++
										mygo.Haptics.Selection()
									}
								}
							}
						case TabSettings:
							maxFocus := app.settingsMaxFocus()
							if goUp && app.settingsFocus > 0 {
								app.settingsFocus--
								app.confirmUninstall = false
								mygo.Haptics.Selection()
							} else if goDown && app.settingsFocus < maxFocus {
								app.settingsFocus++
								app.confirmUninstall = false
								mygo.Haptics.Selection()
							}
						}
					})
				}
			}

			lastState = s
		}
	}()
}

func (app *AppState) navigateGame(offset int) {
	if len(app.games) <= 1 || app.selected == nil {
		return
	}
	currentIdx := 0
	for i, g := range app.games {
		if g.AppID == app.selected.AppID {
			currentIdx = i
			break
		}
	}
	newIdx := (currentIdx + offset + len(app.games)) % len(app.games)
	app.selected = &app.games[newIdx]
	app.loadCover(app.selected)
	mygo.Haptics.Selection()
}

// ----------------- 程序入口 -----------------

func main() {
	rootCmd := newRootCmd()
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:   "deckpal",
		Short: "DeckPal - Steam Deck Native Toolbox",
		// Allow Steam launch wrappers to pass extra flags without blocking GUI startup.
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
		SilenceUsage:       true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGUI()
		},
	}

	rootCmd.AddCommand(
		&cobra.Command{
			Use:   "version",
			Short: "Print DeckPal version",
			Args:  cobra.NoArgs,
			Run: func(cmd *cobra.Command, args []string) {
				fmt.Println(AppVersion)
			},
		},
		&cobra.Command{
			Use:   "extract",
			Short: "Extract embedded mihomo & webui assets",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				log.Println("[DeckPal] Extracting embedded assets...")
				if err := clash.ExtractAssets(); err != nil {
					return fmt.Errorf("extract failed: %w", err)
				}
				log.Println("[DeckPal] Assets extracted successfully!")
				return nil
			},
		},
		&cobra.Command{
			Use:   "authorize",
			Short: "One-time SUID root authorization for deckpal-rootctl",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				log.Println("[DeckPal] Authorizing SUID rootctl...")
				if err := rootctl.Authorize(); err != nil {
					return fmt.Errorf("rootctl authorization failed: %w", err)
				}
				log.Println("[DeckPal] SUID rootctl authorized successfully!")
				return nil
			},
		},
		&cobra.Command{
			Use:   "setup-service",
			Short: "Install deckpal-clash.service via deckpal-rootctl",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				log.Println("[DeckPal] Setting up system clash service via rootctl...")
				if err := clash.SetupSystemService(); err != nil {
					return fmt.Errorf("setup failed: %w", err)
				}
				log.Println("[DeckPal] System clash service configured successfully!")
				return nil
			},
		},
		&cobra.Command{
			Use:   "add-to-steam",
			Short: "Add DeckPal as a Non-Steam Game via steamos-add-to-steam",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				exePath, err := os.Executable()
				if err != nil {
					return fmt.Errorf("failed to locate executable: %w", err)
				}
				if err := steam.AddToSteam(exePath); err != nil {
					return fmt.Errorf("failed to add to Steam: %w", err)
				}
				log.Println("[DeckPal] Added DeckPal to Steam via steamos-add-to-steam!")
				return nil
			},
		},
		&cobra.Command{
			Use:   "uninstall",
			Short: "Completely uninstall DeckPal, its config, desktop entry, and system service",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				desktopPath, _ := steam.GetDesktopEntryPath()
				if err := clash.UninstallAll(desktopPath); err != nil {
					return fmt.Errorf("uninstall failed: %w", err)
				}
				log.Println("[DeckPal] Uninstalled DeckPal cleanly!")
				return nil
			},
		},
		&cobra.Command{
			Use:    "bootstrap",
			Short:  "Run first-launch local initialization (rootctl sync & desktop entry) without GUI",
			Hidden: true,
			Args:   cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				bootstrapLocalFiles()
				return nil
			},
		},
		newFlashPlayCmd(),
	)

	return rootCmd
}

func newFlashPlayCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "flash-play [game-id]",
		Short: "Download (if needed) and launch a Flash game directly with the embedded native Ruffle runtime",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			gameID := "yanlong1"
			if len(args) > 0 && args[0] != "" {
				gameID = args[0]
			}
			store := flash.NewStore("", "")
			ctx := context.Background()
			games, syncErr := store.SyncCatalog(ctx)
			if syncErr != nil {
				log.Printf("[flash] catalog sync warning: %v", syncErr)
			}
			var target *flash.Game
			for i := range games {
				if games[i].ID == gameID {
					target = &games[i]
					break
				}
			}
			if target == nil {
				return fmt.Errorf("unknown Flash game %q", gameID)
			}
			if !target.Installed || target.HasUpdate {
				fmt.Printf("DOWNLOADING %s...\n", target.Name)
				installed, err := store.InstallGame(ctx, *target, nil)
				if err != nil {
					return err
				}
				target = &installed
			}
			resolved, err := store.ResolveForLaunch(*target)
			if err != nil {
				return err
			}
			sess, err := flash.LaunchNative(resolved, nil)
			if err != nil {
				return err
			}
			fmt.Printf("LAUNCHED %s (pid=%d log=%s)\n", resolved.Name, sess.Cmd.Process.Pid, sess.LogPath)
			return sess.Wait()
		},
	}
}

func bootstrapLocalFiles() {
	if rootctl.HasEmbeddedBinary {
		if err := rootctl.ExtractAndSync(); err != nil {
			log.Printf("[rootctl] 同步 Root 执行器警告: %v", err)
		}
	}
	if exePath, err := os.Executable(); err == nil {
		if _, err := steam.EnsureDesktopEntry(exePath); err != nil {
			log.Printf("[steam] 写入桌面快捷方式警告: %v", err)
		}
	}
}

func runGUI() error {
	// 确保 mygo.App.Version() 与编译版本号严格一致，防止 Updater.Check 误判版本。
	mygo.App.SetVersion(strings.TrimPrefix(AppVersion, "v"))

	// 防止 SteamOS 游戏模式注入 GTK_IM_MODULE=Steam 后，mygo 窗口首次获焦即触发
	// gtk_im_context_focus_in 导致一打开应用就弹出虚拟键盘/输入法框。
	_ = os.Setenv("GTK_IM_MODULE", "gtk-im-context-simple")

	log.Println("[DeckPal] Initializing app state with Clash support...")
	app := newAppState()
	defer app.closeQRPush()
	defer app.fmCloseReceive()
	defer app.stopFlashNative()
	log.Printf("[DeckPal] Loaded %d installed Steam games\n", app.gamesCount)

	mygo.App.WhenReady(func() {
		log.Println("[DeckPal] App is ready, creating window...")
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "Deck 搭子",
			Width:     1200,
			Height:    750,
			MinWidth:  960,
			MinHeight: 620,
			Content:   ui.View(app.view),
		})
		log.Println("[DeckPal] Window created successfully")

		// 启动后台原生手柄监听服务
		app.startGamepadPoller()
		// 窗口就绪后异步加载已有缓存封面
		app.loadFlashCovers(app.flashGames)
	})

	log.Println("[DeckPal] Entering App.Run()...")
	if err := mygo.App.Run(); err != nil {
		return err
	}
	log.Println("[DeckPal] App.Run() returned cleanly")
	return nil
}
