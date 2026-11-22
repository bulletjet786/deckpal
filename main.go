package main

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"time"

	"deckhero/pkg/clash"
	"deckhero/pkg/steam"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/game/gamepad"
	"github.com/egoist/mygo/ui"
)

type Tab int

const (
	TabRoulette Tab = iota
	TabClash
	TabSettings
	TabCount
)

type AppState struct {
	win        *mygo.Window
	currentTab Tab
	statusMsg  string
	steamRoot  string

	// Roulette Module
	games       []steam.Game
	selected    *steam.Game
	coverBitmap *ui.Bitmap
	isRolling   bool
	gamesCount  int

	// Clash Module
	clashActive     bool
	clashEnabled    bool
	clashConfigured bool
	clashBusy       bool
	isDesktopMode   bool
	hasUserPassword bool
	clashVersion    string
	clashMode       string
	clashLastPing    string
	subURL           string
	clashFocus       int // 0=打开控制面板, 1=启停加速, 2=开机自启, 3=手机扫码导入, 4=导入并应用
	settingsFocus    int // 0=添加到 Steam, 1=卸载 DeckHero
	confirmUninstall bool
	pushServer       *clash.PushServer
	qrBitmap         *ui.Bitmap
	qrURL            string
	qrOpen           bool
}

func newAppState() *AppState {
	app := &AppState{
		currentTab:      TabRoulette,
		statusMsg:       "DeckHero 就绪",
		clashMode:       "规则分流 (Rule)",
		clashConfigured: clash.IsSystemServiceConfigured(),
		isDesktopMode:   clash.IsDesktopMode(),
		hasUserPassword: clash.HasUserPassword(),
	}

	// 在 Linux/SteamOS 上，静默完成免密自举初始化：解压内核/WebUI + 写入桌面快捷方式
	if runtime.GOOS == "linux" {
		if clash.HasEmbeddedAssets {
			if err := clash.ExtractAssets(); err != nil {
				log.Printf("[clash] 资源提取警告: %v", err)
			}
		}
		if exePath, err := os.Executable(); err == nil {
			_, _ = steam.EnsureDesktopEntry(exePath)
		}
	}

	app.loadGames()
	app.refreshClashStatus()
	return app
}

func (app *AppState) loadGames() {
	root, err := steam.FindSteamRoot()
	if err == nil {
		games, err := steam.ScanInstalledGames(root)
		if err == nil && len(games) > 0 {
			app.steamRoot = root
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

func (app *AppState) loadCover(g *steam.Game) {
	app.coverBitmap = nil
	if g == nil || !g.HasCover || g.CoverPath == "" {
		return
	}
	data, err := os.ReadFile(g.CoverPath)
	if err != nil {
		return
	}
	bm, err := ui.DecodeBitmap(data)
	if err == nil {
		app.coverBitmap = bm
	}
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

func (app *AppState) refreshClashStatus() {
	go func() {
		configured := clash.IsSystemServiceConfigured()
		desktop := clash.IsDesktopMode()
		hasPwd := clash.HasUserPassword()
		active := clash.IsServiceActive()
		enabled := clash.IsServiceEnabled()

		// Check REST API
		ver, apiRunning := clash.CheckController("127.0.0.1", 9090, "deckhero")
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
				app.clashConfigured = configured
				app.isDesktopMode = desktop
				app.hasUserPassword = hasPwd
				app.clashActive = active
				app.clashEnabled = enabled
				app.clashVersion = versionStr
				if active {
					app.clashLastPing = "正常"
				} else {
					app.clashLastPing = "未就绪"
				}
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
	if runtime.GOOS != "linux" {
		app.statusMsg = "macOS 预览模式：加速守护进程仅在 SteamOS 上运行"
		return
	}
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
	if runtime.GOOS != "linux" {
		app.statusMsg = "macOS 预览模式：开机自启仅在 SteamOS 上可用"
		return
	}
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
	if runtime.GOOS != "linux" {
		app.statusMsg = "macOS 预览模式：此操作仅在 SteamOS 上可用"
		return
	}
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

func (app *AppState) triggerSettingsUninstall() {
	if runtime.GOOS != "linux" {
		app.confirmUninstall = false
		app.statusMsg = "macOS 预览模式：卸载功能仅在 SteamOS 上可用"
		return
	}
	if app.clashConfigured && !app.isDesktopMode {
		app.confirmUninstall = false
		app.statusMsg = "已启用网络加速服务，请先切换到桌面模式再点击卸载"
		return
	}
	if !app.confirmUninstall {
		app.confirmUninstall = true
		app.statusMsg = "再次点击或按 A 键将彻底卸载 DeckHero（含全部配置），按 B 取消"
		return
	}
	if app.clashBusy {
		return
	}
	app.clashBusy = true
	app.confirmUninstall = false
	app.statusMsg = "正在彻底卸载 DeckHero..."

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
		os.Exit(0)
	}()
}

func (app *AppState) startGamepadPoller() {
	go func() {
		ticker := time.NewTicker(16 * time.Millisecond) // 60Hz 采样
		defer ticker.Stop()

		var lastState gamepad.State
		var lastStickDir int // 0=center, 1=left, 2=right, 3=up, 4=down

		for range ticker.C {
			pads := gamepad.Pads()
			if len(pads) == 0 {
				lastState = gamepad.State{}
				lastStickDir = 0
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
			lastStickDir = stickDir

			// L1 / LB: 上一个 Tab
			if s.JustPressed(lastState, gamepad.LeftShoulder) {
				if app.win != nil {
					app.win.Update(func() {
						app.currentTab = (app.currentTab + TabCount - 1) % TabCount
						app.confirmUninstall = false
						app.closeQRPush()
						mygo.Haptics.Selection()
					})
				}
			}

			// R1 / RB: 下一个 Tab
			if s.JustPressed(lastState, gamepad.RightShoulder) {
				if app.win != nil {
					app.win.Update(func() {
						app.currentTab = (app.currentTab + 1) % TabCount
						app.confirmUninstall = false
						app.closeQRPush()
						mygo.Haptics.Selection()
					})
				}
			}

			// B 键 (East): 取消卸载确认或关闭扫码面板
			if s.JustPressed(lastState, gamepad.East) {
				if app.win != nil && (app.confirmUninstall || app.qrOpen) {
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
						case TabClash:
							switch app.clashFocus {
							case 0:
								app.triggerClashOpenWebUI()
							case 1:
								app.triggerClashToggleService()
							case 2:
								app.triggerClashToggleAutoStart()
							case 3:
								app.openQRPush()
							case 4:
								app.triggerClashImportSub()
							}
						case TabSettings:
							if app.settingsFocus == 0 {
								app.triggerSettingsAddToSteam()
							} else {
								app.triggerSettingsUninstall()
							}
						}
					})
				}
			}

			// Y 键 (North): 仅在游戏抽选页启动当前游戏
			if s.JustPressed(lastState, gamepad.North) {
				if app.currentTab == TabRoulette {
					app.launch()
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
						case TabClash:
							// 按钮排布：第 1 行 [0, 1, 2]，第 2 行 [3, 4]
							switch {
							case goLeft:
								if app.clashFocus > 0 && app.clashFocus <= 2 {
									app.clashFocus--
									mygo.Haptics.Selection()
								} else if app.clashFocus == 4 {
									app.clashFocus = 3
									mygo.Haptics.Selection()
								}
							case goRight:
								if app.clashFocus >= 0 && app.clashFocus < 2 {
									app.clashFocus++
									mygo.Haptics.Selection()
								} else if app.clashFocus == 3 {
									app.clashFocus = 4
									mygo.Haptics.Selection()
								}
							case goDown:
								if app.clashFocus <= 2 {
									app.clashFocus = 3
									mygo.Haptics.Selection()
								}
							case goUp:
								if app.clashFocus >= 3 {
									app.clashFocus = 0
									mygo.Haptics.Selection()
								}
							}
						case TabSettings:
							if goUp && app.settingsFocus > 0 {
								app.settingsFocus = 0
								app.confirmUninstall = false
								mygo.Haptics.Selection()
							} else if goDown && app.settingsFocus < 1 {
								app.settingsFocus = 1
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

// ----------------- UI 渲染部分 (SteamOS Console Style) -----------------

func (app *AppState) selectedGameIndex() int {
	if app.selected == nil {
		return 0
	}
	for i, g := range app.games {
		if g.AppID == app.selected.AppID {
			return i + 1
		}
	}
	return 0
}

func renderKeyCap(c *ui.Context, key string) {
	ui.Box(c).
		Background(ui.RGBA(255, 255, 255, 0.12)).
		Border(1, ui.RGBA(255, 255, 255, 0.22)).
		Radius(6).
		Padding(2, 7).
		Children(func() {
			ui.Text(c, key).FontSize(11).Bold().TextColor(ui.Hex("#F1F5F9"))
		})
}

func renderKeyHint(c *ui.Context, key, label string) {
	ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
		renderKeyCap(c, key)
		ui.Text(c, label).FontSize(12).TextColor(ui.Hex("#94A3B8"))
	})
}

func (app *AppState) view(c *ui.Context) {
	c.SetTheme(ui.DarkTheme())

	// 键盘快捷键监听
	c.OnShortcut(0, ui.KeySpace, func() {
		if app.currentTab == TabRoulette {
			app.roll()
		}
	})
	c.OnShortcut(0, ui.KeyEnter, func() {
		if app.currentTab == TabRoulette {
			app.launch()
		}
	})

	// 根容器：SteamOS 深蓝黑渐变画布
	ui.Column(c).
		Fill().
		LinearGradient(ui.LinearGradient{
			From:  ui.Hex("#0A0F1A"),
			To:    ui.Hex("#131D31"),
			Angle: 155,
			Oklab: true,
		}).
		Children(func() {
			// 1. 顶部悬浮主机导航栏
			ui.Row(c).
				AlignItems(ui.Center).
				Padding(18, 32).
				Gap(16).
				Children(func() {
					// 品牌标识
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Box(c).
							Size(10, 24).
							Radius(5).
							LinearGradient(ui.LinearGradient{
								From:  ui.Hex("#38BDF8"),
								To:    ui.Hex("#1A9FFF"),
								Angle: 180,
							})
						ui.Text(c, "DeckHero").FontSize(20).Bold().TextColor(ui.Hex("#F8FAFC"))
					})

					ui.Spacer(c)

					// 居中胶囊导航栏
					ui.Row(c).
						AlignItems(ui.Center).
						Gap(6).
						Padding(5, 8).
						Radius(999).
						Background(ui.RGBA(15, 23, 42, 0.80)).
						Border(1, ui.RGBA(255, 255, 255, 0.08)).
						Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.35)).
						Children(func() {
							renderKeyCap(c, "L1")

							navTabs := []struct {
								tab   Tab
								label string
							}{
								{TabRoulette, "游戏抽选"},
								{TabClash, "网络加速"},
								{TabSettings, "设置"},
							}

							for _, item := range navTabs {
								isSelected := (app.currentTab == item.tab)
								btn := ui.Button(c, item.label).
									FontSize(14).
									Padding(8, 22).
									Radius(999)

								if isSelected {
									btn.LinearGradient(ui.LinearGradient{
										From:  ui.Hex("#1A9FFF"),
										To:    ui.Hex("#0070F3"),
										Angle: 135,
									}).
										TextColor(ui.Hex("#FFFFFF")).
										Bold().
										Shadow(0, 4, 14, 0, ui.RGBA(26, 159, 255, 0.40))
								} else {
									btn.Background(ui.Transparent).
										Border(0, ui.Transparent).
										TextColor(ui.Hex("#94A3B8"))
								}

								targetTab := item.tab
								if btn.Clicked() {
									app.currentTab = targetTab
									mygo.Haptics.Selection()
								}
							}

							renderKeyCap(c, "R1")
						})

					ui.Spacer(c)

					// 右侧极简状态胶囊
					dotColor := ui.Hex("#64748B")
					statusText := "加速未开启"
					textColor := ui.Hex("#94A3B8")
					if app.clashActive {
						dotColor = ui.Hex("#10B981")
						statusText = "加速运行中"
						textColor = ui.Hex("#E2E8F0")
					}
					ui.Row(c).
						AlignItems(ui.Center).
						Gap(8).
						Padding(7, 14).
						Radius(999).
						Background(ui.RGBA(15, 23, 42, 0.65)).
						Border(1, ui.RGBA(255, 255, 255, 0.08)).
						Children(func() {
							ui.Box(c).Size(8, 8).Radius(4).Background(dotColor)
							ui.Text(c, statusText).FontSize(13).TextColor(textColor)
						})
				})

			// 2. 主舞台区域（无分割线，居中呼吸感）
			ui.Scroll(c).Grow(1).Padding(12, 40).Children(func() {
				switch app.currentTab {
				case TabRoulette:
					app.viewRoulette(c)
				case TabClash:
					app.viewClash(c)
				case TabSettings:
					app.viewSettings(c)
				}
			})

			// 3. 底部主机键帽提示条
			ui.Row(c).
				AlignItems(ui.Center).
				Padding(12, 32).
				Gap(20).
				Background(ui.RGBA(7, 10, 18, 0.82)).
				Border(1, ui.RGBA(255, 255, 255, 0.05)).
				Children(func() {
					renderKeyHint(c, "L1 / R1", "切换页面")
					switch app.currentTab {
					case TabRoulette:
						renderKeyHint(c, "A", "随机抽选")
						renderKeyHint(c, "Y", "启动游戏")
						renderKeyHint(c, "◀ ▶", "切换游戏")
					case TabClash:
						renderKeyHint(c, "◀ ▶ ▲ ▼", "选择操作")
						renderKeyHint(c, "A", "确认执行")
						if app.qrOpen {
							renderKeyHint(c, "B", "关闭二维码")
						}
					case TabSettings:
						renderKeyHint(c, "▲ ▼", "选择操作")
						renderKeyHint(c, "A", "确认执行")
						if app.confirmUninstall {
							renderKeyHint(c, "B", "取消")
						}
					}

					ui.Spacer(c)

					ui.Text(c, app.statusMsg).FontSize(12).TextColor(ui.Hex("#64748B"))
				})
		})
}

// 游戏抽选主舞台：大屏双栏海报 Hero 布局
func (app *AppState) viewRoulette(c *ui.Context) {
	ui.Column(c).Fill().Center().Children(func() {
		if app.selected != nil {
			posterBorder := ui.RGBA(255, 255, 255, 0.14)
			posterShadow := ui.RGBA(0, 0, 0, 0.60)
			if app.isRolling {
				posterBorder = ui.Hex("#38BDF8")
				posterShadow = ui.RGBA(56, 189, 248, 0.35)
			}

			ui.Row(c).AlignItems(ui.Center).Gap(52).Children(func() {
				// 左侧：大尺寸竖版游戏海报
				if app.coverBitmap != nil {
					ui.Image(c, app.coverBitmap).
						Size(240, 360).
						Radius(16).
						Fit(ui.Cover).
						Border(2, posterBorder).
						Shadow(0, 20, 44, 0, posterShadow)
				} else {
					ui.Column(c).
						Size(240, 360).
						Center().
						Radius(16).
						LinearGradient(ui.LinearGradient{
							From:  ui.Hex("#1E293B"),
							To:    ui.Hex("#0F172A"),
							Angle: 160,
						}).
						Border(2, posterBorder).
						Shadow(0, 20, 44, 0, posterShadow).
						Padding(24).
						Gap(12).
						Children(func() {
							ui.Text(c, app.selected.Name).
								FontSize(20).
								Bold().
								TextAlign(ui.Center).
								TextColor(ui.Hex("#E2E8F0"))
							ui.Text(c, "暂无封面海报").
								FontSize(12).
								TextColor(ui.Hex("#64748B"))
						})
				}

				// 右侧：大标题 + 元信息 + 主机级大号操作按钮
				ui.Column(c).Width(460).Gap(18).Children(func() {
					// 顶部眉毛标签
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Box(c).
							Background(ui.RGBA(56, 189, 248, 0.14)).
							Border(1, ui.RGBA(56, 189, 248, 0.30)).
							Radius(6).
							Padding(4, 10).
							Children(func() {
								ui.Text(c, fmt.Sprintf("游戏库  %d / %d", app.selectedGameIndex(), app.gamesCount)).
									FontSize(12).
									Bold().
									TextColor(ui.Hex("#38BDF8"))
							})
					})

					// 超大游戏标题
					ui.Text(c, app.selected.Name).
						FontSize(34).
						Bold().
						TextColor(ui.Hex("#F8FAFC"))

					// 安装目录副信息
					if app.selected.InstallDir != "" {
						ui.Text(c, app.selected.InstallDir).
							FontSize(14).
							TextColor(ui.Hex("#64748B"))
					}

					// 核心双操作大按钮
					ui.Row(c).Gap(14).Padding(10, 0).Children(func() {
						if ui.Button(c, "启动游戏").
							FontSize(16).
							Bold().
							Padding(14, 34).
							Radius(12).
							LinearGradient(ui.LinearGradient{
								From:  ui.Hex("#1A9FFF"),
								To:    ui.Hex("#0068E8"),
								Angle: 135,
							}).
							TextColor(ui.Hex("#FFFFFF")).
							Shadow(0, 8, 24, 0, ui.RGBA(26, 159, 255, 0.38)).
							Clicked() {
							app.launch()
							c.Toast(fmt.Sprintf("正在唤起 Steam 启动《%s》", app.selected.Name))
						}

						rollLabel := "随机换一个"
						if app.isRolling {
							rollLabel = "正在抽取..."
						}
						if ui.Button(c, rollLabel).
							FontSize(16).
							Padding(14, 28).
							Radius(12).
							Background(ui.RGBA(255, 255, 255, 0.08)).
							Border(1, ui.RGBA(255, 255, 255, 0.14)).
							TextColor(ui.Hex("#F1F5F9")).
							Clicked() {
							app.roll()
						}
					})

					// 轻量化左右切换控制
					if len(app.games) > 1 {
						ui.Row(c).Gap(10).Children(func() {
							if ui.Button(c, "◀  上一款").
								FontSize(13).
								Padding(8, 16).
								Radius(8).
								Background(ui.RGBA(255, 255, 255, 0.04)).
								Border(1, ui.RGBA(255, 255, 255, 0.08)).
								TextColor(ui.Hex("#94A3B8")).
								Clicked() {
								app.navigateGame(-1)
							}
							if ui.Button(c, "下一款  ▶").
								FontSize(13).
								Padding(8, 16).
								Radius(8).
								Background(ui.RGBA(255, 255, 255, 0.04)).
								Border(1, ui.RGBA(255, 255, 255, 0.08)).
								TextColor(ui.Hex("#94A3B8")).
								Clicked() {
								app.navigateGame(1)
							}
						})
					}
				})
			})
		} else {
			ui.Column(c).
				Center().
				Gap(14).
				Padding(40).
				Radius(16).
				Background(ui.RGBA(24, 33, 49, 0.72)).
				Border(1, ui.RGBA(255, 255, 255, 0.08)).
				Children(func() {
					ui.Text(c, "未检测到已安装的 Steam 游戏").FontSize(22).Bold().TextColor(ui.Hex("#F8FAFC"))
					ui.Text(c, "请先在 Steam 中安装游戏后重新打开 DeckHero").
						FontSize(14).
						TextColor(ui.Hex("#94A3B8"))
				})
		}
	})
}

// Clash 网络加速主舞台：居中精致主机卡片
func (app *AppState) viewClash(c *ui.Context) {
	ui.Column(c).Fill().AlignItems(ui.Center).Padding(12, 0).Children(func() {
		ui.Column(c).Width(780).Gap(18).Children(func() {
			// macOS 本地测试提示栏
			if runtime.GOOS != "linux" {
				ui.Row(c).
					Padding(12, 16).
					Radius(12).
					Background(ui.RGBA(56, 189, 248, 0.10)).
					Border(1, ui.RGBA(56, 189, 248, 0.25)).
					Children(func() {
						ui.Text(c, "macOS 本地预览模式 · Linux 内核已自动排除，后台加速服务仅在 SteamOS 上运行").
							FontSize(13).TextColor(ui.Hex("#7DD3FC"))
					})
			}

			// SteamOS 首次授权引导栏（仅当尚未配置 Polkit + 系统服务时显示）
			if runtime.GOOS == "linux" && !app.clashConfigured {
				if !app.isDesktopMode {
					ui.Row(c).
						Padding(14, 18).
						Radius(12).
						Background(ui.RGBA(245, 158, 11, 0.12)).
						Border(1, ui.RGBA(245, 158, 11, 0.35)).
						Children(func() {
							ui.Text(c, "首次开启网络加速：请先切换到「桌面模式」打开 DeckHero 完成一次授权，之后在游戏模式即可永久免密启停。").
								FontSize(13).TextColor(ui.Hex("#FCD34D"))
						})
				} else if !app.hasUserPassword {
					ui.Row(c).
						AlignItems(ui.Center).
						Gap(14).
						Padding(14, 18).
						Radius(12).
						Background(ui.RGBA(239, 68, 68, 0.14)).
						Border(1, ui.RGBA(239, 68, 68, 0.40)).
						Children(func() {
							ui.Text(c, "当前 Steam Deck 尚未设置用户密码，请先设置密码后再点击授权启动。").
								FontSize(13).TextColor(ui.Hex("#FCA5A5"))
							ui.Spacer(c)
							if ui.Button(c, "打开密码设置").
								FontSize(13).
								Bold().
								Padding(8, 14).
								Radius(8).
								Background(ui.Hex("#DC2626")).
								TextColor(ui.Hex("#FFFFFF")).
								Clicked() {
								if err := clash.OpenPasswordSettings(); err != nil {
									c.Toast(err.Error())
								} else {
									c.Toast("已打开系统用户设置，设好密码后返回点击启动即可")
								}
							}
						})
				} else {
					ui.Row(c).
						Padding(14, 18).
						Radius(12).
						Background(ui.RGBA(56, 189, 248, 0.10)).
						Border(1, ui.RGBA(56, 189, 248, 0.28)).
						Children(func() {
							ui.Text(c, "首次使用需授权一次：点击下方「首次授权并启动」输入一次密码，即可完成持久化配置，此后终身免密。").
								FontSize(13).TextColor(ui.Hex("#7DD3FC"))
						})
				}
			}

			// 主状态与控制大卡片
			ui.Column(c).
				Radius(16).
				Background(ui.RGBA(24, 33, 49, 0.88)).
				Border(1, ui.RGBA(255, 255, 255, 0.08)).
				Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.40)).
				Padding(24).
				Gap(20).
				Children(func() {
					// 状态标题行
					ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
						statusDot := ui.Hex("#F59E0B")
						statusTitle := "网络加速未启动"
						if app.clashActive {
							statusDot = ui.Hex("#10B981")
							statusTitle = "网络加速运行中"
						}
						ui.Box(c).Size(12, 12).Radius(6).Background(statusDot)
						ui.Text(c, statusTitle).FontSize(22).Bold().TextColor(ui.Hex("#F8FAFC"))

						ui.Spacer(c)

						autoLabel := "开机自启 · 关闭"
						autoBg := ui.RGBA(255, 255, 255, 0.06)
						autoFg := ui.Hex("#94A3B8")
						if app.clashEnabled {
							autoLabel = "开机自启 · 已开启"
							autoBg = ui.RGBA(16, 185, 129, 0.15)
							autoFg = ui.Hex("#34D399")
						}
						ui.Box(c).
							Background(autoBg).
							Radius(999).
							Padding(5, 12).
							Children(func() {
								ui.Text(c, autoLabel).FontSize(12).Bold().TextColor(autoFg)
							})
					})

					// 指标信息条（3 列精致数据块）
					ui.Row(c).Gap(12).Children(func() {
						renderMetric := func(label, val string) {
							ui.Column(c).
								Grow(1).
								Padding(12, 14).
								Radius(10).
								Background(ui.RGBA(11, 16, 27, 0.65)).
								Border(1, ui.RGBA(255, 255, 255, 0.05)).
								Gap(4).
								Children(func() {
									ui.Text(c, label).FontSize(11).TextColor(ui.Hex("#64748B"))
									ui.Text(c, val).FontSize(14).Bold().TextColor(ui.Hex("#E2E8F0"))
								})
						}
						renderMetric("内核版本", app.clashVersion)
						renderMetric("混合代理端口", "127.0.0.1:7890")
						renderMetric("控制面板地址", "127.0.0.1:9090")
					})

					// 主操作按钮行（带手柄焦点高亮环）
					ui.Row(c).Gap(12).Children(func() {
						webBtn := ui.Button(c, "打开控制面板").
							FontSize(15).
							Bold().
							Padding(12, 24).
							Radius(10).
							LinearGradient(ui.LinearGradient{
								From:  ui.Hex("#1A9FFF"),
								To:    ui.Hex("#0068E8"),
								Angle: 135,
							}).
							TextColor(ui.Hex("#FFFFFF"))
						if app.clashFocus == 0 {
							webBtn.Border(2.5, ui.Hex("#E0F2FE")).
								Shadow(0, 0, 20, 0, ui.RGBA(56, 189, 248, 0.65))
						} else {
							webBtn.Shadow(0, 6, 18, 0, ui.RGBA(26, 159, 255, 0.25))
						}
						if webBtn.Clicked() {
							app.clashFocus = 0
							app.triggerClashOpenWebUI()
							c.Toast("正在打开 MetaCubeXD 控制面板")
						}

						if !app.clashActive {
							startLabel := "启动加速"
							if app.clashBusy {
								startLabel = "正在处理..."
							} else if runtime.GOOS == "linux" && !app.clashConfigured {
								startLabel = "首次授权并启动"
							}
							startBtn := ui.Button(c, startLabel).
								FontSize(15).
								Padding(12, 22).
								Radius(10).
								Background(ui.RGBA(16, 185, 129, 0.16)).
								TextColor(ui.Hex("#34D399")).
								Bold()
							if app.clashFocus == 1 {
								startBtn.Border(2.5, ui.Hex("#38BDF8")).
									Shadow(0, 0, 18, 0, ui.RGBA(56, 189, 248, 0.55))
							} else {
								startBtn.Border(1, ui.RGBA(16, 185, 129, 0.35))
							}
							if startBtn.Clicked() {
								app.clashFocus = 1
								app.triggerClashToggleService()
							}
						} else {
							stopLabel := "停止加速"
							if app.clashBusy {
								stopLabel = "正在处理..."
							}
							stopBtn := ui.Button(c, stopLabel).
								FontSize(15).
								Padding(12, 22).
								Radius(10).
								Background(ui.RGBA(239, 68, 68, 0.14)).
								TextColor(ui.Hex("#FCA5A5")).
								Bold()
							if app.clashFocus == 1 {
								stopBtn.Border(2.5, ui.Hex("#38BDF8")).
									Shadow(0, 0, 18, 0, ui.RGBA(56, 189, 248, 0.55))
							} else {
								stopBtn.Border(1, ui.RGBA(239, 68, 68, 0.35))
							}
							if stopBtn.Clicked() {
								app.clashFocus = 1
								app.triggerClashToggleService()
							}
						}

						autoBtnLabel := "开启自启"
						autoTextColor := ui.Hex("#E2E8F0")
						if app.clashEnabled {
							autoBtnLabel = "关闭自启"
							autoTextColor = ui.Hex("#94A3B8")
						}
						autoBtn := ui.Button(c, autoBtnLabel).
							FontSize(15).
							Padding(12, 20).
							Radius(10).
							Background(ui.RGBA(255, 255, 255, 0.06)).
							TextColor(autoTextColor)
						if app.clashFocus == 2 {
							autoBtn.Border(2.5, ui.Hex("#38BDF8")).
								Shadow(0, 0, 18, 0, ui.RGBA(56, 189, 248, 0.55))
						} else {
							autoBtn.Border(1, ui.RGBA(255, 255, 255, 0.12))
						}
						if autoBtn.Clicked() {
							app.clashFocus = 2
							app.triggerClashToggleAutoStart()
						}
					})
				})

			// 原生 UI 订阅导入卡片（支持手机扫码免打字推送 + 手动粘贴）
			ui.Column(c).
				Radius(16).
				Background(ui.RGBA(24, 33, 49, 0.88)).
				Border(1, ui.RGBA(255, 255, 255, 0.08)).
				Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, 0.32)).
				Padding(24).
				Gap(14).
				Children(func() {
					ui.Row(c).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Gap(4).Children(func() {
							ui.Text(c, "订阅配置").FontSize(16).Bold().TextColor(ui.Hex("#F8FAFC"))
							ui.Text(c, "推荐用手机扫码推送订阅链接，免去掌机打字；也可直接粘贴链接导入。").
								FontSize(13).
								TextColor(ui.Hex("#94A3B8"))
						})
						ui.Spacer(c)

						qrBtnLabel := "手机扫码导入"
						if app.qrOpen {
							qrBtnLabel = "收起二维码"
						}
						qrBtn := ui.Button(c, qrBtnLabel).
							FontSize(14).
							Bold().
							Padding(10, 20).
							Radius(10).
							Background(ui.RGBA(56, 189, 248, 0.16)).
							TextColor(ui.Hex("#38BDF8"))
						if app.clashFocus == 3 {
							qrBtn.Border(2.5, ui.Hex("#38BDF8")).
								Shadow(0, 0, 18, 0, ui.RGBA(56, 189, 248, 0.55))
						} else {
							qrBtn.Border(1, ui.RGBA(56, 189, 248, 0.35))
						}
						if qrBtn.Clicked() {
							app.clashFocus = 3
							app.openQRPush()
						}
					})

					// 展开的手机扫码推送面板
					if app.qrOpen && app.qrBitmap != nil {
						ui.Row(c).
							AlignItems(ui.Center).
							Gap(24).
							Padding(18).
							Radius(12).
							Background(ui.RGBA(11, 16, 27, 0.78)).
							Border(1, ui.RGBA(56, 189, 248, 0.30)).
							Children(func() {
								ui.Box(c).
									Padding(8).
									Radius(12).
									Background(ui.Hex("#FFFFFF")).
									Children(func() {
										ui.Image(c, app.qrBitmap).Size(168, 168).Fit(ui.Contain)
									})

								ui.Column(c).Grow(1).Gap(10).Children(func() {
									ui.Text(c, "手机扫码推送订阅").FontSize(16).Bold().TextColor(ui.Hex("#F8FAFC"))
									ui.Text(c, "1. 确保手机与 Steam Deck 连接在同一个 Wi-Fi 下").
										FontSize(13).TextColor(ui.Hex("#CBD5E1"))
									ui.Text(c, "2. 用手机相机或微信扫描左侧二维码，粘贴订阅链接点发送").
										FontSize(13).TextColor(ui.Hex("#CBD5E1"))
									ui.Text(c, "3. 掌机将自动接收、合并配置并重启加速服务").
										FontSize(13).TextColor(ui.Hex("#CBD5E1"))
									ui.Text(c, app.qrURL).FontSize(12).TextColor(ui.Hex("#38BDF8"))
								})
							})
					}

					ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(2, 0).Children(func() {
						ui.TextInput(c, &app.subURL).
							Placeholder("https://...").
							Grow(1)

						importLabel := "导入并应用"
						if app.clashBusy {
							importLabel = "导入中..."
						}
						importBtn := ui.Button(c, importLabel).
							FontSize(14).
							Bold().
							Padding(10, 22).
							Radius(10).
							Background(ui.RGBA(255, 255, 255, 0.10)).
							TextColor(ui.Hex("#F8FAFC"))
						if app.clashFocus == 4 {
							importBtn.Border(2.5, ui.Hex("#38BDF8")).
								Shadow(0, 0, 18, 0, ui.RGBA(56, 189, 248, 0.55))
						} else {
							importBtn.Border(1, ui.RGBA(255, 255, 255, 0.16))
						}
						if importBtn.Clicked() {
							app.clashFocus = 4
							app.triggerClashImportSub()
						}
					})
				})
		})
	})
}

// 设置页面主舞台：居中极简卡片（支持手柄 ▲/▼ 选择与 A 键确认）
func (app *AppState) viewSettings(c *ui.Context) {
	ui.Column(c).Fill().AlignItems(ui.Center).Padding(12, 0).Children(func() {
		ui.Column(c).Width(780).Gap(18).Children(func() {
			// 卡片 1：添加到 Steam 游戏模式
			ui.Column(c).
				Radius(16).
				Background(ui.RGBA(24, 33, 49, 0.88)).
				Border(1, ui.RGBA(255, 255, 255, 0.08)).
				Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.40)).
				Padding(24).
				Gap(14).
				Children(func() {
					ui.Text(c, "添加到 Steam 游戏模式").FontSize(18).Bold().TextColor(ui.Hex("#F8FAFC"))
					ui.Text(c, "通过 SteamOS 官方接口注册到「非 Steam 游戏」库，之后即可在游戏模式直接全屏启动并用手柄操作。").
						FontSize(14).
						TextColor(ui.Hex("#94A3B8"))

					ui.Row(c).Padding(6, 0).Children(func() {
						addBtn := ui.Button(c, "添加到 Steam 游戏模式").
							FontSize(15).
							Bold().
							Padding(12, 26).
							Radius(10).
							LinearGradient(ui.LinearGradient{
								From:  ui.Hex("#1A9FFF"),
								To:    ui.Hex("#0068E8"),
								Angle: 135,
							}).
							TextColor(ui.Hex("#FFFFFF"))
						if app.settingsFocus == 0 {
							addBtn.Border(2.5, ui.Hex("#E0F2FE")).
								Shadow(0, 0, 20, 0, ui.RGBA(56, 189, 248, 0.60))
						} else {
							addBtn.Shadow(0, 6, 18, 0, ui.RGBA(26, 159, 255, 0.25))
						}
						if addBtn.Clicked() {
							app.settingsFocus = 0
							app.confirmUninstall = false
							app.triggerSettingsAddToSteam()
							c.Toast(app.statusMsg)
						}
					})

					ui.Text(c, "如需移除，请在 Steam 库中右键 DeckHero ➔ 管理 ➔ 从库中移除非 Steam 游戏。").
						FontSize(12).
						TextColor(ui.Hex("#64748B"))
				})

			// 卡片 2：彻底卸载 DeckHero
			ui.Column(c).
				Radius(16).
				Background(ui.RGBA(24, 33, 49, 0.88)).
				Border(1, ui.RGBA(239, 68, 68, 0.18)).
				Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.40)).
				Padding(24).
				Gap(14).
				Children(func() {
					ui.Text(c, "卸载 DeckHero").FontSize(18).Bold().TextColor(ui.Hex("#F8FAFC"))
					ui.Text(c, "彻底移除程序本体、内核、全部配置（~/.config/deckhero）以及系统网络加速服务，零残留。").
						FontSize(14).
						TextColor(ui.Hex("#94A3B8"))

					if runtime.GOOS == "linux" && app.clashConfigured && !app.isDesktopMode {
						ui.Row(c).
							Padding(10, 14).
							Radius(8).
							Background(ui.RGBA(245, 158, 11, 0.12)).
							Border(1, ui.RGBA(245, 158, 11, 0.30)).
							Children(func() {
								ui.Text(c, "当前已启用系统级网络加速，请切换到「桌面模式」点击卸载以彻底清理系统服务。").
									FontSize(12).TextColor(ui.Hex("#FCD34D"))
							})
					}

					ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(6, 0).Children(func() {
						uninstallLabel := "卸载 DeckHero"
						btnBg := ui.RGBA(239, 68, 68, 0.14)
						btnFg := ui.Hex("#FCA5A5")
						if app.confirmUninstall {
							uninstallLabel = "再次点击确认彻底卸载"
							btnBg = ui.Hex("#DC2626")
							btnFg = ui.Hex("#FFFFFF")
						}
						unBtn := ui.Button(c, uninstallLabel).
							FontSize(15).
							Bold().
							Padding(12, 24).
							Radius(10).
							Background(btnBg).
							TextColor(btnFg)
						if app.settingsFocus == 1 {
							unBtn.Border(2.5, ui.Hex("#38BDF8")).
								Shadow(0, 0, 18, 0, ui.RGBA(56, 189, 248, 0.55))
						} else {
							unBtn.Border(1, ui.RGBA(239, 68, 68, 0.35))
						}
						if unBtn.Clicked() {
							app.settingsFocus = 1
							app.triggerSettingsUninstall()
						}

						if app.confirmUninstall {
							if ui.Button(c, "取消").
								FontSize(14).
								Padding(12, 18).
								Radius(10).
								Background(ui.RGBA(255, 255, 255, 0.08)).
								Border(1, ui.RGBA(255, 255, 255, 0.14)).
								TextColor(ui.Hex("#E2E8F0")).
								Clicked() {
								app.confirmUninstall = false
								app.statusMsg = "已取消卸载"
							}
						}
					})
				})
		})
	})
}

// ----------------- 程序入口 -----------------

func main() {
	// 防止 SteamOS 游戏模式注入 GTK_IM_MODULE=Steam 后，mygo 窗口首次获焦即触发
	// gtk_im_context_focus_in 导致一打开应用就弹出虚拟键盘/输入法框。
	if runtime.GOOS == "linux" {
		_ = os.Setenv("GTK_IM_MODULE", "gtk-im-context-simple")
	}

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--extract":
			log.Println("[DeckHero] Extracting embedded assets...")
			if err := clash.ExtractAssets(); err != nil {
				log.Fatalf("[DeckHero] Extract failed: %v", err)
			}
			log.Println("[DeckHero] Assets extracted successfully!")
			return
		case "--setup-service":
			log.Println("[DeckHero] Setting up system clash service & polkit rule...")
			if err := clash.SetupSystemService(); err != nil {
				log.Fatalf("[DeckHero] Setup failed: %v", err)
			}
			log.Println("[DeckHero] System clash service configured successfully!")
			return
		case "--add-to-steam":
			exePath, err := os.Executable()
			if err != nil {
				log.Fatalf("[DeckHero] Failed to locate executable: %v", err)
			}
			if err := steam.AddToSteam(exePath); err != nil {
				log.Fatalf("[DeckHero] Failed to add to Steam: %v", err)
			}
			log.Println("[DeckHero] Added DeckHero to Steam via steamos-add-to-steam!")
			return
		case "-h", "--help":
			fmt.Println("DeckHero - Steam Deck Native Toolbox")
			fmt.Println("Usage:")
			fmt.Println("  deckhero                 Launch native GUI")
			fmt.Println("  deckhero --extract       Extract embedded mihomo & webui assets")
			fmt.Println("  deckhero --setup-service One-time setup of deckhero-clash.service & polkit rule")
			fmt.Println("  deckhero --add-to-steam  Add DeckHero as a Non-Steam Game via steamos-add-to-steam")
			return
		}
	}

	log.Println("[DeckHero] Initializing app state with Clash support...")
	app := newAppState()
	log.Printf("[DeckHero] Loaded %d installed Steam games\n", app.gamesCount)

	mygo.App.WhenReady(func() {
		log.Println("[DeckHero] App is ready, creating window...")
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "DeckHero",
			Width:     1200,
			Height:    750,
			MinWidth:  960,
			MinHeight: 620,
			Content:   ui.View(app.view),
		})
		log.Println("[DeckHero] Window created successfully")

		// 启动后台原生手柄监听服务
		app.startGamepadPoller()
	})

	log.Println("[DeckHero] Entering App.Run()...")
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	log.Println("[DeckHero] App.Run() returned cleanly")
}
