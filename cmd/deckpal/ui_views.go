package main

import (
	"fmt"
	"path/filepath"

	"deckpal/pkg/clash"
	"deckpal/pkg/files"
	"deckpal/pkg/flash"
	"deckpal/pkg/steam"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// ----------------- Plan A: PS5 × Apple TV Spatial Glass Console UI -----------------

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
		Background(ui.RGBA(255, 255, 255, 0.10)).
		Border(1, ui.RGBA(255, 255, 255, 0.18)).
		Radius(6).
		Padding(2, 7).
		Children(func() {
			ui.Text(c, key).FontSize(11).Bold().TextColor(ui.Hex("#E2E8F0"))
		})
}

func renderCircleKey(c *ui.Context, key string, light bool) {
	bg := ui.RGBA(255, 255, 255, 0.14)
	fg := ui.Hex("#F1F5F9")
	if light {
		bg = ui.Hex("#FFFFFF")
		fg = ui.Hex("#0F172A")
	}
	ui.Box(c).
		Size(22, 22).
		Center().
		Radius(11).
		Background(bg).
		Children(func() {
			ui.Text(c, key).FontSize(11).Bold().TextColor(fg)
		})
}

func renderKeyHint(c *ui.Context, key, label string) {
	ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
		renderKeyCap(c, key)
		ui.Text(c, label).FontSize(12).TextColor(ui.Hex("#94A3B8"))
	})
}

// renderToggleSwitch renders a modern Apple TV / iOS-style pill toggle switch.
func renderToggleSwitch(c *ui.Context, on bool) {
	trackBg := ui.RGBA(255, 255, 255, 0.16)
	if on {
		trackBg = ui.Hex("#10B981")
	}
	ui.Row(c).
		Size(46, 26).
		Radius(13).
		Padding(3, 3).
		AlignItems(ui.Center).
		Background(trackBg).
		Children(func() {
			if on {
				ui.Spacer(c)
			}
			ui.Box(c).
				Size(20, 20).
				Radius(10).
				Background(ui.Hex("#FFFFFF")).
				Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, 0.35))
			if !on {
				ui.Spacer(c)
			}
		})
}

// renderListRow renders a full-width spatial glass list row with crisp Apple TV focus elevation.
func renderListRow(c *ui.Context, title, subtitle string, focused bool, rightFn func()) bool {
	row := ui.ButtonBase(c).
		WidthPercent(100).
		Padding(12, 18).
		Radius(12)

	if focused {
		row.Background(ui.RGBA(255, 255, 255, 0.10)).
			Border(1.5, ui.RGBA(224, 242, 254, 0.85)).
			Shadow(0, 0, 22, 0, ui.RGBA(147, 197, 253, 0.28))
	} else {
		row.Background(ui.RGBA(255, 255, 255, 0.025)).
			Border(1, ui.RGBA(255, 255, 255, 0.06))
	}

	row.Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(16).Bold().TextColor(ui.Hex("#F8FAFC"))
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(12).TextColor(ui.Hex("#94A3B8"))
			}
		})
		if rightFn != nil {
			rightFn()
		}
	})

	return row.Clicked()
}

func (app *AppState) view(c *ui.Context) {
	c.SetTheme(ui.DarkTheme())

	// 背景氛围光晕：随当前页面柔和变化
	glowCenter := ui.Point{X: 0.50, Y: 0.44}
	glowStops := []ui.GradientStop{
		{Color: ui.RGBA(180, 120, 48, 0.22), At: 0.0},
		{Color: ui.RGBA(22, 78, 99, 0.16), At: 0.38},
		{Color: ui.Hex("#090D16"), At: 0.88},
	}
	if app.currentTab == TabRoulette && app.isRolling {
		glowStops = []ui.GradientStop{
			{Color: ui.RGBA(56, 189, 248, 0.28), At: 0.0},
			{Color: ui.RGBA(14, 116, 144, 0.16), At: 0.42},
			{Color: ui.Hex("#090D16"), At: 0.88},
		}
	} else if app.currentTab != TabRoulette {
		glowCenter = ui.Point{X: 0.22, Y: 0.25}
		glowStops = []ui.GradientStop{
			{Color: ui.RGBA(16, 185, 129, 0.13), At: 0.0},
			{Color: ui.RGBA(30, 58, 138, 0.14), At: 0.40},
			{Color: ui.Hex("#090D16"), At: 0.90},
		}
	}

	// 根画布：深邃炭黑 + 柔和径向氛围光
	ui.Column(c).
		Fill().
		Background(ui.Hex("#090D16")).
		RadialGradient(ui.RadialGradient{
			Center: glowCenter,
			Stops:  glowStops,
			Oklab:  true,
		}).
		Children(func() {
			// 1. 顶部悬浮毛玻璃导航栏
			ui.Row(c).
				AlignItems(ui.Center).
				Padding(20, 34).
				Gap(16).
				Children(func() {
					// 左侧品牌标志
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Box(c).
							Size(7, 26).
							Radius(4).
							LinearGradient(ui.LinearGradient{
								From:  ui.Hex("#7DD3FC"),
								To:    ui.Hex("#0EA5E9"),
								Angle: 180,
							}).
							Shadow(0, 0, 14, 0, ui.RGBA(56, 189, 248, 0.55))
						ui.Text(c, "Deck 搭子").FontSize(20).Bold().TextColor(ui.Hex("#F8FAFC"))
					})

					ui.Spacer(c)

					// 居中胶囊导航栏（带 L1 / R1 键帽）
					ui.Row(c).
						AlignItems(ui.Center).
						Gap(8).
						Padding(5, 10).
						Radius(999).
						Background(ui.RGBA(255, 255, 255, 0.06)).
						Border(1, ui.RGBA(255, 255, 255, 0.10)).
						Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.35)).
						Children(func() {
							renderKeyCap(c, "L1")

							tabLabels := map[Tab]string{
								TabRoulette: "游戏抽选",
								TabSites:    "网站导航",
								TabClash:    "网络加速",
								TabFiles:    "文件管理",
								TabFlash:    "Flash 游乐场",
								TabSettings: "设置",
							}

							for _, tab := range app.visibleTabs() {
								isSelected := (app.currentTab == tab)
								btn := ui.Button(c, tabLabels[tab]).
									FontSize(14).
									Padding(7, 22).
									Radius(999)

								if isSelected {
									btn.LinearGradient(ui.LinearGradient{
										From:  ui.Hex("#EAF4FF"),
										To:    ui.Hex("#C5E1FF"),
										Angle: 180,
									}).
										TextColor(ui.Hex("#0F172A")).
										Bold().
										Shadow(0, 4, 16, 0, ui.RGBA(186, 230, 253, 0.30))
								} else {
									btn.Background(ui.Transparent).
										Border(0, ui.Transparent).
										TextColor(ui.Hex("#94A3B8"))
								}

								targetTab := tab
								if btn.Clicked() {
									app.switchTab(targetTab)
								}
							}

							renderKeyCap(c, "R1")
						})

					ui.Spacer(c)

					// 右侧占位（与左侧品牌区对称，保持顶部胶囊导航居中）
					ui.Box(c).Width(116)
				})

			// 2. 主舞台区域
			ui.Scroll(c).Grow(1).Padding(8, 36).Children(func() {
				switch app.currentTab {
				case TabRoulette:
					app.viewRoulette(c)
				case TabSites:
					app.viewSites(c)
				case TabClash:
					app.viewClash(c)
				case TabFiles:
					app.viewFiles(c)
				case TabFlash:
					app.viewFlash(c)
				case TabSettings:
					app.viewSettings(c)
				}
			})

			// 3. 底部极简主机键帽提示条
			ui.Row(c).
				AlignItems(ui.Center).
				Padding(12, 34).
				Gap(18).
				Background(ui.RGBA(6, 9, 16, 0.72)).
				Border(1, ui.RGBA(255, 255, 255, 0.05)).
				Children(func() {
					renderKeyHint(c, "L1 / R1", "切换页面")
					if app.statusMsg != "" {
						ui.Text(c, "·").TextColor(ui.Hex("#334155"))
						ui.Text(c, app.statusMsg).FontSize(12).TextColor(ui.Hex("#94A3B8"))
					}

					ui.Spacer(c)

					switch app.currentTab {
					case TabRoulette:
						renderKeyHint(c, "A", "随机抽选")
						renderKeyHint(c, "Y", "启动游戏")
						renderKeyHint(c, "◀ ▶", "切换游戏")
					case TabSites:
						renderKeyHint(c, "◀ ▶ ▲ ▼", "选择网站")
						renderKeyHint(c, "A", "Steam 浏览器打开")
					case TabFlash:
						renderKeyHint(c, "L2 / R2", "切换分类")
						renderKeyHint(c, "◀ ▶ ▲ ▼", "选择游戏")
						fgames := app.filteredFlashGames()
						if app.flashFocus >= 0 && app.flashFocus < len(fgames) {
							g := fgames[app.flashFocus]
							if !g.Installed {
								renderKeyHint(c, "A", "下载游戏")
							} else if g.HasUpdate {
								renderKeyHint(c, "A", "更新游戏")
							} else {
								renderKeyHint(c, "A", "开始游玩")
							}
							if g.Installed && !g.Custom {
								renderKeyHint(c, "Y", "删除本地")
							}
						}
						renderKeyHint(c, "X", "刷新目录")
					case TabClash:
						if app.qrOpen {
							renderKeyHint(c, "B", "返回网络加速")
						} else {
							renderKeyHint(c, "▲ ▼", "选择操作")
							renderKeyHint(c, "A", "确认执行")
						}
					case TabFiles:
						if app.fmRecvOpen {
							renderKeyHint(c, "B", "返回文件管理")
						} else if app.fmActionOpen {
							renderKeyHint(c, "◀ ▶", "选择操作")
							renderKeyHint(c, "A", "执行")
							renderKeyHint(c, "B", "取消")
						} else {
							renderKeyHint(c, "A", "打开/操作")
							renderKeyHint(c, "B", "上级")
							if app.fmPanel == 0 {
								if app.fmShortcutIdx >= 0 && app.fmShortcutIdx < len(app.fmShortcuts) && app.fmShortcuts[app.fmShortcutIdx].Pinned {
									renderKeyHint(c, "X", "移除快捷位置")
								}
							} else {
								renderKeyHint(c, "X", "操作菜单")
							}
							if app.fmClipPath != "" {
								renderKeyHint(c, "Y", "粘贴")
							}
							renderKeyHint(c, "Start", "接收文件")
						}
					case TabSettings:
						renderKeyHint(c, "▲ ▼", "选择操作")
						renderKeyHint(c, "A", "确认执行")
						if app.confirmUninstall {
							renderKeyHint(c, "B", "取消")
						}
					}
				})
		})
}

// 游戏抽选主舞台：3 封面轮盘 + 环境氛围光 + 内嵌键帽胶囊按钮
func (app *AppState) viewRoulette(c *ui.Context) {
	ui.Column(c).Fill().Center().Gap(22).Children(func() {
		if app.selected != nil {
			renderSidePoster := func(bm *ui.Bitmap, g *steam.Game, offset int) {
				if g == nil {
					ui.Box(c).Size(172, 258)
					return
				}
				card := ui.ButtonBase(c).
					Size(172, 258).
					Radius(14).
					Opacity(0.45).
					Border(1, ui.RGBA(255, 255, 255, 0.14)).
					Shadow(0, 12, 28, 0, ui.RGBA(0, 0, 0, 0.45))

				if bm != nil {
					card.Children(func() {
						ui.Image(c, bm).Size(172, 258).Radius(14).Fit(ui.Cover)
					})
				} else {
					card.Background(ui.Hex("#161F30")).Padding(16).Children(func() {
						ui.Text(c, g.Name).FontSize(14).Bold().TextAlign(ui.Center).TextColor(ui.Hex("#CBD5E1"))
					})
				}
				if card.Clicked() {
					app.navigateGame(offset)
				}
			}

			// 1. 三封面 Cover Flow 轮盘
			centerBorder := ui.RGBA(255, 255, 255, 0.30)
			centerShadow := ui.RGBA(0, 0, 0, 0.65)
			if app.isRolling {
				centerBorder = ui.Hex("#38BDF8")
				centerShadow = ui.RGBA(56, 189, 248, 0.40)
			}

			ui.Row(c).AlignItems(ui.Center).Gap(48).Children(func() {
				if len(app.games) > 1 {
					renderSidePoster(app.prevCoverBitmap, app.neighborGame(-1), -1)
				}

				// 中央主海报
				if app.coverBitmap != nil {
					ui.Image(c, app.coverBitmap).
						Size(244, 366).
						Radius(16).
						Fit(ui.Cover).
						Border(1.5, centerBorder).
						Shadow(0, 22, 48, 0, centerShadow)
				} else {
					ui.Column(c).
						Size(244, 366).
						Center().
						Radius(16).
						LinearGradient(ui.LinearGradient{
							From:  ui.Hex("#1E293B"),
							To:    ui.Hex("#0F172A"),
							Angle: 160,
						}).
						Border(1.5, centerBorder).
						Shadow(0, 22, 48, 0, centerShadow).
						Padding(24).
						Gap(10).
						Children(func() {
							ui.Text(c, app.selected.Name).
								FontSize(20).
								Bold().
								TextAlign(ui.Center).
								TextColor(ui.Hex("#F1F5F9"))
							ui.Text(c, "暂无封面海报").FontSize(12).TextColor(ui.Hex("#64748B"))
						})
				}

				if len(app.games) > 1 {
					renderSidePoster(app.nextCoverBitmap, app.neighborGame(1), 1)
				}
			})

			// 2. 游戏标题 + 计数胶囊
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, app.selected.Name).
					FontSize(28).
					Bold().
					TextColor(ui.Hex("#F8FAFC"))

				ui.Box(c).
					Background(ui.RGBA(255, 255, 255, 0.08)).
					Border(1, ui.RGBA(255, 255, 255, 0.12)).
					Radius(999).
					Padding(4, 12).
					Children(func() {
						ui.Text(c, fmt.Sprintf("游戏库 %d / %d", app.selectedGameIndex(), app.gamesCount)).
							FontSize(12).
							TextColor(ui.Hex("#CBD5E1"))
					})
			})

			// 3. 双胶囊主按钮（内嵌圆形 Y / A 键帽）
			ui.Row(c).AlignItems(ui.Center).Gap(16).Children(func() {
				launchBtn := ui.ButtonBase(c).
					Padding(11, 28).
					Radius(999).
					Gap(10).
					LinearGradient(ui.LinearGradient{
						From:  ui.Hex("#38BDF8"),
						To:    ui.Hex("#1D7AFC"),
						Angle: 135,
					}).
					Shadow(0, 8, 24, 0, ui.RGBA(29, 122, 252, 0.42)).
					Children(func() {
						renderCircleKey(c, "Y", true)
						ui.Text(c, "启动游戏").FontSize(15).Bold().TextColor(ui.Hex("#FFFFFF"))
					})
				if launchBtn.Clicked() {
					app.launch()
					c.Toast(fmt.Sprintf("正在唤起 Steam 启动《%s》", app.selected.Name))
				}

				rollLabel := "随机换一个"
				if app.isRolling {
					rollLabel = "正在抽取..."
				}
				rollBtn := ui.ButtonBase(c).
					Padding(11, 26).
					Radius(999).
					Gap(10).
					Background(ui.RGBA(255, 255, 255, 0.08)).
					Border(1, ui.RGBA(255, 255, 255, 0.16)).
					Children(func() {
						renderCircleKey(c, "A", false)
						ui.Text(c, rollLabel).FontSize(15).Bold().TextColor(ui.Hex("#F1F5F9"))
					})
				if rollBtn.Clicked() {
					app.roll()
				}
			})
		} else {
			ui.Column(c).
				Center().
				Gap(14).
				Padding(40).
				Radius(18).
				Background(ui.RGBA(22, 29, 43, 0.80)).
				Border(1, ui.RGBA(255, 255, 255, 0.09)).
				Children(func() {
					ui.Text(c, "未检测到已安装的 Steam 游戏").FontSize(22).Bold().TextColor(ui.Hex("#F8FAFC"))
					ui.Text(c, "请先在 Steam 中安装游戏后重新打开 Deck 搭子").
						FontSize(14).
						TextColor(ui.Hex("#94A3B8"))
				})
		}
	})
}

// 网络加速主舞台：Apple TV 磨砂状态卡片 + 4 行纯上下手柄操作列表
func (app *AppState) viewClash(c *ui.Context) {
	if app.qrOpen {
		app.viewClashQR(c)
		return
	}

	ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(4, 0).Children(func() {
		ui.Column(c).Width(680).Gap(12).Children(func() {
			// 引导 / 环境提示条
			if !app.clashConfigured {
				if !app.isDesktopMode {
					ui.Row(c).
						Padding(12, 16).
						Radius(12).
						Background(ui.RGBA(245, 158, 11, 0.12)).
						Border(1, ui.RGBA(245, 158, 11, 0.34)).
						Children(func() {
							ui.Text(c, "首次开启网络加速：请先切换到「桌面模式」打开 Deck 搭子完成一次授权，之后在游戏模式即可永久免密启停。").
								FontSize(12).TextColor(ui.Hex("#FCD34D"))
						})
				} else if !app.hasUserPassword {
					ui.Row(c).
						AlignItems(ui.Center).
						Gap(12).
						Padding(12, 16).
						Radius(12).
						Background(ui.RGBA(239, 68, 68, 0.14)).
						Border(1, ui.RGBA(239, 68, 68, 0.40)).
						Children(func() {
							ui.Text(c, "当前 Steam Deck 尚未设置用户密码，请先设置密码后再授权启动。").
								FontSize(12).TextColor(ui.Hex("#FCA5A5"))
							ui.Spacer(c)
							if ui.Button(c, "打开密码设置").
								FontSize(12).
								Bold().
								Padding(6, 14).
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
				}
			}

			// 卡片 1：状态总览（Apple TV 磨砂玻璃）
			ui.Column(c).
				WidthPercent(100).
				Radius(18).
				Background(ui.RGBA(22, 29, 43, 0.84)).
				Border(1, ui.RGBA(255, 255, 255, 0.10)).
				Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.42)).
				Padding(16, 20).
				Gap(12).
				Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						dot := ui.Hex("#F59E0B")
						dotGlow := ui.RGBA(245, 158, 11, 0.50)
						title := "网络加速未启动"
						if app.clashActive {
							dot = ui.Hex("#34D399")
							dotGlow = ui.RGBA(52, 211, 153, 0.60)
							title = "网络加速运行中"
						}
						ui.Box(c).Size(11, 11).Radius(6).Background(dot).Shadow(0, 0, 12, 0, dotGlow)
						ui.Text(c, title).FontSize(20).Bold().TextColor(ui.Hex("#F8FAFC"))

						ui.Spacer(c)

						verBadge := fmt.Sprintf("Mihomo %s · TUN 模式", app.clashVersion)
						if app.clashVersion == "" || app.clashVersion == "未连接" {
							verBadge = "Mihomo · TUN 模式"
						}
						ui.Box(c).
							Background(ui.RGBA(255, 255, 255, 0.07)).
							Border(1, ui.RGBA(255, 255, 255, 0.08)).
							Radius(999).
							Padding(5, 12).
							Children(func() {
								ui.Text(c, verBadge).FontSize(12).TextColor(ui.Hex("#CBD5E1"))
							})
					})

					// 3 列精简指标块
					ui.Row(c).Gap(12).Children(func() {
						renderStat := func(label, val string) {
							ui.Column(c).
								Grow(1).
								Center().
								Padding(12, 10).
								Radius(12).
								Background(ui.RGBA(255, 255, 255, 0.04)).
								Border(1, ui.RGBA(255, 255, 255, 0.06)).
								Gap(4).
								Children(func() {
									ui.Text(c, label).FontSize(11).TextColor(ui.Hex("#94A3B8"))
									ui.Text(c, val).FontSize(16).Bold().TextColor(ui.Hex("#F8FAFC"))
								})
						}
						autoText := "未开启"
						if app.clashEnabled {
							autoText = "已开启"
						}
						renderStat("代理端口", "7890")
						renderStat("控制面板", "9090")
						renderStat("开机自启", autoText)
					})
				})

			// 卡片 2：4 行整行操作列表（手柄 ▲ / ▼ 顺滑切换，按 A 执行）
			ui.Column(c).
				WidthPercent(100).
				Radius(18).
				Background(ui.RGBA(22, 29, 43, 0.84)).
				Border(1, ui.RGBA(255, 255, 255, 0.10)).
				Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.42)).
				Padding(10).
				Gap(6).
				Children(func() {
					// Row 0: 打开控制面板
					if renderListRow(c, "打开控制面板", "在浏览器中测速与切换节点", app.clashFocus == 0, func() {
						ui.Text(c, "›").FontSize(22).TextColor(ui.Hex("#94A3B8"))
					}) {
						app.clashFocus = 0
						app.triggerClashOpenWebUI()
						c.Toast("正在打开 MetaCubeXD 控制面板")
					}

					// Row 1: 启动 / 停止网络加速
					svcTitle := "启动网络加速"
					svcSub := "开启后台 TUN 全局透明代理服务"
					pillText := "启动"
					pillBg := ui.RGBA(16, 185, 129, 0.16)
					pillFg := ui.Hex("#34D399")
					if app.clashBusy {
						pillText = "处理中"
					} else if app.clashActive {
						svcTitle = "停止网络加速"
						svcSub = "关闭后台 TUN 透明代理服务"
						pillText = "停止"
						pillBg = ui.RGBA(239, 68, 68, 0.16)
						pillFg = ui.Hex("#FCA5A5")
					} else if !app.clashConfigured {
						svcTitle = "首次授权并启动加速"
						svcSub = "仅需在桌面模式授权一次，此后终身免密"
						pillText = "授权"
						pillBg = ui.RGBA(56, 189, 248, 0.18)
						pillFg = ui.Hex("#7DD3FC")
					}
					if renderListRow(c, svcTitle, svcSub, app.clashFocus == 1, func() {
						ui.Box(c).
							Background(pillBg).
							Radius(999).
							Padding(5, 14).
							Children(func() {
								ui.Text(c, pillText).FontSize(12).Bold().TextColor(pillFg)
							})
					}) {
						app.clashFocus = 1
						app.triggerClashToggleService()
					}

					// Row 2: 开机自动加速（带现代绿色 Toggle Switch）
					if renderListRow(c, "开机自动加速", "随 SteamOS 启动自动开启网络加速", app.clashFocus == 2, func() {
						renderToggleSwitch(c, app.clashEnabled)
					}) {
						app.clashFocus = 2
						app.triggerClashToggleAutoStart()
					}

					// Row 3: 手机扫码导入订阅（点击进入独立二级页面）
					if renderListRow(c, "手机扫码导入订阅", "局域网免打字推送订阅链接或 YAML 配置", app.clashFocus == 3, func() {
						ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Box(c).
								Background(ui.RGBA(56, 189, 248, 0.16)).
								Border(1, ui.RGBA(56, 189, 248, 0.30)).
								Radius(8).
								Padding(5, 12).
								Children(func() {
									ui.Text(c, "扫码").FontSize(12).Bold().TextColor(ui.Hex("#38BDF8"))
								})
							ui.Text(c, "›").FontSize(22).TextColor(ui.Hex("#94A3B8"))
						})
					}) {
						app.clashFocus = 3
						app.openQRPush()
					}
				})
		})
	})
}

// 手机扫码导入订阅 · 独立二级页面（1280x800 一屏完整居中，按 B 返回）
func (app *AppState) viewClashQR(c *ui.Context) {
	ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(8, 0).Children(func() {
		ui.Column(c).Width(720).Gap(16).Children(func() {
			// 二级页顶栏：返回按钮 + 页面标题
			ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
				backBtn := ui.ButtonBase(c).
					Padding(8, 16).
					Radius(999).
					Gap(8).
					Background(ui.RGBA(255, 255, 255, 0.08)).
					Border(1, ui.RGBA(255, 255, 255, 0.14)).
					Children(func() {
						renderCircleKey(c, "B", false)
						ui.Text(c, "返回").FontSize(14).Bold().TextColor(ui.Hex("#F1F5F9"))
					})
				if backBtn.Clicked() {
					app.closeQRPush()
					app.statusMsg = "已关闭扫码推送服务"
				}

				ui.Text(c, "手机扫码导入订阅").FontSize(22).Bold().TextColor(ui.Hex("#F8FAFC"))

				ui.Spacer(c)

				ui.Row(c).
					AlignItems(ui.Center).
					Gap(7).
					Padding(5, 12).
					Radius(999).
					Background(ui.RGBA(56, 189, 248, 0.12)).
					Border(1, ui.RGBA(56, 189, 248, 0.28)).
					Children(func() {
						ui.Box(c).Size(7, 7).Radius(4).Background(ui.Hex("#38BDF8"))
						ui.Text(c, "等待手机推送").FontSize(12).TextColor(ui.Hex("#7DD3FC"))
					})
			})

			// 主二维码卡片（大号高对比度二维码 + 清晰步骤引导）
			ui.Column(c).
				WidthPercent(100).
				Radius(18).
				Background(ui.RGBA(22, 29, 43, 0.86)).
				Border(1, ui.RGBA(255, 255, 255, 0.10)).
				Shadow(0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.45)).
				Padding(26).
				Gap(20).
				Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(32).Children(func() {
						if app.qrBitmap != nil {
							ui.Box(c).
								Padding(12).
								Radius(16).
								Background(ui.Hex("#FFFFFF")).
								Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.35)).
								Children(func() {
									ui.Image(c, app.qrBitmap).Size(200, 200).Fit(ui.Contain)
								})
						}

						ui.Column(c).Grow(1).Gap(12).Children(func() {
							ui.Text(c, "免打字，3 步完成配置").FontSize(18).Bold().TextColor(ui.Hex("#F8FAFC"))
							ui.Text(c, "1. 确保手机与 Steam Deck 连在同一个 Wi-Fi 下").
								FontSize(14).TextColor(ui.Hex("#CBD5E1"))
							ui.Text(c, "2. 手机相机或微信扫描左侧二维码，粘贴订阅链接或 YAML").
								FontSize(14).TextColor(ui.Hex("#CBD5E1"))
							ui.Text(c, "3. 点击推送，掌机自动合并配置并重启加速服务").
								FontSize(14).TextColor(ui.Hex("#CBD5E1"))

							ui.Box(c).
								Padding(7, 12).
								Radius(8).
								Background(ui.RGBA(10, 15, 26, 0.72)).
								Border(1, ui.RGBA(255, 255, 255, 0.08)).
								Children(func() {
									ui.Text(c, app.qrURL).FontSize(12).TextColor(ui.Hex("#38BDF8"))
								})
						})
					})

					// 底部备选：直接手动粘贴链接
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.TextInput(c, &app.subURL).
							Placeholder("或者直接粘贴订阅链接 (https://...)").
							Grow(1)
						if ui.Button(c, "导入").
							FontSize(14).
							Bold().
							Padding(9, 20).
							Radius(10).
							Background(ui.RGBA(255, 255, 255, 0.12)).
							Border(1, ui.RGBA(255, 255, 255, 0.16)).
							TextColor(ui.Hex("#F8FAFC")).
							Clicked() {
							app.triggerClashImportSub()
						}
					})
				})
		})
	})
}

// 设置主舞台：统一 Apple TV 磨砂整行列表（▲ / ▼ + A）
func (app *AppState) viewSettings(c *ui.Context) {
	ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(4, 0).Children(func() {
		ui.Column(c).Width(680).Gap(14).Children(func() {
			if app.clashConfigured && !app.isDesktopMode && !app.rootctlAuthorized {
				ui.Row(c).
					Padding(12, 16).
					Radius(12).
					Background(ui.RGBA(245, 158, 11, 0.12)).
					Border(1, ui.RGBA(245, 158, 11, 0.32)).
					Children(func() {
						ui.Text(c, "当前已启用系统级网络加速，如需卸载请切换到「桌面模式」以彻底清理系统服务。").
							FontSize(12).TextColor(ui.Hex("#FCD34D"))
					})
			}

			// 主设置卡片：常规与关于
			ui.Column(c).
				WidthPercent(100).
				Radius(18).
				Background(ui.RGBA(22, 29, 43, 0.84)).
				Border(1, ui.RGBA(255, 255, 255, 0.10)).
				Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.42)).
				Padding(10).
				Gap(6).
				Children(func() {
					// Row 0: 添加到 Steam 游戏模式
					if renderListRow(c, "添加到 Steam 游戏模式", "通过官方接口加入「非 Steam 游戏」库（移除请在 Steam 库中操作）", app.settingsFocus == 0, func() {
						ui.Box(c).
							LinearGradient(ui.LinearGradient{
								From:  ui.Hex("#38BDF8"),
								To:    ui.Hex("#1D7AFC"),
								Angle: 135,
							}).
							Radius(999).
							Padding(5, 14).
							Children(func() {
								ui.Text(c, "添加").FontSize(12).Bold().TextColor(ui.Hex("#FFFFFF"))
							})
					}) {
						app.settingsFocus = 0
						app.confirmUninstall = false
						app.triggerSettingsAddToSteam()
						c.Toast(app.statusMsg)
					}

					// Row 1: Root 权限管理（SUID Root 执行器 deckpal-rootctl，一次授权永久免密，升级验签自动继承）
					rootPill := "一键授权"
					rootBg := ui.RGBA(56, 189, 248, 0.18)
					rootFg := ui.Hex("#7DD3FC")
					if app.rootctlBusy {
						rootPill = "授权中..."
						rootBg = ui.RGBA(255, 255, 255, 0.08)
						rootFg = ui.Hex("#CBD5E1")
					} else if app.rootctlAuthorized {
						rootPill = "已授权"
						rootBg = ui.RGBA(16, 185, 129, 0.18)
						rootFg = ui.Hex("#34D399")
					} else if !app.isDesktopMode {
						rootPill = "需桌面模式"
						rootBg = ui.RGBA(245, 158, 11, 0.18)
						rootFg = ui.Hex("#FCD34D")
					}
					if renderListRow(c, "Root 权限管理", "", app.settingsFocus == 1, func() {
						ui.Box(c).
							Background(rootBg).
							Radius(999).
							Padding(5, 14).
							Children(func() {
								ui.Text(c, rootPill).FontSize(12).Bold().TextColor(rootFg)
							})
					}) {
						app.settingsFocus = 1
						app.confirmUninstall = false
						app.triggerSettingsAuthorizeRootctl()
					}

					// Row 2: 检查更新（基于 mygo.Updater：Ed25519 验签 + 原子替换 + 热重启）
					upTitle := "检查更新"
					upPill := "检查"
					upBg := ui.RGBA(255, 255, 255, 0.08)
					upFg := ui.Hex("#E2E8F0")
					if app.updateReady {
						upTitle = "更新已就绪 · 立即重启"
						upPill = "立即重启"
						upBg = ui.Hex("#10B981")
						upFg = ui.Hex("#FFFFFF")
					} else if app.updateInstalling {
						if app.pendingUpdate != nil {
							upTitle = fmt.Sprintf("正在下载更新 v%s", app.pendingUpdate.Version)
						} else {
							upTitle = "正在下载更新"
						}
						if app.updateProgress != "" {
							upTitle = fmt.Sprintf("%s（%s）", upTitle, app.updateProgress)
						}
						upPill = "更新中..."
						upBg = ui.RGBA(56, 189, 248, 0.16)
						upFg = ui.Hex("#7DD3FC")
					} else if app.updateChecking {
						upPill = "检查中..."
					} else if app.pendingUpdate != nil {
						upTitle = fmt.Sprintf("发现新版本 v%s", app.pendingUpdate.Version)
						upPill = "立即更新"
						upBg = ui.Hex("#0EA5E9")
						upFg = ui.Hex("#FFFFFF")
					}
					if renderListRow(c, upTitle, "", app.settingsFocus == 2, func() {
						ui.Box(c).
							Background(upBg).
							Radius(999).
							Padding(5, 14).
							Children(func() {
								ui.Text(c, upPill).FontSize(12).Bold().TextColor(upFg)
							})
					}) {
						app.settingsFocus = 2
						app.confirmUninstall = false
						app.triggerSettingsUpdate()
					}

					// Row 3: 版本号（连点 13 次解锁开发者选项）
					if renderListRow(c, "版本号", "", app.settingsFocus == 3, func() {
						ui.Box(c).
							Background(ui.RGBA(255, 255, 255, 0.07)).
							Border(1, ui.RGBA(255, 255, 255, 0.10)).
							Radius(999).
							Padding(5, 14).
							Children(func() {
								ui.Text(c, AppVersion).FontSize(12).Bold().TextColor(ui.Hex("#CBD5E1"))
							})
					}) {
						app.settingsFocus = 3
						app.confirmUninstall = false
						app.triggerSettingsVersionTap()
					}
				})

			// 开发者选项子列表（连点版本号 13 次后解锁，通过 mygo/plugins/preferences 持久化）
			if app.devMode {
				ui.Column(c).
					WidthPercent(100).
					Radius(18).
					Background(ui.RGBA(22, 29, 43, 0.84)).
					Border(1, ui.RGBA(56, 189, 248, 0.22)).
					Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.42)).
					Padding(12, 10).
					Gap(8).
					Children(func() {
						ui.Row(c).Padding(2, 10).Children(func() {
							ui.Text(c, "开发者选项").FontSize(12).Bold().TextColor(ui.Hex("#38BDF8"))
						})

						if renderListRow(c, "显示网络加速界面", "在顶部导航栏显示网络加速入口（关闭仅隐藏界面，不影响后台服务）", app.settingsFocus == 4, func() {
							renderToggleSwitch(c, app.showClashTab)
						}) {
							app.settingsFocus = 4
							app.confirmUninstall = false
							app.triggerSettingsToggleClashTab()
						}
					})
			}

			// 危险区（始终位于最底部）
			uninstallIdx := app.uninstallFocusIdx()
			ui.Column(c).
				WidthPercent(100).
				Radius(18).
				Background(ui.RGBA(28, 22, 28, 0.84)).
				Border(1, ui.RGBA(239, 68, 68, 0.28)).
				Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.42)).
				Padding(12, 10).
				Gap(8).
				Children(func() {
					ui.Row(c).Padding(2, 10).Children(func() {
						ui.Text(c, "危险区").FontSize(12).Bold().TextColor(ui.Hex("#F87171"))
					})

					unTitle := "卸载 Deck 搭子"
					unPill := "卸载"
					unBg := ui.RGBA(239, 68, 68, 0.16)
					unFg := ui.Hex("#FCA5A5")
					if app.confirmUninstall {
						unTitle = "再次确认：彻底卸载 Deck 搭子？"
						unPill = "确认卸载"
						unBg = ui.Hex("#DC2626")
						unFg = ui.Hex("#FFFFFF")
					}
					if renderListRow(c, unTitle, "", app.settingsFocus == uninstallIdx, func() {
						ui.Box(c).
							Background(unBg).
							Radius(999).
							Padding(5, 14).
							Children(func() {
								ui.Text(c, unPill).FontSize(12).Bold().TextColor(unFg)
							})
					}) {
						app.settingsFocus = uninstallIdx
						app.triggerSettingsUninstall()
					}
				})
		})
	})
}

// 文件管理主舞台：左侧快捷入口 + 右侧磨砂窗口化列表（严格适配 1280x800，零溢出）
func (app *AppState) viewFiles(c *ui.Context) {
	if app.fmRecvOpen {
		app.viewFilesReceive(c)
		return
	}

	ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(4, 0).Children(func() {
		ui.Row(c).Width(1040).Height(520).Gap(16).Children(func() {
			// 左侧快捷目录栏（固定高度，不随右侧文件数量抖动）
			ui.Column(c).
				Width(210).
				HeightPercent(100).
				Radius(16).
				Background(ui.RGBA(22, 29, 43, 0.84)).
				Border(1, ui.RGBA(255, 255, 255, 0.10)).
				Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.38)).
				Padding(12).
				Gap(6).
				Children(func() {
					ui.Text(c, "快捷位置").FontSize(12).Bold().TextColor(ui.Hex("#64748B"))

					const maxShortcutRows = 10
					shortcuts := app.fmShortcuts
					scTotal := len(shortcuts)
					scStart := 0
					if app.fmShortcutIdx >= maxShortcutRows {
						scStart = app.fmShortcutIdx - maxShortcutRows + 1
					}
					scEnd := scStart + maxShortcutRows
					if scEnd > scTotal {
						scEnd = scTotal
						scStart = scEnd - maxShortcutRows
						if scStart < 0 {
							scStart = 0
						}
					}

					clickedShortcut := -1
					for i := scStart; i < scEnd; i++ {
						idx := i
						shortcut := shortcuts[idx]
						isFocused := (app.fmPanel == 0 && app.fmShortcutIdx == idx && !app.fmActionOpen)
						isActiveDir := (app.fmDir == filepath.Clean(shortcut.Path))

						btn := ui.ButtonBase(c).
							WidthPercent(100).
							Padding(9, 12).
							Radius(10)

						if isFocused {
							btn.Background(ui.RGBA(255, 255, 255, 0.12)).
								Border(1.5, ui.RGBA(224, 242, 254, 0.85)).
								Shadow(0, 0, 14, 0, ui.RGBA(147, 197, 253, 0.28))
						} else if isActiveDir {
							btn.Background(ui.RGBA(56, 189, 248, 0.14)).
								Border(1, ui.RGBA(56, 189, 248, 0.28))
						} else {
							btn.Background(ui.Transparent).
								Border(1, ui.Transparent)
						}

						btn.Children(func() {
							fg := ui.Hex("#CBD5E1")
							if isActiveDir || isFocused {
								fg = ui.Hex("#F8FAFC")
							}
							ui.Text(c, shortcut.Label).FontSize(13).Bold().TextColor(fg)
							ui.Spacer(c)
						})

						if btn.Clicked() {
							clickedShortcut = idx
						}
					}
					if clickedShortcut >= 0 && clickedShortcut < len(shortcuts) {
						app.fmShortcutIdx = clickedShortcut
						app.fmPanel = 1
						app.fmOpenDir(shortcuts[clickedShortcut].Path)
					}

					if scTotal > maxShortcutRows {
						ui.Text(c, fmt.Sprintf("%d-%d / %d", scStart+1, scEnd, scTotal)).
							FontSize(10).TextColor(ui.Hex("#64748B"))
					}
				})

			// 右侧主文件区（与左侧等高，内部文件列表自适应撑满）
			ui.Column(c).Grow(1).HeightPercent(100).Gap(10).Children(func() {
				// 顶栏：上级按钮 + 当前路径 + 剪贴板粘贴按钮
				ui.Row(c).
					WidthPercent(100).
					AlignItems(ui.Center).
					Gap(10).
					Padding(10, 14).
					Radius(14).
					Background(ui.RGBA(22, 29, 43, 0.84)).
					Border(1, ui.RGBA(255, 255, 255, 0.10)).
					Children(func() {
						upBtn := ui.ButtonBase(c).
							Padding(5, 11).
							Radius(8).
							Background(ui.RGBA(255, 255, 255, 0.08)).
							Border(1, ui.RGBA(255, 255, 255, 0.12)).
							Children(func() {
								ui.Text(c, "‹ 上级").FontSize(12).Bold().TextColor(ui.Hex("#E2E8F0"))
							})
						if upBtn.Clicked() {
							app.fmGoUp()
						}

						ui.Text(c, app.fmDir).FontSize(13).Bold().TextColor(ui.Hex("#E2E8F0"))

						ui.Spacer(c)

						if app.fmClipPath != "" {
							opTag := "已复制"
							if app.fmClipOp == "move" {
								opTag = "已剪切"
							}
							pasteBtn := ui.ButtonBase(c).
								Padding(5, 12).
								Radius(999).
								Gap(6).
								LinearGradient(ui.LinearGradient{
									From:  ui.Hex("#38BDF8"),
									To:    ui.Hex("#1D7AFC"),
									Angle: 135,
								}).
								Children(func() {
									ui.Text(c, fmt.Sprintf("%s: %s · 粘贴(Y)", opTag, filepath.Base(app.fmClipPath))).
										FontSize(12).Bold().TextColor(ui.Hex("#FFFFFF"))
								})
							if pasteBtn.Clicked() {
								app.fmPaste()
							}

							clearClipBtn := ui.ButtonBase(c).
								Padding(5, 9).
								Radius(999).
								Background(ui.RGBA(255, 255, 255, 0.08)).
								Border(1, ui.RGBA(255, 255, 255, 0.14)).
								Children(func() {
									ui.Text(c, "×").FontSize(12).Bold().TextColor(ui.Hex("#CBD5E1"))
								})
							if clearClipBtn.Clicked() {
								app.fmClearClipboard()
							}
						} else {
							ui.Text(c, fmt.Sprintf("%d 项", len(app.fmEntries))).
								FontSize(12).TextColor(ui.Hex("#64748B"))
						}

						recvBtn := ui.ButtonBase(c).
							Padding(5, 12).
							Radius(999).
							Background(ui.RGBA(16, 185, 129, 0.16)).
							Border(1, ui.RGBA(16, 185, 129, 0.34)).
							Children(func() {
								ui.Text(c, "接收文件 (Start)").FontSize(12).Bold().TextColor(ui.Hex("#34D399"))
							})
						if recvBtn.Clicked() {
							app.fmOpenReceive()
						}
					})

				// 上下文操作条（选中项按 X 或点击文件时出现，不溢出屏幕）
				if app.fmActionOpen {
					if cur := app.fmCurrentEntry(); cur != nil {
						actions := app.fmActionsForCurrent()
						ui.Row(c).
							WidthPercent(100).
							AlignItems(ui.Center).
							Gap(10).
							Padding(10, 14).
							Radius(14).
							Background(ui.RGBA(15, 23, 42, 0.94)).
							Border(1.5, ui.RGBA(56, 189, 248, 0.45)).
							Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.35)).
							Children(func() {
								ui.Text(c, cur.Name).FontSize(13).Bold().TextColor(ui.Hex("#7DD3FC"))
								ui.Spacer(c)

								for i, act := range actions {
									idx := i
									action := act
									focused := (app.fmActionIdx == idx)

									label := action
									bg := ui.RGBA(255, 255, 255, 0.08)
									fg := ui.Hex("#F1F5F9")
									if action == "添加到游戏库" {
										bg = ui.RGBA(56, 189, 248, 0.20)
										fg = ui.Hex("#38BDF8")
									} else if action == "解压" {
										bg = ui.RGBA(16, 185, 129, 0.18)
										fg = ui.Hex("#34D399")
									} else if action == "固定到左侧" || action == "取消固定" {
										bg = ui.RGBA(251, 191, 36, 0.16)
										fg = ui.Hex("#FBBF24")
									} else if action == "删除" {
										if app.fmConfirmDelete && focused {
											label = "确认删除!"
											bg = ui.Hex("#DC2626")
											fg = ui.Hex("#FFFFFF")
										} else {
											bg = ui.RGBA(239, 68, 68, 0.16)
											fg = ui.Hex("#FCA5A5")
										}
									}

									ab := ui.ButtonBase(c).
										Padding(6, 14).
										Radius(8).
										Background(bg)
									if focused {
										ab.Border(1.5, ui.Hex("#E0F2FE")).
											Shadow(0, 0, 14, 0, ui.RGBA(56, 189, 248, 0.55))
									} else {
										ab.Border(1, ui.RGBA(255, 255, 255, 0.12))
									}
									ab.Children(func() {
										ui.Text(c, label).FontSize(13).Bold().TextColor(fg)
									})
									if ab.Clicked() {
										app.fmActionIdx = idx
										app.fmExecuteAction(action)
									}
								}

								cancelBtn := ui.ButtonBase(c).
									Padding(6, 12).
									Radius(8).
									Background(ui.RGBA(255, 255, 255, 0.05)).
									Children(func() {
										ui.Text(c, "取消").FontSize(12).TextColor(ui.Hex("#94A3B8"))
									})
								if cancelBtn.Clicked() {
									app.fmActionOpen = false
									app.fmConfirmDelete = false
								}
							})
					}
				}

				// 文件列表卡片（固定窗口化渲染 8 行 / 操作栏展开时 7 行，撑满右侧剩余高度，目录仅 0~2 项时布局不塌陷）
				ui.Column(c).
					WidthPercent(100).
					Grow(1).
					Radius(16).
					Background(ui.RGBA(22, 29, 43, 0.84)).
					Border(1, ui.RGBA(255, 255, 255, 0.10)).
					Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.38)).
					Padding(10).
					Gap(4).
					Children(func() {
						if len(app.fmEntries) == 0 {
							ui.Column(c).WidthPercent(100).Grow(1).Center().Gap(6).Children(func() {
								ui.Text(c, "当前目录为空").FontSize(16).Bold().TextColor(ui.Hex("#94A3B8"))
								ui.Text(c, "按 B 返回上一级目录，或按 Y 粘贴剪贴板文件").FontSize(12).TextColor(ui.Hex("#64748B"))
							})
							return
						}

						visibleRows := 8
						if app.fmActionOpen {
							visibleRows = 7
						}
						entries := app.fmEntries
						total := len(entries)
						start := 0
						if app.fmSelectedIdx >= visibleRows {
							start = app.fmSelectedIdx - visibleRows + 1
						}
						end := start + visibleRows
						if end > total {
							end = total
							start = end - visibleRows
							if start < 0 {
								start = 0
							}
						}

						clickedEntry := -1
						for i := start; i < end; i++ {
							idx := i
							entry := entries[idx]
							focused := (app.fmPanel == 1 && app.fmSelectedIdx == idx)

							row := ui.ButtonBase(c).
								WidthPercent(100).
								Padding(9, 14).
								Gap(12).
								Radius(10)

							if focused {
								row.Background(ui.RGBA(255, 255, 255, 0.10)).
									Border(1.5, ui.RGBA(224, 242, 254, 0.85)).
									Shadow(0, 0, 16, 0, ui.RGBA(147, 197, 253, 0.25))
							} else {
								row.Background(ui.RGBA(255, 255, 255, 0.02)).
									Border(1, ui.RGBA(255, 255, 255, 0.04))
							}

							tag := "FILE"
							tagBg := ui.RGBA(255, 255, 255, 0.07)
							tagFg := ui.Hex("#94A3B8")
							rightText := files.FormatSize(entry.Size)
							if entry.IsDir {
								tag = "DIR"
								tagBg = ui.RGBA(56, 189, 248, 0.16)
								tagFg = ui.Hex("#38BDF8")
								rightText = "目录 ›"
							} else if entry.IsExe {
								tag = "EXE"
								tagBg = ui.RGBA(139, 92, 246, 0.20)
								tagFg = ui.Hex("#A78BFA")
							} else if entry.IsArchive {
								tag = "ZIP"
								tagBg = ui.RGBA(16, 185, 129, 0.16)
								tagFg = ui.Hex("#34D399")
							}

							row.Children(func() {
								ui.Box(c).
									Width(40).
									Center().
									Padding(2, 0).
									Radius(5).
									Background(tagBg).
									Children(func() {
										ui.Text(c, tag).FontSize(10).Bold().TextColor(tagFg)
									})

								ui.Text(c, entry.Name).FontSize(14).Bold().TextColor(ui.Hex("#F8FAFC"))

								ui.Spacer(c)

								ui.Text(c, rightText).FontSize(12).TextColor(ui.Hex("#94A3B8"))
							})

							if row.Clicked() {
								clickedEntry = idx
							}
						}
						if clickedEntry >= 0 && clickedEntry < len(entries) {
							entry := entries[clickedEntry]
							app.fmPanel = 1
							app.fmSelectedIdx = clickedEntry
							if entry.IsDir {
								app.fmOpenDir(entry.Path)
							} else {
								app.fmOpenActionMenu()
							}
						}

						// 滚动窗口页码提示（贴底显示）
						if total > visibleRows {
							ui.Spacer(c)
							ui.Row(c).WidthPercent(100).Padding(4, 8).Children(func() {
								ui.Text(c, fmt.Sprintf("显示第 %d - %d 项，共 %d 项（▲ / ▼ 滚动）", start+1, end, total)).
									FontSize(11).TextColor(ui.Hex("#64748B"))
							})
						}
					})
			})
		})
	})
}

// 局域网接收文件 · 独立二级页面（Windows 浏览器拖拽上传至 ~/Downloads，按 B 返回）
func (app *AppState) viewFilesReceive(c *ui.Context) {
	ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(8, 0).Children(func() {
		ui.Column(c).Width(760).Gap(16).Children(func() {
			// 二级页顶栏
			ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
				backBtn := ui.ButtonBase(c).
					Padding(8, 16).
					Radius(999).
					Gap(8).
					Background(ui.RGBA(255, 255, 255, 0.08)).
					Border(1, ui.RGBA(255, 255, 255, 0.14)).
					Children(func() {
						renderCircleKey(c, "B", false)
						ui.Text(c, "返回").FontSize(14).Bold().TextColor(ui.Hex("#F1F5F9"))
					})
				if backBtn.Clicked() {
					app.fmCloseReceive()
					app.statusMsg = "已关闭局域网接收服务"
				}

				ui.Text(c, "局域网接收文件").FontSize(22).Bold().TextColor(ui.Hex("#F8FAFC"))

				ui.Spacer(c)

				ui.Row(c).
					AlignItems(ui.Center).
					Gap(7).
					Padding(5, 12).
					Radius(999).
					Background(ui.RGBA(16, 185, 129, 0.14)).
					Border(1, ui.RGBA(16, 185, 129, 0.30)).
					Children(func() {
						ui.Box(c).Size(7, 7).Radius(4).Background(ui.Hex("#34D399"))
						ui.Text(c, "等待上传").FontSize(12).TextColor(ui.Hex("#6EE7B7"))
					})
			})

			// 主接收卡片
			ui.Column(c).
				WidthPercent(100).
				Radius(18).
				Background(ui.RGBA(22, 29, 43, 0.86)).
				Border(1, ui.RGBA(255, 255, 255, 0.10)).
				Shadow(0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.45)).
				Padding(26).
				Gap(20).
				Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(32).Children(func() {
						if app.fmRecvQR != nil {
							ui.Box(c).
								Padding(12).
								Radius(16).
								Background(ui.Hex("#FFFFFF")).
								Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.35)).
								Children(func() {
									ui.Image(c, app.fmRecvQR).Size(196, 196).Fit(ui.Contain)
								})
						}

						ui.Column(c).Grow(1).Gap(10).Children(func() {
							ui.Text(c, "在浏览器中打开以下网址").FontSize(14).TextColor(ui.Hex("#94A3B8"))
							ui.Box(c).
								Padding(10, 16).
								Radius(10).
								Background(ui.RGBA(10, 15, 26, 0.80)).
								Border(1, ui.RGBA(56, 189, 248, 0.35)).
								Children(func() {
									ui.Text(c, app.fmRecvURL).FontSize(22).Bold().TextColor(ui.Hex("#38BDF8"))
								})

							ui.Text(c, "直接把软件、压缩包或 Mod 拖入浏览器窗口即可满速上传。").
								FontSize(13).TextColor(ui.Hex("#CBD5E1"))
							ui.Text(c, fmt.Sprintf("保存目录：%s", app.fmRecvDir)).
								FontSize(12).TextColor(ui.Hex("#64748B"))
							ui.Text(c, "仅支持上传，不开放下载；按 B 返回后自动关闭端口并刷新当前目录。").
								FontSize(12).TextColor(ui.Hex("#64748B"))
						})
					})

					// 实时已接收文件记录（最多显示最近 4 条）
					if len(app.fmRecvRecent) > 0 {
						ui.Column(c).
							WidthPercent(100).
							Padding(12, 14).
							Radius(12).
							Background(ui.RGBA(16, 185, 129, 0.08)).
							Border(1, ui.RGBA(16, 185, 129, 0.22)).
							Gap(6).
							Children(func() {
								ui.Text(c, "本次已接收文件").FontSize(12).Bold().TextColor(ui.Hex("#34D399"))
								for _, item := range app.fmRecvRecent {
									ui.Text(c, "✓  "+item).FontSize(13).TextColor(ui.Hex("#E2E8F0"))
								}
							})
					}
				})
		})
	})
}

// 网站导航主舞台：3 列大卡片网格，点击或按 A 通过 Steam 内置浏览器 (steam://openurl/) 打开
func (app *AppState) viewSites(c *ui.Context) {
	ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(14, 0).Children(func() {
		ui.Column(c).Width(970).Gap(20).Children(func() {
			// 顶部极简标题栏
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, "网站导航").FontSize(22).Bold().TextColor(ui.Hex("#F8FAFC"))
					ui.Text(c, "精选常用站点，点击后直接通过 Steam 内置浏览器打开").
						FontSize(13).TextColor(ui.Hex("#94A3B8"))
				})
				ui.Spacer(c)
				ui.Box(c).
					Background(ui.RGBA(255, 255, 255, 0.06)).
					Border(1, ui.RGBA(255, 255, 255, 0.10)).
					Radius(999).
					Padding(5, 14).
					Children(func() {
						ui.Text(c, fmt.Sprintf("共 %d 个站点", len(app.sites))).
							FontSize(12).Bold().TextColor(ui.Hex("#CBD5E1"))
					})
			})

			// 3 列毛玻璃卡片网格
			for rowStart := 0; rowStart < len(app.sites); rowStart += siteGridCols {
				rowEnd := rowStart + siteGridCols
				if rowEnd > len(app.sites) {
					rowEnd = len(app.sites)
				}
				ui.Row(c).WidthPercent(100).Gap(20).Children(func() {
					for idx := rowStart; idx < rowEnd; idx++ {
						i := idx
						site := app.sites[i]
						focused := (app.siteFocus == i)

						accent := ui.Hex("#38BDF8")
						if site.AccentColor != "" {
							accent = ui.Hex(site.AccentColor)
						}

						card := ui.ButtonBase(c).
							Size(310, 168).
							Padding(18, 20).
							Radius(18)

						if focused {
							card.Background(ui.RGBA(28, 37, 56, 0.92)).
								Border(1.5, ui.RGBA(224, 242, 254, 0.88)).
								Shadow(0, 12, 32, 0, ui.RGBA(147, 197, 253, 0.28))
						} else {
							card.Background(ui.RGBA(22, 29, 43, 0.80)).
								Border(1, ui.RGBA(255, 255, 255, 0.10)).
								Shadow(0, 10, 26, 0, ui.RGBA(0, 0, 0, 0.35))
						}

						card.Children(func() {
							ui.Column(c).Fill().Gap(10).Children(func() {
								// 顶行：品牌徽章 + Steam 浏览器角标
								ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
									badgeText := site.Badge
									if badgeText == "" {
										badgeText = "WEB"
									}
									ui.Box(c).
										Background(accent).
										Radius(10).
										Padding(5, 12).
										Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, 0.30)).
										Children(func() {
											ui.Text(c, badgeText).FontSize(13).Bold().TextColor(ui.Hex("#FFFFFF"))
										})
									ui.Spacer(c)
									ui.Text(c, "Steam 浏览器 ↗").FontSize(11).TextColor(ui.Hex("#94A3B8"))
								})

								// 中部：站点名称与简介
								ui.Column(c).Gap(4).Children(func() {
									ui.Text(c, site.Name).FontSize(20).Bold().TextColor(ui.Hex("#F8FAFC"))
									ui.Text(c, site.Subtitle).FontSize(12).TextColor(ui.Hex("#94A3B8"))
								})

								ui.Spacer(c)

								// 底部：域名与聚焦按键提示
								ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
									ui.Text(c, site.HostDisplay()).FontSize(12).TextColor(ui.Hex("#64748B"))
									ui.Spacer(c)
									if focused {
										ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
											renderCircleKey(c, "A", true)
											ui.Text(c, "打开").FontSize(12).Bold().TextColor(ui.Hex("#E2E8F0"))
										})
									}
								})
							})
						})

						if card.Clicked() {
							app.siteFocus = i
							mygo.Haptics.Selection()
							app.openSite(i)
						}
					}
				})
			}
		})
	})
}

// Flash 游乐场：云端按需下载 + 分类筛选 + 窗口化 3 列封面网格视图（内置 Ruffle 原生内核 + uinput 手柄适配）
func (app *AppState) viewFlash(c *ui.Context) {
	games := app.filteredFlashGames()
	app.clampFlashFocus()

	ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(2, 0).Children(func() {
		ui.Column(c).Width(1040).Gap(10).Children(func() {
			// 1. 顶部精简标题栏 + 状态胶囊 + 页码 + 刷新按钮
			installedCount := 0
			for _, g := range app.flashGames {
				if g.Installed {
					installedCount++
				}
			}

			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
				dot := ui.Hex("#38BDF8")
				statusText := fmt.Sprintf("云端收录 %d 款 · 本地已装 %d 款", len(app.flashGames), installedCount)
				if app.flashSession != nil {
					dot = ui.Hex("#34D399")
					statusText = "游戏运行中 · 同时按 Select+Start 退出"
				} else if app.flashLaunching {
					dot = ui.Hex("#F59E0B")
					statusText = "正在启动游戏..."
				} else if app.flashDownloadingID != "" {
					dot = ui.Hex("#38BDF8")
					statusText = "下载中 · " + app.flashDownloadProgress
				} else if app.flashSyncing {
					dot = ui.Hex("#F59E0B")
					statusText = "正在同步云端目录..."
				}

				ui.Box(c).Size(10, 10).Radius(5).Background(dot)
				ui.Text(c, "Flash 游乐场").FontSize(20).Bold().TextColor(ui.Hex("#F8FAFC"))

				ui.Box(c).
					Background(ui.RGBA(255, 255, 255, 0.07)).
					Border(1, ui.RGBA(255, 255, 255, 0.09)).
					Radius(999).
					Padding(4, 12).
					Children(func() {
						ui.Text(c, statusText).FontSize(12).TextColor(ui.Hex("#CBD5E1"))
					})

				ui.Spacer(c)

				if len(games) > 0 {
					ui.Box(c).
						Background(ui.RGBA(56, 189, 248, 0.12)).
						Border(1, ui.RGBA(56, 189, 248, 0.24)).
						Radius(999).
						Padding(4, 11).
						Children(func() {
							ui.Text(c, fmt.Sprintf("%d / %d", app.flashFocus+1, len(games))).
								FontSize(12).Bold().TextColor(ui.Hex("#7DD3FC"))
						})
				}

				refreshBtn := ui.ButtonBase(c).
					Padding(5, 12).
					Radius(999).
					Gap(6).
					Background(ui.RGBA(255, 255, 255, 0.07)).
					Border(1, ui.RGBA(255, 255, 255, 0.12)).
					Children(func() {
						renderCircleKey(c, "X", false)
						ui.Text(c, "刷新目录").FontSize(12).Bold().TextColor(ui.Hex("#E2E8F0"))
					})
				if refreshBtn.Clicked() {
					app.syncFlashCatalog(true)
				}
			})

			// 2. 分类筛选胶囊栏（L2 / R2 手柄快速切换，亦支持点击）+ 触屏/鼠标翻页按钮
			totalRows := (len(games) + flashGridCols - 1) / flashGridCols
			focusedRow := app.flashFocus / flashGridCols
			startRow := 0
			if focusedRow >= flashGridVisibleRows {
				startRow = focusedRow - flashGridVisibleRows + 1
			}
			endRow := startRow + flashGridVisibleRows
			if endRow > totalRows {
				endRow = totalRows
				startRow = endRow - flashGridVisibleRows
				if startRow < 0 {
					startRow = 0
				}
			}

			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
				renderKeyCap(c, "L2")
				for _, cat := range flashCategoryOrder {
					category := cat
					active := (app.flashCategory == category || (app.flashCategory == "" && category == "全部"))
					cnt := app.flashCategoryCount(category)
					label := fmt.Sprintf("%s %d", category, cnt)
					pill := ui.ButtonBase(c).
						Padding(4, 10).
						Radius(999)
					if active {
						pill.LinearGradient(ui.LinearGradient{
							From:  ui.Hex("#38BDF8"),
							To:    ui.Hex("#1D7AFC"),
							Angle: 135,
						}).Shadow(0, 4, 14, 0, ui.RGBA(56, 189, 248, 0.32))
					} else {
						pill.Background(ui.RGBA(255, 255, 255, 0.06)).
							Border(1, ui.RGBA(255, 255, 255, 0.09))
					}
					pill.Children(func() {
						fg := ui.Hex("#CBD5E1")
						if active {
							fg = ui.Hex("#FFFFFF")
						}
						ui.Text(c, label).FontSize(11).Bold().TextColor(fg)
					})
					if pill.Clicked() {
						app.setFlashCategory(category)
					}
				}
				renderKeyCap(c, "R2")

				ui.Spacer(c)

				if totalRows > flashGridVisibleRows {
					prevBtn := ui.ButtonBase(c).
						Padding(4, 10).
						Radius(8).
						Background(ui.RGBA(255, 255, 255, 0.06)).
						Border(1, ui.RGBA(255, 255, 255, 0.10)).
						Children(func() {
							ui.Text(c, "▲ 上翻").FontSize(11).TextColor(ui.Hex("#CBD5E1"))
						})
					if prevBtn.Clicked() {
						next := app.flashFocus - flashGridCols*flashGridVisibleRows
						if next < 0 {
							next = 0
						}
						app.flashFocus = next
						mygo.Haptics.Selection()
					}

					ui.Text(c, fmt.Sprintf("第 %d-%d / %d 行", startRow+1, endRow, totalRows)).
						FontSize(11).TextColor(ui.Hex("#64748B"))

					nextBtn := ui.ButtonBase(c).
						Padding(4, 10).
						Radius(8).
						Background(ui.RGBA(255, 255, 255, 0.06)).
						Border(1, ui.RGBA(255, 255, 255, 0.10)).
						Children(func() {
							ui.Text(c, "下翻 ▼").FontSize(11).TextColor(ui.Hex("#CBD5E1"))
						})
					if nextBtn.Clicked() {
						next := app.flashFocus + flashGridCols*flashGridVisibleRows
						if next >= len(games) {
							next = len(games) - 1
						}
						app.flashFocus = next
						mygo.Haptics.Selection()
					}
				}
			})

			// 3. 窗口化 3 列 × 2 行封面卡片网格（始终将焦点行锁定在屏幕视口内，50+ 款游戏流畅 60fps 浏览）
			if len(games) == 0 {
				emptyText := "当前分类下暂无游戏，按 L2 / R2 切换其它分类"
				if len(app.flashGames) == 0 {
					if app.flashSyncing {
						emptyText = "正在连接云端游戏目录..."
					} else {
						emptyText = "暂未获取到游戏列表，请按 X 刷新或将自定义 .swf 放入 " + app.flashRomsDir
					}
				} else if app.flashCategory == "已安装" {
					emptyText = "暂未下载任何 Flash 游戏，切换到「全部」按 A 即可一键下载游玩"
				}
				ui.Column(c).
					WidthPercent(100).
					Center().
					Padding(56, 24).
					Radius(18).
					Background(ui.RGBA(22, 29, 43, 0.80)).
					Border(1, ui.RGBA(255, 255, 255, 0.09)).
					Gap(10).
					Children(func() {
						ui.Text(c, emptyText).FontSize(14).TextColor(ui.Hex("#94A3B8"))
					})
			} else {
				for row := startRow; row < endRow; row++ {
					rowStart := row * flashGridCols
					rowEnd := rowStart + flashGridCols
					if rowEnd > len(games) {
						rowEnd = len(games)
					}
					ui.Row(c).WidthPercent(100).Gap(18).Children(func() {
						for idx := rowStart; idx < rowEnd; idx++ {
							i := idx
							g := games[i]
							focused := (app.flashFocus == i)
							isDownloading := (app.flashDownloadingID == g.ID)

							accent := ui.Hex("#38BDF8")
							if g.AccentColor != "" {
								accent = ui.Hex(g.AccentColor)
							}

							card := ui.ButtonBase(c).
								Size(334, 212).
								Padding(9).
								Radius(16)

							if focused {
								card.Background(ui.RGBA(28, 37, 56, 0.94)).
									Border(1.5, ui.RGBA(224, 242, 254, 0.90)).
									Shadow(0, 12, 30, 0, ui.RGBA(147, 197, 253, 0.30))
							} else {
								card.Background(ui.RGBA(22, 29, 43, 0.82)).
									Border(1, ui.RGBA(255, 255, 255, 0.09)).
									Shadow(0, 8, 22, 0, ui.RGBA(0, 0, 0, 0.35))
							}

							card.Children(func() {
								ui.Column(c).Fill().Gap(8).Children(func() {
									// 顶部封面区
									app.flashCoverMu.Lock()
									bm := app.flashCoverCache[g.ID]
									app.flashCoverMu.Unlock()
									if bm != nil {
										ui.Image(c, bm).
											Size(316, 124).
											Radius(10).
											Fit(ui.Cover)
									} else {
										ui.Column(c).
											Size(316, 124).
											Center().
											Radius(10).
											LinearGradient(ui.LinearGradient{
												From:  ui.RGBA(30, 41, 59, 0.95),
												To:    ui.RGBA(15, 23, 42, 0.95),
												Angle: 135,
											}).
											Border(1, ui.RGBA(255, 255, 255, 0.08)).
											Gap(5).
											Children(func() {
												ui.Text(c, g.Name).FontSize(18).Bold().TextColor(ui.Hex("#F8FAFC"))
												ui.Text(c, g.Badge).FontSize(11).TextColor(ui.Hex("#94A3B8"))
											})
									}

									// 底部标题 + 分类与安装状态胶囊
									ui.Column(c).WidthPercent(100).Padding(0, 4).Gap(4).Children(func() {
										ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
											ui.Text(c, g.Name).FontSize(15).Bold().TextColor(ui.Hex("#F8FAFC"))
											ui.Spacer(c)

											// 状态徽章
											pillText := flash.FormatBytes(g.SWFSize)
											if pillText == "" {
												pillText = "云端"
											}
											pillBg := ui.RGBA(255, 255, 255, 0.08)
											pillFg := ui.Hex("#CBD5E1")
											if isDownloading {
												pillText = "下载中"
												pillBg = ui.RGBA(56, 189, 248, 0.20)
												pillFg = ui.Hex("#7DD3FC")
											} else if g.HasUpdate {
												pillText = "有更新"
												pillBg = ui.RGBA(245, 158, 11, 0.20)
												pillFg = ui.Hex("#FCD34D")
											} else if g.Installed {
												pillText = "已安装"
												pillBg = ui.RGBA(16, 185, 129, 0.18)
												pillFg = ui.Hex("#34D399")
											}
											ui.Box(c).
												Background(pillBg).
												Radius(999).
												Padding(2, 8).
												Children(func() {
													ui.Text(c, pillText).FontSize(10).Bold().TextColor(pillFg)
												})
										})

										ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
											ui.Box(c).
												Background(accent).
												Radius(6).
												Padding(2, 7).
												Children(func() {
													ui.Text(c, g.Badge).FontSize(10).Bold().TextColor(ui.Hex("#FFFFFF"))
												})
											ui.Text(c, g.Subtitle).FontSize(11).TextColor(ui.Hex("#94A3B8"))
											ui.Spacer(c)
											if focused {
												actLabel := "下载"
												if isDownloading {
													actLabel = "下载中"
												} else if g.HasUpdate {
													actLabel = "更新"
												} else if g.Installed {
													actLabel = "游玩"
												}
												ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
													renderCircleKey(c, "A", true)
													ui.Text(c, actLabel).FontSize(11).Bold().TextColor(ui.Hex("#F8FAFC"))
												})
											}
										})
									})
								})
							})

							if card.Clicked() {
								app.flashFocus = i
								mygo.Haptics.Selection()
								app.triggerFlashPrimaryAction(i)
							}
						}
					})
				}
			}

			// 4. 当前聚焦游戏的按键说明提示条
			if app.flashFocus >= 0 && app.flashFocus < len(games) {
				sel := games[app.flashFocus]
				hint := sel.ControlSummary
				if hint == "" {
					hint = "按 A 下载游戏与专属 Steam Deck 手柄配置"
				}
				ui.Row(c).
					WidthPercent(100).
					AlignItems(ui.Center).
					Padding(8, 14).
					Radius(12).
					Background(ui.RGBA(22, 29, 43, 0.78)).
					Border(1, ui.RGBA(255, 255, 255, 0.08)).
					Gap(10).
					Children(func() {
						ui.Text(c, "按键说明").FontSize(12).Bold().TextColor(ui.Hex("#7DD3FC"))
						ui.Text(c, hint).FontSize(12).TextColor(ui.Hex("#CBD5E1"))
					})
			}
		})
	})
}
