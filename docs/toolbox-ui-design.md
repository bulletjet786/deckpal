# DeckHero · Steam Deck 掌机全能工具箱 UI/UX 设计方案

## 1. 设计概述 (Overview)

### 1.1 定位与诉求
DeckHero 致力于成为 Steam Deck 掌机上的“瑞士军刀”式系统级增强工具箱，填补 SteamOS 游戏模式（Gaming Mode）下的功能断层。
核心交互原则：
- **Console-First（主机/手柄优先）**：以 L1/R1 页面大循环、十字键焦点聚焦、A 确定、B 返回为主轴。
- **1280×800 16:10 适配**：保证 30~40cm 手持视距下的高可读性，大触控热区（最低 48px），避免密集小字。
- **SteamOS 视觉协同**：遵循暗黑沉浸风格（炭灰底色 `#10141D` / `#1B212C`，辅以 Steam 蓝 `#1A9FFF` 或活力紫 `#8B5CF6` 焦点环）。

---

## 2. 界面总览与栅格骨架 (Layout Architecture)

```
+----------------------------------------------------------------------------------------------------+
|  🎮 DeckHero 工具箱                    [L1] 切换标签 | 切换标签 [R1]             🔋 85%  📶  22:30 |
+------------------------+---------------------------------------------------------------------------+
| 侧边导航栏 (Sidebar)    | 主舞台工作区 (Main Content Stage - 1280x800 适配)                         |
| 宽度: 220px            | 宽度: 自适应 (~1020px)                                                    |
|                        |                                                                           |
| 🎲 游戏抽选 (Roulette)  |  +---------------------------------------------------------------------+  |
| 🌐 Clash 加速 (Clash)  |  | 顶部状态区 / 标题胶囊                                               |  |
| 🤖 Gemma4 本地大模型   |  +---------------------------------------------------------------------+  |
| 📁 存档与文件 (Files)  |  |                                                                     |  |
| 🔗 掌机网址导航 (Web)  |  | 核心功能卡片区（Grid 或 Flex 布局）                                  |  |
| ⚙️ 实用小工具 (Tools)  |  |                                                                     |  |
|                        |  +---------------------------------------------------------------------+  |
|                        |  | 底部核心操作按钮组（支持手柄快捷键映射）                             |  |
+------------------------+---------------------------------------------------------------------------+
| [L1/R1] 切换页面   [A] 确定   [Y] 快捷启动   [X] 刷新/次级操作   [B] 返回/退出                     |
+----------------------------------------------------------------------------------------------------+
```

---

## 3. 分模块界面设计规范 (Screen-by-Screen Specifications)

### 3.1 🎲 游戏抽选模块 (Game Roulette)
- **目标**：解决选择困难症，增加启动游戏趣味性与掌机仪式感。
- **界面结构**：
  - **居中舞台**：展示当前抽中游戏的 600×900 比例封面卡片（圆角 12px，外描边高亮）；
  - **游戏信息**：游戏标题（28px Bold）、AppID、本地安装路径；
  - **双主按钮**：
    - `[🎲 随机抽一个 (A)]`：启动老虎机式轮播减速动画，伴随震动；
    - `[🚀 启动游戏 (Y)]`：调用 `steam://rungameid/<appid>` 唤醒 Steam；
  - **手柄映射**：`A` 抽奖，`Y` 启动，`◀ / ▶` 手动翻页，`X` 刷新 Steam 游戏库。

---

### 3.2 🌐 Clash 网络加速模块 (Clash & Mihomo Manager)
- **目标**：解决 Steam 商店/社区加载慢、创意工坊打不开、跨区联机高延迟。
- **界面结构**：
  - **服务状态仪表盘（Card 1）**：
    - 状态指示：`🟢 正在加速中` / `⚪ 已停止`；
    - 模式徽章：`规则分流` / `TUN 模式已启用`；
    - 当前活动节点：`🇭🇰 香港 BGP 01`，实时延迟：`42ms`（绿色低延迟标签）；
  - **快捷操作按钮组（Card 2）**：
    - `[ 一键开启 / 停止加速 ]`
    - `[ 🌐 打开 Web 控制面板 ]`：通过 `steam://openurl/http://127.0.0.1:9090/ui` 呼起 Steam 内置浏览器覆盖层；
    - `[ 🔄 更新订阅 ]` / `[ 设为开机自启 (systemd) ]`；
  - **TUN 模式开关**：提供极简开关，一键接管掌机整机游戏流量。

---

### 3.3 🤖 Gemma4 本地大模型助手模块 (Local AI Companion)
- **目标**：利用 Steam Deck APU 离线运行轻量级 Gemma 4 模型，充当不离屏的游戏随身攻略机与节能智囊。
- **界面结构**：
  - **模型状态栏**：显示当前引擎状态（如 `Ollama / llama.cpp 后台运行中 · 内存占用 2.8GB`）；
  - **预设情景快捷卡片（一键提问）**：
    - 💡 **“当前抽中游戏卡关求助”**（自动读取当前游戏名生成 Prompt）；
    - 🔋 **“掌机最佳能耗与画质设置”**（询问该游戏的锁帧/TDP 优化建议）；
    - 🎯 **“类似好评游戏推荐”**；
  - **对话主窗口**：支持手柄选中快捷问题一键提问，或触屏软键盘自由对话。

---

### 3.4 📁 掌机文件与存档模块 (Storage & Saves Manager)
- **目标**：消除在游戏模式下找游戏存档、Proton 容器目录、截图和安装 Mod 的巨大痛苦。
- **界面结构**：
  - **四合一快捷目录卡片（Grid 2×2）**：
    1. 📸 **游戏截图相册**：一键直达 `~/Pictures/Screenshots`；
    2. 💾 **Proton 游戏存档**：自动关联已安装游戏列表，直接打开目标游戏的 `compatdata/<appid>/pfx/drive_c/` 存档目录；
    3. 💽 **MicroSD 卡根目录**：直达外部扩展存储卡；
    4. 📦 **Mod / 汉化补丁暂存区**；
  - **清理工具卡片（存储神器）**：
    - 🧹 **着色器缓存清理（Shader Cache Cleaner）**：自动排查已卸载游戏的残留着色器文件，一键释放 5~20GB 存储空间。

---

### 3.5 🔗 掌机网址导航模块 (Web Quick Hub via Steam OpenURL)
- **目标**：在无需手动输入长网址的前提下，一键调用 Steam 浏览器查攻略、看评测。
- **界面结构（卡片网格）**：
  - 🟢 **ProtonDB**：掌机必查，看绿标/金标兼容性评价与最优 Launch Options 参数；
  - ⏱️ **HowLongToBeat**：查主线与白金通关所需时长；
  - 📊 **SteamDB**：查史低价格与全球在线人数；
  - 📖 **游戏攻略维基 / 小黑盒**；
  - 📺 **Bilibili / YouTube 视频解说**；
  - 点击任一卡片，立即通过 `steam://openurl` 呼起全屏大屏浏览器，按 Steam 键即可随时在游戏与网页间切回。

---

### 3.6 ⚙️ 实用小工具模块 (Bonus Toolbox)
- 🎮 **手柄与摇杆死区测试器**：直观检测摇杆是否有漂移、扳机键行程是否平顺；
- 🔋 **电池与能耗健康度**：展示电池当前设计容量与损耗率；
- 🧹 **系统缓存维护**：Flatpak / pacman 临时文件清理。

---

## 4. 全局手柄导航机制 (Gamepad Navigation Spec)

| 按键类别 | 按键操作 | 响应动作 |
| :--- | :--- | :--- |
| **页面大循环** | **L1 (LB) / R1 (RB)** | 在 6 个主模块之间瞬时切换（左切 / 右切） |
| **舞台聚焦** | **十字键 (D-Pad) / 左摇杆** | 在当前舞台内的卡片与按钮之间移动高亮焦点 |
| **确认/触发** | **A 键 (South)** | 点击当前聚焦的按钮 / 抽奖 |
| **启动/快捷** | **Y 键 (North)** | 专属快捷键：无论当前在哪个页面，快速启动当前游戏 |
| **刷新/次级** | **X 键 (West)** | 刷新当前列表（如刷新游戏库、刷新 Clash 延迟测速） |
| **返回/退出** | **B 键 (East)** | 关闭弹窗 / 返回上一级焦点 |

---

## 5. Google Stitch 原型生成提示词 (Prompts for Stitch)

若需要在 **Google Stitch** 中生成这套高保真视觉原型，可使用以下定制 Prompt：

```text
Design a modern, sleek handheld gaming console toolbox app tailored for the Steam Deck (16:10 aspect ratio, 1280x800 resolution, touch and controller friendly).

Visual Theme:
- Dark theme inspired by SteamOS / Cyberpunk gaming UI.
- Background: deep charcoal gray (#10141D) with elevated surface cards (#1B212C).
- Accent Colors: Steam electric blue (#1A9FFF) and neon violet (#8B5CF6) for focus states and primary actions.
- Typography: Bold, high-contrast, clean modern sans-serif.

Layout Architecture:
1. Left Navigation Sidebar (220px): Vertical navigation menu with glowing active indicator pills:
   - 🎲 Game Roulette
   - 🌐 Clash Accelerator
   - 🤖 Gemma4 AI Assistant
   - 📁 Storage & Saves
   - 🔗 Web Quick Hub
   - ⚙️ Toolbox

2. Main Content Stage: Card-based dashboard with rounded corners (12px), subtle borders (#2A3140), and spacious tap targets (min 48px height).

3. Bottom Controller Hints Bar: Fixed footer displaying gaming controller glyphs:
   "[L1/R1] Switch Tab | [A] Confirm | [Y] Launch | [X] Refresh | [B] Back"
```
