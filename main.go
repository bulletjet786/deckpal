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
	clashActive   bool
	clashEnabled  bool
	clashVersion  string
	clashMode     string
	clashLastPing string
}

func newAppState() *AppState {
	app := &AppState{
		currentTab: TabRoulette,
		statusMsg:  "DeckHero 就绪",
		clashMode:  "规则分流 (Rule)",
	}

	// 在 Linux/SteamOS 上，静默将内嵌的 mihomo 与 WebUI 解压至 ~/.local/share/deckhero
	if clash.HasEmbeddedAssets {
		if err := clash.ExtractAssets(); err != nil {
			log.Printf("[clash] 资源提取警告: %v", err)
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
		// Check systemd service status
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

				ui.Spacer(c)

				// 侧边栏底部刷新按钮
				if ui.Button(c, "🔄 刷新状态 (X)").FontSize(12).Padding(8, 12).Radius(6).Clicked() {
					app.loadGames()
					app.refreshClashStatus()
					c.Toast("已刷新游戏库与网络状态")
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
		ui.Text(c, "基于 systemd 用户级守护进程托管，退出 DeckHero 后代理依旧稳定长效运行。").
			FontSize(13).
			TextColor(ui.Hex("#8E9297"))

		// macOS 本地测试提示栏
		if runtime.GOOS != "linux" {
			ui.Row(c).Padding(10, 14).Radius(8).Background(ui.Hex("#1F2430")).Border(1, ui.Hex("#3D4860")).Children(func() {
				ui.Text(c, "💡 本地 macOS 测试模式: 已自动排除 Linux 内核与前端二进制文件（0 冗余），界面可测试全部排版与手柄按键，systemd 守护进程在 Steam Deck (SteamOS) 上激活。").
					FontSize(12).TextColor(ui.Hex("#60A5FA"))
			})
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
				if ui.Button(c, "⚡ 启动服务 (systemd)").Padding(11, 16).Radius(8).Clicked() {
					if runtime.GOOS != "linux" {
						c.Toast("macOS 仅作界面预览，systemd 守护进程仅在 Steam Deck (SteamOS) 上启动")
						app.statusMsg = "macOS 预览模式: systemd 仅在 Linux 上可用"
						return
					}
					_ = clash.ExtractAssets()
					_ = clash.InstallService()
					if err := clash.StartService(); err != nil {
						app.statusMsg = fmt.Sprintf("启动失败: %v", err)
						c.Toast(fmt.Sprintf("启动服务失败: %v", err))
					} else {
						app.statusMsg = "已发送 systemd 服务启动指令"
						c.Toast("已启动 Clash 守护进程！")
						app.refreshClashStatus()
					}
				}
			} else {
				if ui.Button(c, "🛑 停止服务 (systemd)").Padding(11, 16).Radius(8).Clicked() {
					if runtime.GOOS != "linux" {
						c.Toast("macOS 仅作界面预览")
						return
					}
					if err := clash.StopService(); err != nil {
						app.statusMsg = fmt.Sprintf("停止失败: %v", err)
					} else {
						app.statusMsg = "已发送 systemd 服务停止指令"
						c.Toast("已停止 Clash 守护进程")
						app.refreshClashStatus()
					}
				}
			}

			// 开机自启切换
			if !app.clashEnabled {
				if ui.Button(c, "📌 设为开机自启").Padding(11, 14).Radius(8).Clicked() {
					if runtime.GOOS != "linux" {
						c.Toast("macOS 仅作界面预览，开机自启需在 Steam Deck 上配置")
						return
					}
					_ = clash.ExtractAssets()
					_ = clash.InstallService()
					if err := clash.EnableService(); err != nil {
						app.statusMsg = fmt.Sprintf("设置失败: %v", err)
					} else {
						app.statusMsg = "已启用开机自启动"
						c.Toast("已开启开机自启 (clash.service)")
						app.refreshClashStatus()
					}
				}
			} else {
				if ui.Button(c, "❌ 取消自启").Padding(11, 14).Radius(8).Clicked() {
					if runtime.GOOS != "linux" {
						c.Toast("macOS 仅作界面预览")
						return
					}
					if err := clash.DisableService(); err != nil {
						app.statusMsg = fmt.Sprintf("取消失败: %v", err)
					} else {
						app.statusMsg = "已取消开机自启动"
						c.Toast("已关闭开机自启")
						app.refreshClashStatus()
					}
				}
			}

			// 刷新按钮
			if ui.Button(c, "🔄 刷新状态").Padding(11, 14).Radius(8).Clicked() {
				app.refreshClashStatus()
				c.Toast("已刷新 Clash 运行状态")
			}
		})

		// 配置文件与路径指引卡片
		ui.Column(c).
			Radius(10).
			Background(ui.Hex("#14171E")).
			Border(1, ui.Hex("#232834")).
			Padding(14).
			Gap(10).
			Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "⚙️ SteamOS 本地环境路径与配置").FontSize(13).Bold().TextColor(ui.Hex("#1A9FFF"))
					ui.Spacer(c)
					if ui.Button(c, "📝 写入/重置 SteamOS 默认规则配置").FontSize(11).Padding(6, 12).Radius(6).Clicked() {
						if err := clash.InstallService(); err != nil {
							c.Toast(fmt.Sprintf("写入配置失败: %v", err))
						} else {
							c.Toast("已在 ~/.config/clash/config.yaml 写入 SteamOS 优化规则！")
							app.statusMsg = "已写入 SteamOS 专属配置与 systemd 单元"
						}
					}
				})

				ui.Text(c, fmt.Sprintf("• 内核路径：%s", clash.GetMihomoBinPath())).
					FontSize(12).
					TextColor(ui.Hex("#8E9297"))
				ui.Text(c, fmt.Sprintf("• 配置路径：%s", clash.GetConfigPath())).
					FontSize(12).
					TextColor(ui.Hex("#8E9297"))
				ui.Text(c, fmt.Sprintf("• 服务路径：%s", clash.GetServicePath())).
					FontSize(12).
					TextColor(ui.Hex("#8E9297"))

				ui.Divider(c)

				ui.Text(c, "💡 掌机加速小贴士：").FontSize(12).Bold().TextColor(ui.Hex("#C4C9D4"))
				ui.Text(c, "1. 默认规则已预设 Steam CDN 满速直连，游戏大更新不耗费节点流量。").
					FontSize(12).
					TextColor(ui.Hex("#8E9297"))
				ui.Text(c, "2. Steam 商店、创意工坊、社区卡片与好友列表走智能分流，秒开不转圈。").
					FontSize(12).
					TextColor(ui.Hex("#8E9297"))
				ui.Text(c, "3. 点击上方 Web 管理控制台，随时使用触控屏进行延迟测速和节点自由切换。").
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
		case "--install":
			log.Println("[DeckHero] Extracting assets and installing clash service...")
			if err := clash.ExtractAssets(); err != nil {
				log.Fatalf("[DeckHero] Extract failed: %v", err)
			}
			if err := clash.InstallService(); err != nil {
				log.Fatalf("[DeckHero] Install service failed: %v", err)
			}
			log.Println("[DeckHero] Clash service and default config installed successfully!")
			return
		case "-h", "--help":
			fmt.Println("DeckHero - Steam Deck Native Toolbox")
			fmt.Println("Usage:")
			fmt.Println("  deckhero            Launch native GUI")
			fmt.Println("  deckhero --extract  Extract embedded mihomo & webui assets")
			fmt.Println("  deckhero --install  Install and enable clash.service systemd unit")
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
