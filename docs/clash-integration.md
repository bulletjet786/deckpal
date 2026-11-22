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
|                         Steam Deck (SteamOS)                       |
|                                                                    |
|  +------------------------+          +--------------------------+  |
|  |   DeckHero (MyGo UI)   |          |    Steam Gaming Mode     |  |
|  | - 内核下载与更新       |          |    (内置大屏浏览器)      |  |
|  | - 订阅解析与生成       |          +------------+-------------+  |
|  | - systemd 服务注册/控制|                       ^                |
|  | - 状态指示胶囊(可选)   |                       | steam://openurl|
|  +-----------+------------+                       v                |
|              |                    +-----------------------------+  |
|  systemctl   | 控制命令           |  Web 控制台 (Metacubexd)    |  |
|  --user      |                    |  - 节点列表 / 延迟测速      |  |
|              v                    |  - 分流规则 / 模式切换      |  |
|  +------------------------+       +--------------+--------------+  |
|  | systemd --user 守护服务|                      | 静态资源托管    |
|  | (clash.service)        |                      v (127.0.0.1:9090)|
|  +-----------+------------+       +-----------------------------+  |
|              | 托管生命周期       |   Mihomo / Clash 内核       |  |
|              +------------------->|   (TUN 模式接管整机流量)    |  |
|                                   +--------------+--------------+  |
+--------------------------------------------------|-----------------+
                                                   v
                                        跨区游戏服务器 / Steam CDN
```

---

## 3. 详细技术方案 (Detailed Technical Design)

### 3.1 内核选型
选用 **Mihomo (原 Clash.Meta)** 作为底层引擎：
- **纯 Go 编写**，单二进制运行，对 Linux / amd64 平台支持成熟；
- 内置 **TUN 模式** 支持（自带 Fake-IP、Gvisor / System 堆栈），支持接管游戏 UDP 流量；
- 内置静态资源服务器，直接通过 `external-ui` 挂载 WebUI，无需额外起 Nginx 或 Node 服务。

### 3.2 SteamOS 只读文件系统适配与目录规划
SteamOS 采用 A/B 双分区机制与只读文件系统（`steamos-readonly`），根目录（如 `/usr`）在系统升级时会被完全重置。
**解决方案**：所有文件与服务定义均存放在用户主目录 `/home/deck/` 下，不受 OTA 升级影响：

| 资源类别 | 存放路径 | 说明 |
| :--- | :--- | :--- |
| **内核可执行文件** | `~/.local/share/deckhero/bin/mihomo` | 自动下载或随应用附带的 Linux amd64 二进制 |
| **WebUI 静态资源** | `~/.local/share/deckhero/ui/` | 解压后的 Metacubexd 静态网页资源 |
| **配置文件** | `~/.config/clash/config.yaml` | 合并了订阅与 Steam 专用分流规则的最终配置 |
| **systemd 服务配置** | `~/.config/systemd/user/clash.service` | 用户级 systemd 单元定义文件 |

### 3.3 systemd 用户服务（systemd --user）设计
避免使用需要 root 权限的系统级服务，使用用户级服务托管：

#### 服务文件定义：`~/.config/systemd/user/clash.service`
```ini
[Unit]
Description=Mihomo / Clash Daemon for Steam Deck
After=network.target

[Service]
Type=simple
WorkingDirectory=%h/.config/clash
ExecStart=%h/.local/share/deckhero/bin/mihomo -d %h/.config/clash
Restart=on-failure
RestartSec=5s
LimitNOFILE=65536

[Install]
WantedBy=default.target
```

#### DeckHero 控制操作：
- **服务注册与启动**：
  ```bash
  systemctl --user daemon-reload
  systemctl --user enable clash.service
  systemctl --user start clash.service
  ```
- **服务状态检查**：`systemctl --user is-active clash.service`
- **停止服务**：`systemctl --user stop clash.service`

### 3.4 TUN 模式特权网络权限处理
开启 TUN 模式（创建虚拟网卡 `utun` / `meta`）需要 Linux 权限 `CAP_NET_ADMIN` 和 `CAP_NET_BIND_SERVICE`。

**解决策略**：
在 DeckHero 首次初始化配置时，通过一次性赋权命令（可弹出密码提示框或引导用户在终端执行一次）：
```bash
sudo setcap cap_net_admin,cap_net_bind_service+ep ~/.local/share/deckhero/bin/mihomo
```
赋权后，由普通用户运行的 `systemd --user` 启动的 Mihomo 也可自由创建并管理 TUN 网卡，无需每次启动都输入 root 密码。

### 3.5 Web 控制面板 (WebUI) 托管与 Steam OpenURL 集成

#### 3.5.1 服务托管原理（零外部依赖）
Mihomo (Clash.Meta) 内核本身自带极低开销的静态 HTTP 文件服务器，**完全无需额外运行 Nginx、Caddy 或 Node.js**。
只需在内核的 `config.yaml` 中配置两行参数：
```yaml
external-controller: 127.0.0.1:9090
secret: "deckhero"
external-ui: "/home/deck/.local/share/deckhero/ui"
```
Mihomo 启动后，会自动读取该目录下的静态网页，并在本地地址 `http://127.0.0.1:9090/ui` 直接对外提供 Web 访问服务。

#### 3.5.2 WebUI 选型与内嵌分发（仅 ~800 KB）
- **UI 选型**：选用社区专为 Mihomo 优化的现代控制台 **Metacubexd**（或轻量版 **Yacd**）。
  - 具备极佳的响应式宽屏与触控交互适配，非常适合掌机触屏或触控板盲操；
  - 纯前端构建产物仅为单套静态 HTML/JS/CSS，**Gzip 压缩后体积仅约 800 KB ~ 1.2 MB**。
- **与内核一同内嵌释放**：
  WebUI 静态包通过 `//go:embed` 一并打入 `deckhero` 单个二进制中。首次初始化时，瞬间释放解压至持久化目录 `~/.local/share/deckhero/ui/`，耗时小于 0.05 秒。

#### 3.5.3 规避“网络死锁”困局（100% 离线开箱即用）
如果像部分工具那样配置 `external-ui-url` 依赖首次联网拉取 WebUI，会陷入严重的**“先有鸡还是先有蛋”**的悖论：
> 玩家在 Steam Deck 上安装 Clash 本身就是因为受限网络无法访问外网或 GitHub；若连控制面板都要去 GitHub 联网下载，初次配置必然遭遇超时与断流。

因此，**将 800KB 的 WebUI 静态文件随主程序直接内嵌分发**，能够保证在无网络、飞机高铁等严苛场景下，也能实现 **100% 离线可启动、可配置**。

#### 3.5.4 Steam 游戏模式端到端唤起链路
在 DeckHero 界面中点击「🌐 打开 Clash 控制面板」时：
```
[玩家点击 DeckHero 界面上的 "🌐 打开控制面板"]
                  │
                  ▼
[DeckHero 调用指令: steam steam://openurl/http://127.0.0.1:9090/ui]
                  │
                  ▼
[SteamOS 游戏模式弹出内置浏览器覆盖层 (Steam Overlay Browser)]
                  │
                  ▼
[浏览器请求本地 http://127.0.0.1:9090/ui]
                  │
                  ▼
[后台 systemd 托管的 Mihomo 直接返回 ~/.local/share/deckhero/ui/ 里的网页]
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

#### 3.7.2 选定方案：Go `//go:embed` 单二进制自释放机制
采用 Go 原生 `embed.FS` 特性：
1. **单文件分发**：在构建 DeckHero 时，将预压缩的 `mihomo.gz` 与 WebUI 静态文件通过 `//go:embed` 直接内嵌进主二进制中，用户依然只需下载单个 `deckhero` 即可运行；
2. **按需释放到常驻路径**：首次配置服务时，DeckHero 自动在用户目录建立 `~/.local/share/deckhero/bin/mihomo`，流式解压释放并设置 `chmod +x`；
3. **交付 systemd 托管**：`systemd --user` 服务直接指向该持久化路径，彻底解决生命周期与权限问题。

#### 3.7.3 内存占用（RAM）与能耗机理分析
将数十兆内核打包进 Go 二进制是否会导致 DeckHero 内存暴涨？**答案是完全不会：**
- **Linux 虚拟内存按需分页 (Demand Paging)**：
  Go 的 embed 数据存放在可执行文件的 `.rodata`（只读数据段）。Linux 通过 `mmap` 按需调页：**未被主动读取的字节绝不会载入物理内存（RSS）**。
- **幂等性保障（日常使用 0 内存开销）**：
  DeckHero 在后续启动时若检测到 `~/.local/share/deckhero/bin/mihomo` 已存在且版本一致，**根本不会触碰该段数据**，物理内存常驻增加量为 **0 MB**，绝不抢占 3A 游戏的 16GB 统一显存。
- **32KB 极小缓冲区流式解压**：
  初次释放时采用 `gzip.NewReader` 配合 `io.Copy`（32KB 分块流式缓冲），不把大文件载入 Go 堆内存，堆开销仅几十 KB，瞬时完成并自动释放。
- **体积压缩与综合分发包量级**：
  原版 45MB 的 Linux amd64 Mihomo 内核经 Gzip 压缩后仅约 **18MB**，WebUI 静态包压缩后仅约 **800KB**；加上 DeckHero 本身约 15MB，**最终交付的单一二进制文件总体积仅约 34MB**，兼顾便携与开箱即用。

---

## 4. 实施阶段与路线图 (Roadmap)

### 第一阶段：核心功能落地（MVP）
- [ ] **Mihomo 管理器（`pkg/clash`）**：
  - 自动检测与下载对应平台的 Mihomo 预编译内核；
  - 释放 Web 控制台静态资源（Metacubexd）。
- [ ] **systemd 服务配置器**：
  - 生成 `clash.service` 并安装至 `~/.config/systemd/user/`；
  - 提供启动、停止、开机自启开关。
- [ ] **Web 唤起入口**：
  - 在 DeckHero 界面中增加「🌐 打开 Clash 控制面板」按钮，调用 `steam://openurl` 呼起。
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
