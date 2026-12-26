# Deck 搭子（DeckPal）安装与使用指南

> 适用平台：**Steam Deck（SteamOS，Linux amd64）**  
> 特点：单文件纯原生应用、全手柄操控（原生 `evdev`）、用户目录免 root 安装、可选一次授权持久化 SUID Root。

---

## 一、快速安装（任选一种方式）

### 方式 1：桌面模式双击一键安装器（推荐小白）
1. 在 Steam Deck 上按 **STEAM 键 → 电源 → 切换到桌面（Desktop Mode）**。
2. 将仓库中的 [`scripts/DeckPalInstaller.desktop`](../scripts/DeckPalInstaller.desktop) 放到桌面（或下载目录）。
3. 双击运行 **「安装 / 更新 Deck 搭子」**（如弹出安全提示，点击 **继续 / 允许启动**）。
4. 安装器会自动弹窗显示下载进度条，将最新版下载到 `~/.local/share/deckpal/deckpal`，赋权后自动启动。

### 方式 2：Konsole 终端一行命令安装（适合进阶玩家 / SSH）
在桌面模式打开 **Konsole**（或通过 SSH 连上 Steam Deck），直接粘贴执行：

```bash
mkdir -p ~/.local/share/deckpal && \
curl -fL "https://deckpal.gamedev.tools/releases/latest/deckpal-linux" -o ~/.local/share/deckpal/deckpal.new && \
chmod +x ~/.local/share/deckpal/deckpal.new && \
mv ~/.local/share/deckpal/deckpal.new ~/.local/share/deckpal/deckpal && \
~/.local/share/deckpal/deckpal
```

> **注意**：请务必安装在内置 SSD 的 `~/.local/share/deckpal/` 目录下，**不要**移动到外置 SD 卡（SteamOS 的 SD 卡默认带 `nosuid` 挂载参数，会导致 Root 权限助手无法生效）。

---

## 二、首次启动与推荐初始化（都在桌面模式 1 分钟搞定）

启动 **Deck 搭子** 后，软件会自动在 `~/.local/share/applications/deckpal.desktop` 生成快捷方式并释放专属图标 `~/.local/share/deckpal/icon.png`。

建议顺手进入顶部 **「设置」** Tab 完成两项一次性配置：

### 1. 添加到 Steam 游戏模式
- 在「设置」中点击 **「添加到 Steam 游戏模式」**（调用 SteamOS 官方 `steamos-add-to-steam`）。
- 切回 **游戏模式（Gaming Mode）** 后，在 **库 → 非 Steam 游戏** 里即可直接看到 **Deck 搭子** 并用手柄启动。

### 2. Root 权限管理（可选，仅在使用高级系统功能时需要）
- 在「设置」中点击 **「Root 权限管理 → 一键授权」**，在系统弹窗中输入一次你的 `deck` 用户密码。
- *(如果从未设置过系统密码：先在桌面模式「系统设置 → 用户」中为 `deck` 设置密码，或在终端运行 `passwd`。)*
- **原理解释**：
  - 仅对 `~/.local/share/deckpal/bin/deckpal-rootctl` 设置 `chown root:root && chmod 4755`（白名单受限指令，不开放任意命令执行）；
  - 因为位于 `/home` 分区，**SteamOS 系统 OTA 升级不会失效**；
  - 后续在 **游戏模式** 中全部免密执行，且 Deck 搭子自身升级时会自动通过 **Ed25519 签名校验** 接力续权，无需再次切回桌面输密码。

---

## 三、核心功能速览

### 1. 文件管理（默认首页）
- **左侧快捷位置**：主目录、下载、桌面、Steam 游戏目录、自动识别外置 SD 卡，以及你手动固定的常用文件夹。
- **常用操作**：
  - `A`：进入目录 / 打开文件操作栏（复制、移动、解压 `.zip`/`.tar.gz`/`.7z`、将 `.exe` 一键添加到 Steam 非 Steam 游戏、删除）
  - `B`：返回上级目录 / 取消操作
  - `X`：呼出当前项操作菜单
  - `Y`：粘贴剪贴板文件（支持 SSD ⇄ SD 卡跨盘移动）
  - `Start`：开启 **局域网传文件**（手机/电脑浏览器访问屏幕显示 IP 即可拖拽上传，直接保存到 `~/Downloads`）

### 2. 开发者选项与网络加速（默认隐藏）
- 进入 **「设置」** → 连续点击 **「版本号」13 次** 解锁「开发者选项」；
- 开启 **「显示网络加速界面」** 后，顶部导航栏即出现 **「网络加速」** Tab（关闭开关仅隐藏界面，不影响后台已运行的加速服务）；
- 支持一键启停系统级 `deckpal-clash.service`、开机自启、本地 Web 控制面板，以及手机扫码推送订阅链接。

---

## 四、为 Steam 游戏模式换上专属全套封面（可选）

仓库 [`assets/steam/`](../assets/steam/) 已提供按 Steam 官方像素规格裁切好的 4 件套素材：

| 文件 | 尺寸 | Steam 槽位 |
| :--- | :---: | :--- |
| `icon_512x512.png` | `512 × 512` | 列表图标 / 桌面快捷方式（已自动内置） |
| `capsule_600x900.png` | `600 × 900` | 游戏库竖版主封面 |
| `wide_920x430.png` | `920 × 430` | 主页「最近玩过」宽版大卡 |
| `hero_1920x620.png` | `1920 × 620` | 详情页顶部无字横幅 |

在桌面模式 Steam 客户端中，右键 **Deck 搭子 → 管理 → 设置自定义艺术作品 / 自定义背景**（或使用 Decky SteamGridDB 插件）导入即可。

---

## 五、更新与彻底卸载

### 日常更新
- 再次双击桌面上的 **「安装 / 更新 Deck 搭子」**，或重新运行「方式 2」的一行终端命令即可原子替换升级；
- 升级后不会丢失配置，且已授权的 `deckpal-rootctl` 会自动验签继承 Root 权限。

### 零残留卸载
- 进入 **「设置」** 滑动到最底部 **「危险区 → 卸载 Deck 搭子」**，按两次确认即可彻底移除：
  - 程序本体与内嵌组件（`~/.local/share/deckpal`）
  - 全部应用配置与偏好（`~/.config/deckpal`）
  - 桌面快捷方式（`~/.local/share/applications/deckpal.desktop`）
  - 系统级加速服务（`/etc/systemd/system/deckpal-clash.service`，已授权 `deckpal-rootctl` 时在游戏模式也可直接免密清理）
- 最后如已在 Steam 库中添加过快捷方式，在 Steam 库里右键「管理 → 移除非 Steam 游戏」即可。
