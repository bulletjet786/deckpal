package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"deckhero/pkg/steam"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type AppState struct {
	win         *mygo.Window
	games       []steam.Game
	selected    *steam.Game
	coverBitmap *ui.Bitmap
	isRolling   bool
	statusMsg   string
	steamRoot   string
	gamesCount  int
}

func newAppState() *AppState {
	app := &AppState{
		statusMsg: "正在扫描 Steam 游戏库...",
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
			app.statusMsg = fmt.Sprintf("已成功加载 %d 款已安装游戏", len(games))
			app.pickInitial()
			return
		}
	}

	app.games = nil
	app.gamesCount = 0
	app.selected = nil
	app.coverBitmap = nil
	app.statusMsg = "未检测到已安装的 Steam 游戏，请在 Steam 中安装游戏后刷新"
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
		// Fun lottery roll animation with slowing intervals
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
		app.statusMsg = fmt.Sprintf("🚀 已启动《%s》！", app.selected.Name)
	}
}

func (app *AppState) view(c *ui.Context) {
	// Set SteamOS-like dark theme
	c.SetTheme(ui.DarkTheme())

	// Main container
	ui.Column(c).Fill().Padding(24).Gap(16).Children(func() {
		// Header row
		ui.Row(c).Justify(ui.Start).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, "🎮 DeckHero").FontSize(24).Bold()
			ui.Text(c, "Steam Deck 游戏随机器").FontSize(14).TextColor(ui.Hex("#8E9297"))

			ui.Spacer(c)

			ui.Badge(c, fmt.Sprintf("已安装游戏：%d 款", app.gamesCount))
		})

		ui.Divider(c)

		// Center lottery stage
		ui.Column(c).Fill().Center().Gap(18).Children(func() {
			if app.selected != nil {
				// Cover Art or Placeholder Card
				if app.coverBitmap != nil {
					ui.Image(c, app.coverBitmap).
						Size(200, 300).
						Radius(12).
						Fit(ui.Cover).
						Border(2, ui.Hex("#3A3F4B"))
				} else {
					// Fallback styled card for games without local cover art
					ui.Column(c).
						Size(200, 300).
						Center().
						Radius(12).
						Background(ui.Hex("#1E222B")).
						Border(2, ui.Hex("#3A3F4B")).
						Padding(16).
						Gap(12).
						Children(func() {
							ui.Text(c, "🎮").FontSize(48)
							ui.Text(c, app.selected.Name).
								FontSize(16).
								Bold().
								TextAlign(ui.Center)
						})
				}

				// Game Title
				ui.Text(c, app.selected.Name).
					FontSize(28).
					Bold().
					TextAlign(ui.Center)

				// AppID / Info Tag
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

				// Big Action Buttons
				ui.Row(c).Gap(16).Center().Children(func() {
					// Roll button
					rollLabel := "🎲 随机抽一个！"
					if app.isRolling {
						rollLabel = "🎲 抽奖中..."
					}
					if ui.Button(c, rollLabel).Padding(12, 24).Radius(8).Clicked() {
						app.roll()
					}

					// Launch Game button
					if ui.PrimaryButton(c, "🚀 启动游戏").Padding(12, 28).Radius(8).Clicked() {
						app.launch()
						c.Toast(fmt.Sprintf("正在唤起 Steam 启动《%s》", app.selected.Name))
					}
				})
			} else {
				// Empty state
				ui.Column(c).Center().Gap(14).Children(func() {
					ui.Text(c, "📭").FontSize(48)
					ui.Text(c, "未检测到已安装的 Steam 游戏").FontSize(20).Bold()
					ui.Text(c, "请确保 Steam 正在运行且已下载安装游戏，然后点击下方刷新").
						FontSize(13).
						TextColor(ui.Hex("#8E9297"))
				})
			}
		})

		ui.Divider(c)

		// Footer Status bar
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, app.statusMsg).FontSize(13).TextColor(ui.Hex("#A0A5B1"))

			ui.Spacer(c)

			// Reload button
			if ui.Button(c, "🔄 刷新游戏库").FontSize(12).Clicked() {
				app.loadGames()
			}
		})
	})
}

func main() {
	log.Println("[DeckHero] Initializing app state...")
	app := newAppState()
	log.Printf("[DeckHero] Loaded %d games\n", app.gamesCount)

	mygo.App.WhenReady(func() {
		log.Println("[DeckHero] App is ready, creating window...")
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "DeckHero - 游戏随机器",
			Width:     960,
			Height:    640,
			MinWidth:  800,
			MinHeight: 560,
			Content:   ui.View(app.view),
		})
		log.Println("[DeckHero] Window created successfully")
	})

	log.Println("[DeckHero] Entering App.Run()...")
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	log.Println("[DeckHero] App.Run() returned cleanly")
}
