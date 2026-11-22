package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"deckhero/pkg/steam"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/game/gamepad"
	"github.com/egoist/mygo/ui"
)

type Tab int

const (
	TabRoulette Tab = iota
	TabCount
)

type AppState struct {
	win         *mygo.Window
	currentTab  Tab
	statusMsg   string
	steamRoot   string

	// Roulette Module
	games       []steam.Game
	selected    *steam.Game
	coverBitmap *ui.Bitmap
	isRolling   bool
	gamesCount  int
}

func newAppState() *AppState {
	app := &AppState{
		currentTab: TabRoulette,
		statusMsg:  "DeckHero 就绪",
	}
	app.loadGames()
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

			// A 键 (South): 抽选页面触发抽奖
			if s.JustPressed(lastState, gamepad.South) {
				if app.win != nil {
					app.win.Update(func() {
						app.roll()
						mygo.Haptics.Medium()
					})
				}
			}

			// Y 键 (North): 启动当前游戏
			if s.JustPressed(lastState, gamepad.North) {
				if app.win != nil {
					app.win.Update(func() {
						app.launch()
						mygo.Haptics.Heavy()
					})
				}
			}

			// X 键 (West): 刷新游戏库
			if s.JustPressed(lastState, gamepad.West) {
				if app.win != nil {
					app.win.Update(func() {
						app.loadGames()
						mygo.Haptics.Light()
					})
				}
			}

			// 十字键左 / 右：手动切换游戏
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
		app.roll()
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
		})

		ui.Divider(c)

		// 2. 主区域：左侧导航栏（仅包含游戏抽选） + 右侧功能主舞台
		ui.Row(c).Grow(1).Gap(14).Children(func() {
			// 左侧导航侧边栏 (Sidebar)
			ui.Column(c).Width(180).Gap(8).Children(func() {
				// 仅保留一个“游戏抽选”导航项
				ui.Button(c, "🎲 游戏抽选").
					Padding(12, 16).
					Radius(8).
					Background(ui.Hex("#1A9FFF")).
					TextColor(ui.Hex("#FFFFFF")).
					Bold()

				ui.Spacer(c)

				// 侧边栏底部刷新按钮
				if ui.Button(c, "🔄 刷新游戏库 (X)").FontSize(12).Padding(8, 12).Radius(6).Clicked() {
					app.loadGames()
					c.Toast("已重新扫描 Steam 游戏库")
				}
			})

			// 分割竖线
			ui.Divider(c).Vertical()

			// 右侧功能主舞台 (Stage)
			ui.Scroll(c).Grow(1).Padding(12, 16).Children(func() {
				app.viewRoulette(c)
			})
		})

		ui.Divider(c)

		// 3. 底部手柄提示条与状态栏
		ui.Row(c).AlignItems(ui.Center).Gap(16).Children(func() {
			// 控制器快捷键引导文字
			ui.Text(c, "[A] 随机抽一个   [Y] 启动游戏   [X] 刷新游戏库   [◀/▶] 切换游戏").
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

// ----------------- 程序入口 -----------------

func main() {
	log.Println("[DeckHero] Initializing app state...")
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
