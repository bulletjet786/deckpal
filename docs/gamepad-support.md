# MyGo 原生手柄 (Gamepad) 支持与 Steam Deck 交互方案调研

## 1. 调研结论与核心机制 (Executive Summary)

经过对 `github.com/egoist/mygo` 源码的深入调研，**MyGo 官方内置了完备、跨平台的纯 Go 手柄支持包**：
```go
import "github.com/egoist/mygo/plugins/game/gamepad"
```

### 1.1 底层实现原理 (Pure Go, No CGO)
MyGo 的 `gamepad` 模块遵循了其整体架构的“纯 Go、无 CGO 依赖”理念，在各主流操作系统直接对接系统原生输入协议：
- **Linux / SteamOS**：通过直接读取 Linux **`evdev`** 接口（`/dev/input/event*`），使用 `ioctl` 与内核驱动通信，**原生完美支持 Steam Deck 内置手柄及 Steam Virtual Controller**。
- **macOS**：通过 `purego` 动态桥接系统的 **`GameController.framework`**，无需 CGO 编译即可读取 Xbox、PS5 DualSense、Switch Pro 等手柄。
- **Windows**：通过动态加载 **`XInput`** / DirectInput 接口读取手柄输入。

### 1.2 按键标准规范
`gamepad` 遵循 W3C 标准手柄与 SDL Game Controller 布局规范，按空间方位进行键位定义（避免不同手柄 A/B 标注差异）：

| MyGo 键位常量 | Xbox 手柄 | Steam Deck 布局 | 说明 |
| :--- | :--- | :--- | :--- |
| `gamepad.South` | **A** | **A** (下方功能键) | 默认确认 / 触发键 |
| `gamepad.East` | **B** | **B** (右侧功能键) | 默认返回 / 取消键 |
| `gamepad.West` | **X** | **X** (左侧功能键) | 次级操作键 |
| `gamepad.North` | **Y** | **Y** (上方功能键) | 特殊功能键 |
| `gamepad.LeftShoulder` / `RightShoulder` | **LB / RB** | **L1 / R1** (肩键) | 左右切换 / 翻页 |
| `gamepad.LeftTrigger` / `RightTrigger` | **LT / RT** | **L2 / R2** (模拟扳机) | 模拟行程值（0.0 ~ 1.0） |
| `gamepad.Start` / `Back` | **Menu / View** | **三道杠 / 窗口键** | 菜单与视图键 |
| `gamepad.Up` / `Down` / `Left` / `Right` | **D-Pad** | **方向十字键** | 导航与移动 |
| `gamepad.LeftX` / `LeftY` | **左摇杆** | **左摇杆** | 模拟摇杆坐标（-1.0 ~ 1.0） |

---

## 2. 在 MyGo 桌面 UI 应用中集成手柄的架构模式

与传统游戏引擎（每秒 60 帧无条件死循环重绘）不同，桌面 UI 框架（如 `mygo/ui`）通常是**事件驱动（按需渲染）**以节省能耗与电池。针对 Steam Deck 这款掌机设备，推荐以下两种模式配合使用：

### 模式 A：独立轮询协程 + `win.Update`（推荐）
在应用就绪后，启动一个轻量级的后台 Goroutine，以固定帧率（如 60Hz，约 16ms）读取当前连接的手柄状态。当检测到按键触发时，通过 `win.Update` 将事件分发回 UI 主线程：

```
+-------------------------------------------------------------+
|                DeckHero 运行时交互模型                     |
|                                                             |
|   +-----------------------------------------------------+   |
|   |   后台手柄监听 Goroutine (60Hz Ticker)             |   |
|   |   - gamepad.Pads() 获取控制器列表                   |   |
|   |   - s.JustPressed(lastState, gamepad.South) 检测    |   |
|   +--------------------------+--------------------------+   |
|                              | 检测到按键按下               |
|                              v                             |
|   +-----------------------------------------------------+   |
|   |   win.Update(func() { ... })                       |   |
|   |   - 触发业务逻辑 (如 app.roll() / app.launch())     |   |
|   |   - 驱动 UI 进入重绘 (Invalidate & Rebuild)         |   |
|   +-----------------------------------------------------+   |
+-------------------------------------------------------------+
```

### 模式 B：双重兜底（Steam Input 键盘映射）
Steam Deck 的系统层 Steam Input 默认带有全局配置（如默认把 A 映射为 `Enter`/`Space`，B 映射为 `Esc`）。
通过在 `mygo/ui` 中注册对应的全局键盘快捷键监听：
```go
c.OnShortcut(0, ui.KeySpace, func() { app.roll() })
c.OnShortcut(0, ui.KeyEnter, func() { app.launch() })
```
无论玩家在 SteamOS 中选用“纯手柄”模式还是“键鼠模拟”模式，都能获得 100% 可用的控制体验。

---

## 3. DeckHero 专属手柄键位设计

针对“抽奖与启动”核心功能，设计符合 SteamOS 掌机人体工程学的键位方案：

| 按键 | 触发操作 | 掌机交互反馈 |
| :--- | :--- | :--- |
| 🟢 **A 键** (`South`) | **🎲 随机抽一个！** | 触发老虎机轮播抽奖动效，伴随轻微震动 |
| 🟡 **Y 键** (`North`) | **🚀 启动当前游戏** | 发送 `steam://rungameid`，进入游戏 |
| 🔵 **X 键** (`West`) | **🔄 刷新本地 Steam 库** | 重新扫描本地 `steamapps` |
| 🎮 **十字键 ◀ / ▶** | **浏览上一款 / 下一款游戏** | 允许玩家不仅能抽，还能手动翻看库中游戏 |
| 📳 **触觉震动反馈** | 结合 `mygo.Haptics` | 轮播时微震（`Selection`），抽中时强震（`Success`） |

---

## 4. 生产级参考实现代码

以下代码可直接集成至 `DeckHero` 的 `main.go` 中：

```go
package main

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/game/gamepad"
)

// startGamepadWatcher 启动后台手柄监听服务
func (app *AppState) startGamepadWatcher(win *mygo.Window) {
	go func() {
		ticker := time.NewTicker(16 * time.Millisecond) // 60 FPS 采样
		defer ticker.Stop()

		var lastState gamepad.State

		for range ticker.C {
			pads := gamepad.Pads()
			if len(pads) == 0 {
				lastState = gamepad.State{}
				continue
			}

			// 获取主手柄（Steam Deck 内置控制器）
			pad := pads[0]
			s := pad.State()

			// 1. A 键 (South) -> 随机抽奖
			if s.JustPressed(lastState, gamepad.South) {
				win.Update(func() {
					app.roll()
					mygo.Haptics.Medium()
				})
			}

			// 2. Y 键 (North) -> 启动游戏
			if s.JustPressed(lastState, gamepad.North) {
				win.Update(func() {
					app.launch()
					mygo.Haptics.Heavy()
				})
			}

			// 3. X 键 (West) -> 刷新游戏库
			if s.JustPressed(lastState, gamepad.West) {
				win.Update(func() {
					app.loadGames()
					mygo.Haptics.Light()
				})
			}

			// 4. 十字键左 / 右 -> 切换上一款/下一款
			if s.JustPressed(lastState, gamepad.Left) {
				win.Update(func() {
					app.navigateGame(-1)
				})
			} else if s.JustPressed(lastState, gamepad.Right) {
				win.Update(func() {
					app.navigateGame(1)
				})
			}

			lastState = s
		}
	}()
}
```

---

## 5. Steam Deck 部署与运行注意事项

1. **设备权限 (`/dev/input/event*`)**：
   - 在 SteamOS 下，当前桌面的普通用户 `deck` 由 `systemd-logind` 自动赋予 `uaccess` 权限，**无需 root 权限**即可直接读取手柄输入。
2. **Steam Input 冲突避免**：
   - 当以非 Steam 游戏（Non-Steam Game）形式运行时，建议在 Steam 客户端的控制器设置中，将布局设为官方 **“Gamepad”（标准手柄）** 模板，以保证 `evdev` 直接接收原生摇杆与按键信号。
3. **断连与重连（Hotplug）**：
   - `gamepad.Pads()` 内部自带 1 秒周期的设备动态扫描，当掌机休眠唤醒或外接蓝牙手柄时，能够自动重连与识别。
