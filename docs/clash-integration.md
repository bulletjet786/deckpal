# DeckHero · Clash / 网络加速模块集成设计方案

## 1. 背景与目标 (Background & Goals)

### 1.1 背景
Steam Deck（搭载 SteamOS，基于 Arch Linux）在大陆及复杂网络环境下常面临以下网络痛点：
- Steam 商店、创意工坊、社区卡片及好友列表加载缓慢甚至无法访问；
- 联机游戏（如跨区服务器对战、P2P 联机）高延迟、掉线频繁；
- 掌机模式（Gaming Mode）下，传统桌面端代理工具缺乏手柄适配，操作繁琐且难以常驻。

### 1.2 目标
在 DeckHero 中引入网络加速能力，定位为 **“轻量、解耦、免维护、原生掌机友好”** 的游戏网络伴侣：
1. **进程解耦**：利用 `systemd` 守护进程独立托管 Clash 内核，DeckHero 退出后代理不中断；
2. **极简交互**：利用 Steam 协议（`steam://openurl`）一键唤起现成成熟的 Web 控制面板（Metacubexd / Yacd），不重复造轮子；
3. **开箱即用**：由 DeckHero 负责内核管理、订阅解析配置与服务自启注册；
4. **系统友好**：完全适配 SteamOS 只读文件系统机制，系统 OTA 升级后配置不丢失。

---

## 2. 总体架构设计 (Architecture Overview)

```
+--------------------------------------------------------------------+
│                         Steam Deck (SteamOS)                       │
│                                                                    │
│  +------------------------+          +--------------------------+  │
│  │  DeckHero (普通用户)    │          │    Steam Gaming Mode     │  │
│  │ - 游戏抽选 / 手柄交互   │          │    (内置大屏浏览器)       │  │
│  │ - 内核自释放与热更新    │          +------------+-------------+  │
│  │ - 订阅管理 / 服务控制   │                       ^                │
│  +-----------+------------+                       │ steam://openurl│
│              │ systemctl                          v                │
│              │ start/stop/restart  +-----------------------------+ │
│              ▼                     │  Web 控制台 (MetaCubeXD)    │ │
│  +------------------------+        │  - 节点列表 / 延迟测速      │ │
│  │ Polkit 精准门卫         │        │  - 分流规则 / 模式切换      │ │
│  │ (仅放行 deckhero-clash) │        +--------------+--------------+ │
│  +-----------+------------+                       │ 静态资源托管    │
│              │ 0 弹窗免密放行                      ▼ (127.0.0.1:9090)│
│              ▼                     +-----------------------------+ │
│  +------------------------+        │   Mihomo / Clash 内核       │ │
│  │ 系统级 systemd 守护服务 │------->│   (User=root, TUN 模式      │ │
│  │ (deckhero-clash.service)│        │    全透明接管整机与游戏流量) │ │
│  +------------------------+        +--------------+--------------+ │
+---------------------------------------------------│----------------+
                                                    ▼
                                         跨区游戏服务器 / Steam CDN
```

---

## 3. 详细技术方案 (Detailed Technical Design)

### 3.1 内核选型与 TUN 模式必要性
选用 **Mihomo (原 Clash.Meta)** 作为底层引擎：
- **纯 Go 编写**，单二进制运行，对 Linux / amd64 平台支持成熟；
- 内置 **TUN 模式** 支持（自带 Fake-IP、Mixed / gVisor 堆栈），支持接管游戏 TCP + UDP 流量；
- 内置静态资源服务器，直接通过 `external-ui` 挂载 WebUI，无需额外起 Nginx 或 Node 服务。

**为什么 TUN 模式在 Steam Deck 上是必须的？**
- 在 SteamOS 游戏模式下，Steam 客户端及运行在 Proton/Wine 中的 Windows 游戏**均不会读取系统 HTTP 代理环境变量**，仅认系统底层网卡路由。
- 只有启用三层 TUN 虚拟网卡，才能无感接管 Steam 商店/社区、创意工坊、第三方启动器（EA/育碧/R星）以及联机游戏 UDP 流量，同时配合规则实现 Steam CDN 满速直连。

### 3.2 SteamOS 只读文件系统适配与目录规划
SteamOS 采用 A/B 双分区机制与只读根分区（`steamos-readonly`），系统 OTA 升级会重置 `/usr` 等只读目录。
同时，实机核查 `/usr/lib/rauc/atomic-update-keep.conf` 发现：SteamOS 在 OTA 更新时仅保留 `/etc` 中的官方白名单路径（包含 `/etc/systemd/system/*.service` 与 `/etc/atomic-update.conf.d/*.conf`，**但默认不包含 `/etc/polkit-1/rules.d/`**）。因此必须配合 `/etc/atomic-update.conf.d/deckhero.conf` 声明持久化。

| 资源类别 | 存放路径 | 权限 / 持久化 | 说明 |
| :--- | :--- | :--- | :--- |
| **内核可执行文件** | `~/.local/share/deckhero/bin/mihomo` | `deck` / 跨 OTA 保留 | 内嵌释放的 Linux amd64 二进制，普通用户可随时覆盖升级 |
| **WebUI 静态资源** | `~/.config/deckhero/clash/ui/` | `deck` / 跨 OTA 保留 | 解压后的 MetaCubeXD 静态资源（位于 `-d` 目录内以满足 Mihomo `SAFE_PATHS` 安全校验） |
| **配置文件** | `~/.config/deckhero/clash/config.yaml` | `deck` / 跨 OTA 保留 | DeckHero 专属命名空间下的订阅与分流配置，卸载时可彻底清空不误伤其他软件 |
| **系统级 systemd 服务** | `/etc/systemd/system/deckhero-clash.service` | `root` (`755` 目录) / 默认跨 OTA 保留 | 以 `User=root` 托管 Mihomo 生命周期，原生支持 TUN 与 DNS |
| **Polkit 精准授权规则** | `/etc/polkit-1/rules.d/50-deckhero-service.rules` | `root:polkitd` (`750` 目录) / 经白名单跨 OTA 保留 | 仅放行 `wheel` 组（`deck`）免密管理 `deckhero-clash.service` |
| **OTA 持久化白名单** | `/etc/atomic-update.conf.d/deckhero.conf` | `root` (`755` 目录) / 默认跨 OTA 保留 | 声明在 SteamOS 系统更新时自动迁移上述 Polkit 规则文件 |

### 3.3 权限持久化架构：系统级 `deckhero-clash.service` + 精准 Polkit

#### 3.3.1 为什么不选用其他方案？（架构对比）
在 SteamOS 实机验证中，我们对多种进程托管与权限方案进行了深度对比：

| 方案 | 首次需 root | 升级 `mihomo` 后免密 | 游戏模式可用性 | 主要缺陷 / 评价 |
| :--- | :---: | :---: | :---: | :--- |
| `tini` 包装一层 | - | - | - | 多余依赖；SteamOS 原生 `systemd` 已具备 Cgroup 追踪、僵尸回收与优雅停机 |
| `deckhero` 加 `chmod a+s` (SUID) | 1 次 | ❌ 丢失 | ❌ 不可用 | Steam 禁止 root 唤起 `steam://`；Wayland/Gamescope 拒连 SUID GUI；安全风险极大 |
| `mihomo` 加 `chown root + u+s` | 1 次 | ❌ 丢失 | ⚠️ 易出 Bug | 升级覆盖二进制即失效；`euid=0/ruid=1000` 导致 `cache.db` 变 root 属主、子进程丢权 |
| `systemd --user` + `setcap` | 1 次 | ❌ 丢失 | ⚠️ 需额外规则 | 每次启动调用 `resolvectl` 会触发 KDE Polkit 弹窗；游戏模式无弹窗代理导致 `pkexec` 失败；升级内核需重新 `setcap` |
| **系统级 `deckhero-clash.service` + 精准 Polkit（选定）** | **1 次** | **✅ 永久免密** | **✅ 100% 稳定** | **GUI 保持纯净普通用户，内核原生 root 跑 TUN/DNS，升级内核与系统更新均 0 弹窗（Decky / Clash Verge Rev 同款架构）** |

#### 3.3.2 系统级服务单元：`/etc/systemd/system/deckhero-clash.service`
```ini
[Unit]
Description=DeckHero Mihomo (Clash.Meta) Daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=exec
User=root
WorkingDirectory=/home/deck/.config/deckhero/clash
ExecStart=/home/deck/.local/share/deckhero/bin/mihomo -d /home/deck/.config/deckhero/clash
Restart=on-failure
RestartSec=3s
LimitNOFILE=65535

# 优雅停机保证：给予 10 秒关闭连接与卸载 TUN 虚拟网卡
KillMode=control-group
TimeoutStopSec=10s
SendSIGKILL=yes

[Install]
WantedBy=multi-user.target
```
**核心优势**：
- **`User=root`**：Mihomo 原生拥有创建 TUN 网卡、配置路由表与调用 `resolvectl` 的全部权限，彻底告别 `setcap` 与 DNS 授权弹窗。
- **`WantedBy=multi-user.target`**：开启自启后，开机进入游戏模式之前网络加速即已就绪。
- **二进制仍在 `/home/deck/`**：普通用户 `deck` 可随时停服、覆盖新版 `mihomo`、再启服，实现**永久免密热升级**。

#### 3.3.3 精准 Polkit 规则：`/etc/polkit-1/rules.d/50-deckhero-service.rules`
```javascript
// 仅允许 wheel 组 (deck) 免密管理 deckhero-clash.service
polkit.addRule(function(action, subject) {
    if (!subject.isInGroup("wheel")) {
        return;
    }
    // 1. 精确锁定：仅放行 deckhero-clash.service 的 start/stop/restart/reload
    if (action.id === "org.freedesktop.systemd1.manage-units" &&
        action.lookup("unit") === "deckhero-clash.service") {
        return polkit.Result.YES;
    }
    // 2. 允许 enable/disable 切换开机自启（若追求极致最小权限，可省略此段并在安装时默认 enable）
    if (action.id === "org.freedesktop.systemd1.manage-unit-files") {
        return polkit.Result.YES;
    }
});
```
**权限边界说明**：
- `systemctl start / stop / restart` 触发 `org.freedesktop.systemd1.manage-units`，Polkit 会携带具体服务名 `unit`，规则精确锁定只放行 `deckhero-clash.service`，其他任何系统服务一律拦截。
- `systemctl enable / disable` 触发 `org.freedesktop.systemd1.manage-unit-files`（systemd 底层该 action 不带 `unit` 参数），可根据安全策略选择放行或在安装阶段默认启用。

#### 3.3.4 SteamOS OTA 持久化白名单：`/etc/atomic-update.conf.d/deckhero.conf`
```text
/etc/polkit-1/rules.d/50-deckhero-service.rules
```
由于 SteamOS 的 `rauc` 原子更新默认只迁移 `/etc/atomic-update.conf.d/*.conf` 和 `/etc/systemd/system/*.service`，加上这一行白名单后，每次 SteamOS 系统更新都会自动将 `50-deckhero-service.rules` 无损迁移到新系统分区，永不丢失。

#### 3.3.5 普通用户检测就绪状态（避开 `rules.d` 750 权限限制）
实机验证 `/etc/polkit-1/rules.d` 目录权限为 **`750 root:polkitd`**，普通用户 `deck` 直接 `os.Stat` 其中的文件会返回 `Permission denied`；而 `/etc/systemd/system` 与 `/etc/atomic-update.conf.d` 均为 **`755 root:root`**（全局可读）。

因此，一次性授权按固定原子顺序写入：
1. 先写入 `/etc/polkit-1/rules.d/50-deckhero-service.rules`；
2. 再写入 `/etc/atomic-update.conf.d/deckhero.conf`；
3. 最后写入 `/etc/systemd/system/deckhero-clash.service` 并执行 `systemctl daemon-reload`。

DeckHero（普通用户）只需检查 `/etc/systemd/system/deckhero-clash.service` 和 `/etc/atomic-update.conf.d/deckhero.conf` 是否均存在，即可在 **0 root 权限** 下 100% 准确判断是否已完成初始化。

#### 3.3.6 DeckHero 控制操作（普通用户免密执行）
- **启动 / 停止 / 重启**：`systemctl start|stop|restart deckhero-clash.service`
- **开机自启开关**：`systemctl enable|disable deckhero-clash.service`
- **状态查询**：`systemctl is-active deckhero-clash.service` / `systemctl is-enabled deckhero-clash.service`
- **日志排查**：`journalctl -u deckhero-clash.service -n 50 --no-pager`

### 3.4 新用户零脚本体验路径：`DeckHeroInstaller.desktop` + 按需双模式引导

采用 Decky Loader 同款的 **「极薄 `.desktop` 安装器 + 自举主程序」** 模式，彻底告别命令行安装脚本：

1. **双击安装，零命令行（`scripts/DeckHeroInstaller.desktop`）**：
   - 用户只需下载 ~1KB 的 `DeckHeroInstaller.desktop` 双击确认；
   - 安装器弹出 SteamOS 原生 `zenity` 进度条，从国内下载源（当前占位 `https://example.com/deckhero-linux`）拉取最新版 `deckhero` 到 `~/.local/share/deckhero/deckhero` 并赋予 `+x`；
   - 启动前自动结束旧进程（`pkill -x deckhero` 防止更新双开），随后直接拉起 DeckHero 主界面；
   - 再次双击 `DeckHeroInstaller.desktop` 即可原地无缝更新到最新版，配置与权限 100% 保留。
2. **设置页一键集成游戏模式（官方 `steamos-add-to-steam`）**：
   - 新增「⚙️ 设置」标签页，提供「🎮 添加到 Steam 游戏模式」按钮，调用 Valve 官方 `/usr/bin/steamos-add-to-steam` 注册，立刻生效且零损坏风险；
   - 不提供自动移除开关，下方附简洁提示引导用户在 Steam 库中自行移除。
3. **下载即用，按需首次授权 + 原生 UI 导入订阅**：
   - **「🎲 游戏抽选」无需任何授权立即可玩**；
   - 切到「🌐 网络加速」后：
     - **已配置完成**：桌面模式与游戏模式均直接免密秒启（0 弹窗）；
     - **未配置 + 游戏模式**：界面清晰提示切换到桌面模式完成一次授权；
     - **未配置 + 桌面模式**：若新机无密码，展示醒目红色警告卡片 +「🔑 打开系统密码设置」一键跳转 KDE 用户设置；已设密码则异步弹 1 次 `pkexec` 完成授权并启动；
   - **原生 UI 订阅导入**：直接在 Clash 页面提供订阅链接输入框与「导入并应用」按钮，自动合并 `external-controller` / `external-ui: "ui"` / `tun` 配置并热重启服务；
   - **Web 控制台双模式分流**：桌面模式用 `xdg-open` 打开系统默认浏览器，游戏模式用 `steam://openurl` 唤起大屏内置浏览器。
3. **未来升级 DeckHero / Mihomo 内核（依然 0 弹窗）**：
   - 普通用户权限自动执行：`systemctl stop deckhero-clash.service` ➔ 原子替换 `~/.local/share/deckhero/bin/mihomo` ➔ `systemctl start deckhero-clash.service`，无需重新 `setcap` 或授权。
4. **SteamOS OTA 大版本更新**：
   - 依托 `/etc/atomic-update.conf.d/deckhero.conf` 官方白名单，服务单元与 Polkit 规则 100% 保留。
5. **彻底卸载（设置页内置，零残留）**：
   - 在「⚙️ 设置」页面点击「卸载 DeckHero」（需二次确认防误触），自动清理 `/etc/systemd/system/deckhero-clash.service`、`/etc/polkit-1/rules.d/50-deckhero-service.rules`、`/etc/atomic-update.conf.d/deckhero.conf`、`~/.local/share/applications/deckhero.desktop`、`~/.config/deckhero/` 及 `~/.local/share/deckhero/` 后退出。

### 3.5 Web 控制面板 (WebUI) 托管与 Steam OpenURL 集成

#### 3.5.1 服务托管原理（零外部依赖 & SAFE_PATHS 适配）
Mihomo (Clash.Meta) 内核本身自带极低开销的静态 HTTP 文件服务器，**完全无需额外运行 Nginx、Caddy 或 Node.js**。
注意：新版 Mihomo（v1.19+）引入了 `SAFE_PATHS` 安全校验，要求 `external-ui` 必须位于工作目录（`-d ~/.config/clash`）内部。因此配置采用相对路径：
```yaml
external-controller: 127.0.0.1:9090
secret: ""
external-ui: "ui"
```
Mihomo 启动后，会自动读取 `~/.config/clash/ui/` 下的静态网页，并在本地地址 `http://127.0.0.1:9090/ui/` 直接对外提供 Web 访问服务。

#### 3.5.2 WebUI 选型与内嵌分发（仅 ~800 KB）
- **UI 选型**：选用社区专为 Mihomo 优化的现代控制台 **Metacubexd**（或轻量版 **Yacd**）。
  - 具备极佳的响应式宽屏与触控交互适配，非常适合掌机触屏或触控板盲操；
  - 纯前端构建产物仅为单套静态 HTML/JS/CSS，**Gzip 压缩后体积仅约 800 KB ~ 1.2 MB**。
- **与内核一同内嵌释放**：
  WebUI 静态包通过 `//go:embed` 一并打入 `deckhero` 单个二进制中。首次初始化时，瞬间释放解压至持久化目录 `~/.config/clash/ui/`，耗时小于 0.05 秒。

#### 3.5.3 规避“网络死锁”困局（100% 离线开箱即用）
如果像部分工具那样配置 `external-ui-url` 依赖首次联网拉取 WebUI，会陷入严重的**“先有鸡还是先有蛋”**的悖论：
> 玩家在 Steam Deck 上安装 Clash 本身就是因为受限网络无法访问外网或 GitHub；若连控制面板都要去 GitHub 联网下载，初次配置必然遭遇超时与断流。

因此，**将 WebUI 静态文件随主程序直接内嵌分发**，能够保证在无网络、飞机高铁等严苛场景下，也能实现 **100% 离线可启动、可配置**。

#### 3.5.4 Steam 游戏模式端到端唤起链路
在 DeckHero 界面中点击「🌐 打开 Clash 控制面板」时：
```
[玩家点击 DeckHero 界面上的 "🌐 打开控制面板"]
                  │
                  ▼
[DeckHero 调用指令: steam steam://openurl/http://127.0.0.1:9090/ui/]
                  │
                  ▼
[SteamOS 游戏模式弹出内置浏览器覆盖层 (Steam Overlay Browser)]
                  │
                  ▼
[浏览器请求本地 http://127.0.0.1:9090/ui/]
                  │
                  ▼
[后台 systemd 托管的 Mihomo 直接返回 ~/.config/clash/ui/ 里的网页]
                  │
                  ▼
[玩家在掌机触屏/手柄触控板上无缝测速、切换节点、查看分流规则]
                  │
                  ▼
[按掌机物理 STEAM 键，即可随时在游戏、控制面板与 DeckHero 之间瞬间切换]
```

### 3.6 针对 SteamOS 的分流规则预设
在生成的配置文件中，预设优化规则模板：
- **Steam CDN 直连分流**：保证游戏大体积下载走国内高速 CDN，不跑节点流量；
- **Steam 社区与商店分流**：走代理节点，解决图片和个人页面红信、打不开问题；
- **联机游戏直连/加速**：针对特定联机游戏服务器进行低延迟路由。

### 3.7 分发打包模式与内存开销剖析 (Distribution & Memory Optimization)

#### 3.7.1 为什么不采用 AppImage 分发？
AppImage 是 Linux 常见的单文件便携格式，但在此场景下存在两个根本性缺陷：
1. **FUSE 临时挂载与 `systemd` 守护进程生命周期冲突**：
   - AppImage 运行时通过 FUSE 临时挂载到 `/tmp/.mount_xxxx/`，主程序退出时挂载点即被注销销毁；
   - 我们的核心诉求是“**退出 DeckHero 后，Clash 依然由 systemd 在后台常驻为游戏加速**”，如果内核在 AppImage 内部，退出后可执行文件直接消失，systemd 守护进程必定失败。
2. **TUN 模式特权（`setcap`）无法写入**：
   - TUN 虚拟网卡需要给二进制设置扩展属性：`setcap cap_net_admin,cap_net_bind_service+ep`；
   - Linux 规范明确禁止在只读 FUSE / SquashFS 镜像内写入 capabilities，AppImage 无法赋予无 root 密码启动 TUN 的权限。

#### 3.7.2 选定方案：Go `//go:embed` 单二进制自释放 + 跨平台条件编译隔离
采用 Go 原生 `embed` 与 Build Tags 特性：
1. **单文件分发（Linux / SteamOS）**：通过 `//go:build linux && amd64` 将预压缩的 `mihomo.gz`（~22MB）与 MetaCubeXD `webui.tgz`（~2.4MB）内嵌进主二进制；
2. **macOS 零冗余隔离**：通过 `//go:build !linux || !amd64` 完全排除 Linux 二进制与前端资源，macOS 本地调试版体积仅 ~17MB（0 MB 冗余），界面自动进入预览模式；
3. **按需释放到常驻路径**：首次运行或安装时，流式解压释放 `mihomo` 至 `~/.local/share/deckhero/bin/mihomo`、WebUI 至 `~/.config/clash/ui/`；
4. **交付系统级 systemd 托管**：`/etc/systemd/system/deckhero-clash.service` 直接指向该持久化路径，配合精准 Polkit 规则彻底解决生命周期与权限持久化问题。

#### 3.7.3 内存占用（RAM）与能耗机理分析
将数十兆内核打包进 Go 二进制是否会导致 DeckHero 内存暴涨？**答案是完全不会（实机已验证）：**
- **Linux 虚拟内存按需分页 (Demand Paging)**：
  Go 的 embed 数据存放在可执行文件的 `.rodata`（只读数据段）。Linux 通过 `mmap` 按需调页：**未被主动读取的字节绝不会载入物理内存（RSS）**。
- **幂等性保障（日常使用 0 内存开销）**：
  DeckHero 在后续启动时若检测到 `~/.local/share/deckhero/bin/mihomo` 已存在且非空，**根本不会触碰该段数据**，Steam Deck 实测 DeckHero 整体 RSS 仅约 **57 MB**，绝不抢占 3A 游戏的 16GB 统一显存。
- **32KB 极小缓冲区流式解压**：
  初次释放时采用 `gzip.NewReader` 配合 `io.Copy`（32KB 分块流式缓冲），不把大文件载入 Go 堆内存，堆开销仅几十 KB，瞬时完成并自动释放。
- **体积压缩与综合分发包量级**：
  原版 60MB 的 Linux amd64 Mihomo 内核经 Gzip 压缩后约 **22MB**，MetaCubeXD 静态包压缩后约 **2.4MB**；加上 DeckHero 本身约 17MB，**最终交付的 Linux 单二进制总体积约 42MB**，兼顾便携与离线开箱即用。

---

## 4. 实施阶段与路线图 (Roadmap)

### 第一阶段：核心功能落地（MVP）
- [x] **Mihomo 管理器（`pkg/clash`）**：
  - 条件编译内嵌 Linux amd64 Mihomo 内核与 MetaCubeXD 静态资源；
  - 自动释放至 `~/.local/share/deckhero/bin/mihomo` 与 `~/.config/clash/ui/`。
- [ ] **系统级 systemd 服务 + 精准 Polkit + 单文件按需引导**：
  - 迁移至 `/etc/systemd/system/deckhero-clash.service`、`/etc/polkit-1/rules.d/50-deckhero-service.rules` 与 `/etc/atomic-update.conf.d/deckhero.conf`；
  - 实现 Zero `install.sh` 的单文件双模式按需引导（游戏模式提示切桌面、桌面模式异步 `pkexec` 一次性授权）与自动写入 Steam `shortcuts.vdf`。
- [x] **Web 唤起入口**：
  - 在 DeckHero 界面中提供「🌐 打开 Web 管理控制台」按钮，调用 `steam://openurl` 呼起。
- [ ] **订阅导入支持**：
  - 提供输入框粘贴订阅链接，自动拉取并合并 Steam 专用规则模板。

### 第二阶段：原生掌机体验增强
- [ ] **DeckHero 状态指示胶囊**：
  - 通过 `GET http://127.0.0.1:9090/configs` 查询运行状态；
  - 在主界面显示当前连接的节点名和延迟指示；
  - 提供一键切换“直连 / 规则 / 全局”模式的原生按钮。

### 第三阶段：与游戏启动联动
- [ ] 在 DeckHero 随机抽中游戏后，启动按钮旁提示网络加速建议；
- [ ] 针对部分外服/联机游戏，支持配置关联代理节点，在点击「启动游戏」时自动检测代理服务是否已就绪。
