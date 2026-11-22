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
	clashLastPing   string
	subURL          string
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

func (app *AppState) startGamepadPoller() {
	go func() {
		ticker := time.NewTicker(16 * time.Millisecond) // 60Hz 采样
		defer ticker.Stop()

		var lastState gamepad.State

		for range ticker.C {
			pads := gamepad.Pads()
			if len(pads) == 0 {
				lastState = gamepad.State{}
				continue
			}

			s := pads[0].State()

			// L1 / LB: 上一个 Tab
			if s.JustPressed(lastState, gamepad.LeftShoulder) {
				if app.win != nil {
					app.win.Update(func() {
						app.currentTab = (app.currentTab + TabCount - 1) % TabCount
						mygo.Haptics.Selection()
					})
				}
			}

			// R1 / RB: 下一个 Tab
			if s.JustPressed(lastState, gamepad.RightShoulder) {
				if app.win != nil {
					app.win.Update(func() {
						app.currentTab = (app.currentTab + 1) % TabCount
						mygo.Haptics.Selection()
					})
				}
			}

			// A 键 (South): 抽选页面触发抽奖
			if s.JustPressed(lastState, gamepad.South) {
				if app.currentTab == TabRoulette {
					app.roll()
				}
			}

			// Y 键 (North): 启动当前游戏
			if s.JustPressed(lastState, gamepad.North) {
				app.launch()
			}

			// X 键 (West): 刷新游戏库与网络状态
			if s.JustPressed(lastState, gamepad.West) {
				if app.win != nil {
					app.win.Update(func() {
						app.loadGames()
						app.refreshClashStatus()
						mygo.Haptics.Light()
					})
				}
			}

			// 十字键左 / 右：在游戏抽选中手动切换游戏
			if app.currentTab == TabRoulette {
				if s.JustPressed(lastState, gamepad.Left) {
					if app.win != nil && len(app.games) > 1 {
						app.win.Update(func() {
							app.navigateGame(-1)
						})
					}
				} else if s.JustPressed(lastState, gamepad.Right) {
					if app.win != nil && len(app.games) > 1 {
						app.win.Update(func() {
							app.navigateGame(1)
						})
					}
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
	app.statusMsg = fmt.Sprintf("已切换到《%s》", app.selected.Name)
	mygo.Haptics.Selection()
}

// ----------------- UI 渲染部分 -----------------

func (app *AppState) view(c *ui.Context) {
	c.SetTheme(ui.DarkTheme())

	// 键盘快捷键监听
	c.OnShortcut(0, ui.KeySpace, func() {
		if app.currentTab == TabRoulette {
			app.roll()
		}
	})
	c.OnShortcut(0, ui.KeyEnter, func() {
		app.launch()
	})

	// 根容器
	ui.Column(c).Fill().Padding(16).Gap(12).Children(func() {
		// 1. 顶栏
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, "🎮 DeckHero").FontSize(22).Bold().TextColor(ui.Hex("#FFFFFF"))
			ui.Text(c, "Steam Deck 掌机全能工具箱").FontSize(13).TextColor(ui.Hex("#8E9297"))

			ui.Spacer(c)

			ui.Badge(c, fmt.Sprintf("已安装游戏: %d 款", app.gamesCount))
			if app.clashActive {
				ui.Badge(c, "网络加速: 运行中")
			} else {
				ui.Badge(c, "网络加速: 未运行")
			}
		})

		ui.Divider(c)

		// 2. 主区域：左侧导航栏 + 右侧功能主舞台
		ui.Row(c).Grow(1).Gap(14).Children(func() {
			// 左侧导航侧边栏 (Sidebar)
			ui.Column(c).Width(180).Gap(8).Children(func() {
				navTabs := []struct {
					tab   Tab
					label string
				}{
					{TabRoulette, "🎲 游戏抽选"},
					{TabClash, "🌐 网络加速"},
					{TabSettings, "⚙️ 设置"},
				}

				for _, item := range navTabs {
					isSelected := (app.currentTab == item.tab)
					btn := ui.Button(c, item.label).
						Padding(12, 16).
						Radius(8)

					if isSelected {
						btn.Background(ui.Hex("#1A9FFF")).TextColor(ui.Hex("#FFFFFF")).Bold()
					} else {
						btn.TextColor(ui.Hex("#C4C9D4"))
					}

					targetTab := item.tab
					if btn.Clicked() {
						app.currentTab = targetTab
						mygo.Haptics.Selection()
					}
				}
			})

			// 分割竖线
			ui.Divider(c).Vertical()

			// 右侧功能主舞台 (Stage)
			ui.Scroll(c).Grow(1).Padding(12, 16).Children(func() {
				switch app.currentTab {
				case TabRoulette:
					app.viewRoulette(c)
				case TabClash:
					app.viewClash(c)
				case TabSettings:
					app.viewSettings(c)
				}
			})
		})

		ui.Divider(c)

		// 3. 底部手柄提示条与状态栏
		ui.Row(c).AlignItems(ui.Center).Gap(16).Children(func() {
			// 控制器快捷键引导文字
			ui.Text(c, "[L1/R1] 切换标签   [A] 确定/抽取   [Y] 启动游戏   [X] 刷新").
				FontSize(12).
				Bold().
				TextColor(ui.Hex("#1A9FFF"))

			ui.Spacer(c)

			// 动态状态提示
			ui.Text(c, app.statusMsg).FontSize(12).TextColor(ui.Hex("#8E9297"))
		})
	})
}

// 游戏抽选主舞台
func (app *AppState) viewRoulette(c *ui.Context) {
	ui.Column(c).Fill().Center().Gap(16).Children(func() {
		if app.selected != nil {
			// 游戏垂直封面
			if app.coverBitmap != nil {
				ui.Image(c, app.coverBitmap).
					Size(190, 285).
					Radius(10).
					Fit(ui.Cover).
					Border(2, ui.Hex("#3A3F4B"))
			} else {
				ui.Column(c).
					Size(190, 285).
					Center().
					Radius(10).
					Background(ui.Hex("#1E222B")).
					Border(2, ui.Hex("#3A3F4B")).
					Padding(16).
					Gap(10).
					Children(func() {
						ui.Text(c, "🎮").FontSize(48)
						ui.Text(c, app.selected.Name).
							FontSize(16).
							Bold().
							TextAlign(ui.Center)
					})
			}

			// 游戏标题
			ui.Text(c, app.selected.Name).
				FontSize(26).
				Bold().
				TextAlign(ui.Center)

			// AppID 与目录
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("AppID: %s", app.selected.AppID)).
					FontSize(13).
					TextColor(ui.Hex("#8E9297"))
				if app.selected.InstallDir != "" {
					ui.Text(c, "·").TextColor(ui.Hex("#555B66"))
					ui.Text(c, app.selected.InstallDir).
						FontSize(13).
						TextColor(ui.Hex("#8E9297"))
				}
			})

			// 核心操作按钮
			ui.Row(c).Gap(16).Center().Children(func() {
				rollLabel := "🎲 随机抽一个！ (A)"
				if app.isRolling {
					rollLabel = "🎲 正在抽取中..."
				}
				if ui.Button(c, rollLabel).Padding(12, 24).Radius(8).Clicked() {
					app.roll()
				}

				if ui.PrimaryButton(c, "🚀 启动游戏 (Y)").Padding(12, 28).Radius(8).Clicked() {
					app.launch()
					c.Toast(fmt.Sprintf("正在唤起 Steam 启动《%s》", app.selected.Name))
				}
			})
		} else {
			ui.Column(c).Center().Gap(14).Children(func() {
				ui.Text(c, "📭").FontSize(48)
				ui.Text(c, "未检测到已安装的 Steam 游戏").FontSize(20).Bold()
				ui.Text(c, "请确保 Steam 正在运行且已安装游戏，然后点击侧边栏刷新").
					FontSize(13).
					TextColor(ui.Hex("#8E9297"))
			})
		}
	})
}

// Clash 网络加速主舞台
func (app *AppState) viewClash(c *ui.Context) {
	ui.Column(c).Fill().Gap(16).Children(func() {
		ui.Text(c, "🌐 Clash / Mihomo 游戏网络加速管理").FontSize(20).Bold()
		ui.Text(c, "基于 systemd 守护进程托管，退出 DeckHero 后代理依旧稳定长效运行。").
			FontSize(13).
			TextColor(ui.Hex("#8E9297"))

		// macOS 本地测试提示栏
		if runtime.GOOS != "linux" {
			ui.Row(c).Padding(10, 14).Radius(8).Background(ui.Hex("#1F2430")).Border(1, ui.Hex("#3D4860")).Children(func() {
				ui.Text(c, "💡 本地 macOS 测试模式: 已自动排除 Linux 内核与前端二进制文件（0 冗余），界面可测试全部排版与手柄按键，systemd 守护进程在 Steam Deck (SteamOS) 上激活。").
					FontSize(12).TextColor(ui.Hex("#60A5FA"))
			})
		}

		// SteamOS 首次授权引导栏（仅当尚未配置 Polkit + 系统服务时显示）
		if runtime.GOOS == "linux" && !app.clashConfigured {
			if !app.isDesktopMode {
				ui.Row(c).Padding(10, 14).Radius(8).Background(ui.Hex("#2A2212")).Border(1, ui.Hex("#6B4E16")).Children(func() {
					ui.Text(c, "💡 首次开启网络加速：请先切换到「桌面模式」打开 DeckHero 完成一次授权，之后在游戏模式即可永久免密一键启停。").
						FontSize(12).TextColor(ui.Hex("#FBBF24"))
				})
			} else if !app.hasUserPassword {
				ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(12, 14).Radius(8).Background(ui.Hex("#2D1619")).Border(1, ui.Hex("#7F1D1D")).Children(func() {
					ui.Text(c, "⚠️ 检测到当前 Steam Deck 尚未设置用户密码，请先设置密码后再点击授权启动。").
						FontSize(12).TextColor(ui.Hex("#FCA5A5"))
					ui.Spacer(c)
					if ui.Button(c, "🔑 打开系统密码设置").FontSize(12).Padding(6, 12).Radius(6).Clicked() {
						if err := clash.OpenPasswordSettings(); err != nil {
							c.Toast(err.Error())
						} else {
							c.Toast("已打开系统用户设置，设好密码后返回点击启动即可")
						}
					}
				})
			} else {
				ui.Row(c).Padding(10, 14).Radius(8).Background(ui.Hex("#1A2433")).Border(1, ui.Hex("#2E4A6F")).Children(func() {
					ui.Text(c, "🔐 首次使用需授权一次：点击下方「首次授权并启动」输入一次密码，即可完成系统服务与持久化配置，此后终身免密。").
						FontSize(12).TextColor(ui.Hex("#60A5FA"))
				})
			}
		}

		// 状态总览卡片
		ui.Column(c).
			Radius(10).
			Background(ui.Hex("#191D26")).
			Border(1, ui.Hex("#2A3140")).
			Padding(16).
			Gap(12).
			Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
					if app.clashActive {
						ui.Text(c, "🟢 运行状态: 守护进程正常运行中").Bold().TextColor(ui.Hex("#10B981"))
					} else {
						ui.Text(c, "⚪ 运行状态: 守护进程未启动").Bold().TextColor(ui.Hex("#F59E0B"))
					}

					ui.Spacer(c)

					if app.clashEnabled {
						ui.Badge(c, "开机自启: 已开启")
					} else {
						ui.Badge(c, "开机自启: 未开启")
					}
				})

				ui.Divider(c)

				ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Text(c, "本地控制器: 127.0.0.1:9090").FontSize(12).TextColor(ui.Hex("#A0A5B1"))
					ui.Text(c, "·").TextColor(ui.Hex("#555B66"))
					ui.Text(c, "混合代理端口: 7890").FontSize(12).TextColor(ui.Hex("#A0A5B1"))
					ui.Text(c, "·").TextColor(ui.Hex("#555B66"))
					ui.Text(c, fmt.Sprintf("内核版本: %s", app.clashVersion)).FontSize(12).TextColor(ui.Hex("#A0A5B1"))

					ui.Spacer(c)

					ui.Text(c, fmt.Sprintf("网络状态: %s", app.clashLastPing)).FontSize(12).TextColor(ui.Hex("#10B981"))
				})
			})

		// 核心操作按钮区
		ui.Text(c, "核心功能操作").FontSize(15).Bold()
		ui.Row(c).Gap(12).Children(func() {
			// 打开 Web 控制台 (Steam 浏览器)
			if ui.PrimaryButton(c, "🌐 打开 Web 管理控制台 (Steam 浏览器)").Padding(11, 18).Radius(8).Clicked() {
				if err := clash.OpenWebUI(); err != nil {
					app.statusMsg = fmt.Sprintf("打开失败: %v", err)
				} else {
					c.Toast("正在通过 Steam 浏览器唤起本地 Clash Web 管理面板")
					app.statusMsg = "已唤起 Steam 大屏浏览器访问控制面板"
				}
			}

			// 启动/停止服务
			if !app.clashActive {
				startLabel := "⚡ 启动服务"
				if app.clashBusy {
					startLabel = "⏳ 正在处理..."
				} else if runtime.GOOS == "linux" && !app.clashConfigured {
					startLabel = "🔐 首次授权并启动"
				}
				if ui.Button(c, startLabel).Padding(11, 16).Radius(8).Clicked() {
					if runtime.GOOS != "linux" {
						c.Toast("macOS 仅作界面预览，systemd 守护进程仅在 Steam Deck (SteamOS) 上启动")
						app.statusMsg = "macOS 预览模式: systemd 仅在 Linux 上可用"
						return
					}
					if !app.clashConfigured && !app.isDesktopMode {
						c.Toast("请先切换到桌面模式打开 DeckHero 完成首次授权")
						app.statusMsg = "首次开启网络加速需在桌面模式完成授权"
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
				}
			} else {
				stopLabel := "🛑 停止服务"
				if app.clashBusy {
					stopLabel = "⏳ 正在处理..."
				}
				if ui.Button(c, stopLabel).Padding(11, 16).Radius(8).Clicked() {
					if runtime.GOOS != "linux" {
						c.Toast("macOS 仅作界面预览")
						return
					}
					app.runClashAction("正在停止网络加速服务...", "已停止网络加速守护进程", clash.StopService)
				}
			}

			// 开机自启切换（仅在已配置系统服务或非 Linux 预览时可操作）
			if !app.clashEnabled {
				if ui.Button(c, "📌 设为开机自启").Padding(11, 14).Radius(8).Clicked() {
					if runtime.GOOS != "linux" {
						c.Toast("macOS 仅作界面预览，开机自启需在 Steam Deck 上配置")
						return
					}
					if !app.clashConfigured {
						c.Toast("请先点击「首次授权并启动」完成初始化")
						return
					}
					app.runClashAction("正在开启开机自启...", "已开启开机自启", clash.EnableService)
				}
			} else {
				if ui.Button(c, "❌ 取消自启").Padding(11, 14).Radius(8).Clicked() {
					if runtime.GOOS != "linux" {
						c.Toast("macOS 仅作界面预览")
						return
					}
					app.runClashAction("正在关闭开机自启...", "已关闭开机自启", clash.DisableService)
				}
			}
		})

		// 原生 UI 订阅导入区
		ui.Column(c).
			Radius(10).
			Background(ui.Hex("#191D26")).
			Border(1, ui.Hex("#2A3140")).
			Padding(16).
			Gap(10).
			Children(func() {
				ui.Text(c, "📥 导入订阅链接").FontSize(14).Bold()
				ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.TextInput(c, &app.subURL).
						Placeholder("粘贴 Clash / Mihomo 订阅地址 (https://...)").
						Grow(1)

					importLabel := "导入并应用"
					if app.clashBusy {
						importLabel = "导入中..."
					}
					if ui.PrimaryButton(c, importLabel).Padding(9, 16).Radius(8).Clicked() {
						urlStr := app.subURL
						app.runClashAction("正在拉取并合并订阅配置...", "订阅导入成功并已应用", func() error {
							return clash.ImportSubscription(urlStr)
						})
					}
				})
			})
	})
}

// 设置页面主舞台
func (app *AppState) viewSettings(c *ui.Context) {
	ui.Column(c).Fill().Gap(16).Children(func() {
		ui.Text(c, "⚙️ 应用设置").FontSize(20).Bold()
		ui.Text(c, "管理 DeckHero 与 SteamOS 游戏模式的集成选项。").
			FontSize(13).
			TextColor(ui.Hex("#8E9297"))

		// Steam 游戏模式集成卡片
		ui.Column(c).
			Radius(10).
			Background(ui.Hex("#191D26")).
			Border(1, ui.Hex("#2A3140")).
			Padding(16).
			Gap(12).
			Children(func() {
				ui.Text(c, "🎮 Steam 游戏模式集成").FontSize(15).Bold()
				ui.Text(c, "调用 SteamOS 官方接口将 DeckHero 添加到「非 Steam 游戏」库，之后即可在游戏模式直接启动并用手柄操作。").
					FontSize(12).
					TextColor(ui.Hex("#A0A5B1"))

				ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
					if ui.PrimaryButton(c, "🎮 添加到 Steam 游戏模式").Padding(10, 18).Radius(8).Clicked() {
						if runtime.GOOS != "linux" {
							c.Toast("macOS 预览模式：此操作仅在 SteamOS 上可用")
							return
						}
						exePath, err := os.Executable()
						if err != nil {
							app.statusMsg = fmt.Sprintf("定位程序路径失败: %v", err)
							c.Toast("定位程序路径失败")
							return
						}
						if err := steam.AddToSteam(exePath); err != nil {
							app.statusMsg = fmt.Sprintf("添加失败: %v", err)
							c.Toast(fmt.Sprintf("添加失败: %v", err))
						} else {
							app.statusMsg = "已向 Steam 发送添加 DeckHero 请求"
							c.Toast("已添加到 Steam「非 Steam 游戏」库！")
						}
					}
				})

				ui.Text(c, "提示：如需移除，请在 Steam 库中右键 DeckHero ➔ 管理 ➔ 从库中移除非 Steam 游戏。").
					FontSize(12).
					TextColor(ui.Hex("#8E9297"))
			})
	})
}

// ----------------- 程序入口 -----------------

func main() {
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
			Title:     "DeckHero - Steam Deck 掌机工具箱",
			Width:     1024,
			Height:    680,
			MinWidth:  880,
			MinHeight: 580,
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
