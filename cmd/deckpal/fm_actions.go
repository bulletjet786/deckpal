package main

import (
	"fmt"
	"os"
	"path/filepath"

	"deckpal/pkg/files"
	"deckpal/pkg/steam"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	"github.com/egoist/mygo/ui"
)

const fmPinnedPrefKey = "fm_pinned_shortcuts"

func (app *AppState) initFileManager() {
	steamRoot, _ := steam.FindSteamRoot()
	app.fmSteamRoot = steamRoot
	preferences.Get(fmPinnedPrefKey, &app.fmPinnedShortcuts)
	app.fmRebuildShortcuts()
	app.fmPanel = 1

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "/"
	}
	app.fmOpenDir(home)
}

func (app *AppState) fmRebuildShortcuts() {
	base := files.GetQuickShortcuts(app.fmSteamRoot)
	seen := make(map[string]bool, len(base))
	list := make([]files.Shortcut, 0, len(base)+len(app.fmPinnedShortcuts))
	for _, sc := range base {
		clean := filepath.Clean(sc.Path)
		sc.Path = clean
		sc.Pinned = false
		seen[clean] = true
		list = append(list, sc)
	}
	for _, sc := range app.fmPinnedShortcuts {
		clean := filepath.Clean(sc.Path)
		if clean == "" || seen[clean] {
			continue
		}
		label := sc.Label
		if label == "" {
			label = filepath.Base(clean)
			if label == "" || label == "." || label == "/" {
				label = clean
			}
		}
		seen[clean] = true
		list = append(list, files.Shortcut{
			Label:  label,
			Path:   clean,
			Pinned: true,
		})
	}
	app.fmShortcuts = list
	if len(app.fmShortcuts) == 0 {
		app.fmShortcutIdx = 0
	} else if app.fmShortcutIdx >= len(app.fmShortcuts) {
		app.fmShortcutIdx = len(app.fmShortcuts) - 1
	}
}

func (app *AppState) fmIsBuiltInShortcut(dir string) bool {
	clean := filepath.Clean(dir)
	for _, sc := range app.fmShortcuts {
		if !sc.Pinned && filepath.Clean(sc.Path) == clean {
			return true
		}
	}
	return false
}

func (app *AppState) fmIsPinned(dir string) bool {
	clean := filepath.Clean(dir)
	for _, sc := range app.fmPinnedShortcuts {
		if filepath.Clean(sc.Path) == clean {
			return true
		}
	}
	return false
}

func (app *AppState) fmTogglePinDir(dir string) {
	clean := filepath.Clean(dir)
	if clean == "" {
		return
	}
	if app.fmIsBuiltInShortcut(clean) {
		app.statusMsg = "该目录已在默认快捷位置中"
		mygo.Haptics.Light()
		return
	}

	// 已固定则取消固定
	for i, sc := range app.fmPinnedShortcuts {
		if filepath.Clean(sc.Path) == clean {
			label := sc.Label
			app.fmPinnedShortcuts = append(app.fmPinnedShortcuts[:i], app.fmPinnedShortcuts[i+1:]...)
			_ = preferences.Set(fmPinnedPrefKey, app.fmPinnedShortcuts)
			app.fmRebuildShortcuts()
			app.statusMsg = fmt.Sprintf("已从快捷位置移除「%s」", label)
			mygo.Haptics.Light()
			return
		}
	}

	label := filepath.Base(clean)
	if label == "" || label == "." || label == "/" {
		label = clean
	}
	app.fmPinnedShortcuts = append(app.fmPinnedShortcuts, files.Shortcut{
		Label:  label,
		Path:   clean,
		Pinned: true,
	})
	_ = preferences.Set(fmPinnedPrefKey, app.fmPinnedShortcuts)
	app.fmRebuildShortcuts()
	app.statusMsg = fmt.Sprintf("已将「%s」加入左侧快捷位置", label)
	mygo.Haptics.Success()
}

func (app *AppState) fmRemoveFocusedShortcut() {
	if app.fmShortcutIdx < 0 || app.fmShortcutIdx >= len(app.fmShortcuts) {
		return
	}
	sc := app.fmShortcuts[app.fmShortcutIdx]
	if !sc.Pinned {
		app.statusMsg = "系统默认快捷位置不可移除"
		mygo.Haptics.Light()
		return
	}
	app.fmTogglePinDir(sc.Path)
}

func (app *AppState) fmClearClipboard() {
	if app.fmClipPath == "" {
		return
	}
	app.fmClipPath = ""
	app.fmClipOp = ""
	app.statusMsg = "已取消剪贴板状态"
	mygo.Haptics.Light()
}

func (app *AppState) fmOpenDir(dir string) {
	entries, err := files.ListDir(dir)
	if err != nil {
		app.statusMsg = fmt.Sprintf("无法打开目录: %v", err)
		return
	}
	app.fmDir = filepath.Clean(dir)
	app.fmEntries = entries
	app.fmSelectedIdx = 0
	app.fmActionOpen = false
	app.fmActionIdx = 0
	app.fmConfirmDelete = false
}

func (app *AppState) fmReloadDir() {
	prevIdx := app.fmSelectedIdx
	entries, err := files.ListDir(app.fmDir)
	if err != nil {
		return
	}
	app.fmEntries = entries
	if len(entries) == 0 {
		app.fmSelectedIdx = 0
	} else if prevIdx >= len(entries) {
		app.fmSelectedIdx = len(entries) - 1
	} else {
		app.fmSelectedIdx = prevIdx
	}
}

func (app *AppState) fmGoUp() {
	parent := filepath.Dir(app.fmDir)
	if parent == app.fmDir {
		return
	}
	oldBase := filepath.Base(app.fmDir)
	app.fmOpenDir(parent)
	for i, e := range app.fmEntries {
		if e.Name == oldBase {
			app.fmSelectedIdx = i
			break
		}
	}
	mygo.Haptics.Light()
}

func (app *AppState) fmCurrentEntry() *files.Entry {
	if len(app.fmEntries) == 0 || app.fmSelectedIdx < 0 || app.fmSelectedIdx >= len(app.fmEntries) {
		return nil
	}
	return &app.fmEntries[app.fmSelectedIdx]
}

func (app *AppState) fmActionsForCurrent() []string {
	e := app.fmCurrentEntry()
	if e == nil {
		return nil
	}
	if e.IsExe {
		return []string{"添加到游戏库", "复制", "移动", "删除"}
	}
	if e.IsArchive {
		return []string{"复制", "移动", "解压", "删除"}
	}
	if e.IsDir && !app.fmIsBuiltInShortcut(e.Path) {
		if app.fmIsPinned(e.Path) {
			return []string{"复制", "移动", "取消固定", "删除"}
		}
		return []string{"复制", "移动", "固定到左侧", "删除"}
	}
	return []string{"复制", "移动", "删除"}
}

func (app *AppState) fmOpenActionMenu() {
	e := app.fmCurrentEntry()
	if e == nil {
		return
	}
	app.fmActionOpen = true
	app.fmConfirmDelete = false
	app.fmActionIdx = 0
	if e.IsArchive {
		app.fmActionIdx = 2 // 压缩包默认高亮「解压」
	}
	mygo.Haptics.Selection()
}

func (app *AppState) fmExecuteAction(action string) {
	e := app.fmCurrentEntry()
	if e == nil {
		return
	}
	entry := *e

	switch action {
	case "复制":
		app.fmClipPath = entry.Path
		app.fmClipOp = "copy"
		app.fmActionOpen = false
		app.fmConfirmDelete = false
		app.statusMsg = fmt.Sprintf("已复制「%s」，进入目标目录按 Y 粘贴", entry.Name)
		mygo.Haptics.Selection()

	case "移动":
		app.fmClipPath = entry.Path
		app.fmClipOp = "move"
		app.fmActionOpen = false
		app.fmConfirmDelete = false
		app.statusMsg = fmt.Sprintf("已剪切「%s」，进入目标目录按 Y 粘贴", entry.Name)
		mygo.Haptics.Selection()

	case "添加到游戏库":
		if app.fmBusy {
			return
		}
		app.fmActionOpen = false
		app.fmConfirmDelete = false
		app.fmBusy = true
		app.statusMsg = fmt.Sprintf("正在将「%s」添加到 Steam 游戏库...", entry.Name)
		go func() {
			err := steam.AddFileToSteam(entry.Path)
			if app.win != nil {
				app.win.Update(func() {
					app.fmBusy = false
					if err != nil {
						app.statusMsg = fmt.Sprintf("添加到游戏库失败: %v", err)
					} else {
						app.statusMsg = fmt.Sprintf("已将「%s」添加到非 Steam 游戏库", entry.Name)
						mygo.Haptics.Success()
					}
				})
			}
		}()

	case "固定到左侧", "取消固定":
		app.fmActionOpen = false
		app.fmConfirmDelete = false
		app.fmTogglePinDir(entry.Path)

	case "解压":
		if app.fmBusy {
			return
		}
		app.fmActionOpen = false
		app.fmConfirmDelete = false
		app.fmBusy = true
		app.statusMsg = fmt.Sprintf("正在解压「%s」...", entry.Name)
		targetDir := app.fmDir
		go func() {
			outDir, err := files.ExtractArchive(entry.Path, targetDir)
			if app.win != nil {
				app.win.Update(func() {
					app.fmBusy = false
					if err != nil {
						app.statusMsg = fmt.Sprintf("解压失败: %v", err)
					} else {
						app.statusMsg = fmt.Sprintf("已解压至「%s」", filepath.Base(outDir))
						app.fmReloadDir()
						mygo.Haptics.Success()
					}
				})
			}
		}()

	case "删除":
		if !app.fmConfirmDelete {
			app.fmConfirmDelete = true
			app.statusMsg = fmt.Sprintf("再次按 A 或点击确认永久删除「%s」，按 B 取消", entry.Name)
			mygo.Haptics.Light()
			return
		}
		if app.fmBusy {
			return
		}
		app.fmActionOpen = false
		app.fmConfirmDelete = false
		app.fmBusy = true
		app.statusMsg = fmt.Sprintf("正在删除「%s」...", entry.Name)
		go func() {
			err := files.DeletePath(entry.Path)
			if app.win != nil {
				app.win.Update(func() {
					app.fmBusy = false
					if err != nil {
						app.statusMsg = fmt.Sprintf("删除失败: %v", err)
					} else {
						if app.fmClipPath == entry.Path {
							app.fmClipPath = ""
							app.fmClipOp = ""
						}
						app.statusMsg = fmt.Sprintf("已删除「%s」", entry.Name)
						app.fmReloadDir()
						mygo.Haptics.Selection()
					}
				})
			}
		}()
	}
}

func (app *AppState) fmPaste() {
	if app.fmBusy {
		return
	}
	if app.fmClipPath == "" || app.fmClipOp == "" {
		app.statusMsg = "剪贴板为空，请先选中文件按 X 复制或移动"
		return
	}
	src := app.fmClipPath
	op := app.fmClipOp
	dstDir := app.fmDir
	baseName := filepath.Base(src)

	app.fmBusy = true
	if op == "move" {
		app.statusMsg = fmt.Sprintf("正在移动「%s」...", baseName)
	} else {
		app.statusMsg = fmt.Sprintf("正在复制「%s」...", baseName)
	}

	go func() {
		var dst string
		var err error
		if op == "move" {
			dst, err = files.MovePath(src, dstDir)
		} else {
			dst, err = files.CopyPath(src, dstDir)
		}
		if app.win != nil {
			app.win.Update(func() {
				app.fmBusy = false
				if err != nil {
					app.statusMsg = fmt.Sprintf("粘贴失败: %v", err)
				} else {
					app.fmClipPath = ""
					app.fmClipOp = ""
					if op == "move" {
						app.statusMsg = fmt.Sprintf("已移动到「%s」", filepath.Base(dst))
					} else {
						app.statusMsg = fmt.Sprintf("已复制为「%s」", filepath.Base(dst))
					}
					app.fmReloadDir()
					mygo.Haptics.Success()
				}
			})
		}
	}()
}

func (app *AppState) fmOpenReceive() {
	if app.fmRecvOpen {
		app.fmCloseReceive()
		return
	}
	app.fmActionOpen = false
	app.fmConfirmDelete = false

	recvDir := app.fmDir
	if recvDir == "" {
		recvDir = files.GetReceiveDir()
	}
	rs, err := files.StartReceiveServer(recvDir, func(name string, size int64) {
		if app.win != nil {
			app.win.Update(func() {
				entry := fmt.Sprintf("%s  (%s)", name, files.FormatSize(size))
				app.fmRecvRecent = append([]string{entry}, app.fmRecvRecent...)
				if len(app.fmRecvRecent) > 4 {
					app.fmRecvRecent = app.fmRecvRecent[:4]
				}
				app.statusMsg = fmt.Sprintf("已接收「%s」至当前目录", name)
				mygo.Haptics.Success()
			})
		}
	})
	if err != nil {
		app.statusMsg = fmt.Sprintf("开启局域网接收失败: %v", err)
		return
	}

	bm, _ := ui.DecodeBitmap(rs.QRPng)
	app.fmRecvServer = rs
	app.fmRecvQR = bm
	app.fmRecvURL = rs.URL
	app.fmRecvDir = rs.Dir
	app.fmRecvRecent = nil
	app.fmRecvOpen = true
	app.statusMsg = "局域网接收已开启：在 Windows 浏览器输入屏幕网址即可拖拽上传"
	mygo.Haptics.Selection()
}

func (app *AppState) fmCloseReceive() {
	receivedAny := len(app.fmRecvRecent) > 0
	recvDir := app.fmRecvDir
	if app.fmRecvServer != nil {
		app.fmRecvServer.Close()
		app.fmRecvServer = nil
	}
	app.fmRecvQR = nil
	app.fmRecvURL = ""
	app.fmRecvOpen = false

	// 如果刚收到新文件，返回时自动定位到 ~/Downloads 方便直接解压或移动
	if receivedAny && recvDir != "" {
		app.fmOpenDir(recvDir)
		app.fmPanel = 1
	}
}
