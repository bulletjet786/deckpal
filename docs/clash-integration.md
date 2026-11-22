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

### 3.5 Web 控制面板与 Steam OpenURL 集成
1. **内核托管 WebUI**：
   在 `config.yaml` 中配置：
   ```yaml
   external-controller: 127.0.0.1:9090
   secret: "deckhero"
   external-ui: "/home/deck/.local/share/deckhero/ui"
   ```
2. **Steam 游戏模式唤起**：
   在 DeckHero 界面中点击「打开 Clash 控制面板」，调用：
   ```bash
   steam steam://openurl/http://127.0.0.1:9090/ui
   ```
   - SteamOS 游戏模式会无缝呼出内置大屏浏览器覆盖层（Steam Overlay Browser）；
   - 用户可使用触控屏或右触控板直观进行节点测速、切换节点、查看分流规则；
   - 点击 Steam 键即可随时在游戏、控制面板与 DeckHero 之间快速切换。

### 3.6 针对 SteamOS 的分流规则预设
在生成的配置文件中，预设优化规则模板：
- **Steam CDN 直连分流**：保证游戏大体积下载走国内高速 CDN，不跑节点流量；
- **Steam 社区与商店分流**：走代理节点，解决图片和个人页面红信、打不开问题；
- **联机游戏直连/加速**：针对特定联机游戏服务器进行低延迟路由。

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
