# DeckHero · 自动更新设计方案（基于 `mygo.Updater`）

> 状态：规划已归档，待正式发布源就绪后实施。

## 1. 核心机制（`mygo.Updater`）
DeckHero 基于 `mygo` 原生内置的 Sparkle 级自动更新引擎，具备以下特性：
1. **Ed25519 签名校验**：
   - 使用 `mygo keygen` 生成公私钥对；公钥写入 `mygo.json` 编译进二进制，私钥仅保留在本地/CI 用于发布签名。
2. **bsdiff 二进制增量更新**：
   - 由于 `deckhero-linux` 完整包约 43 MB（内嵌 `mihomo.gz` 与 `webui.tgz`），使用 `go tool mygo build` 构建时自动与最近 3 个历史版本生成 `.delta` 补丁，日常代码更新补丁仅 **1~2 MB**，Steam Deck 秒级更新；补丁校验失败自动回退完整包。
3. **用户目录免 root 热替换**：
   - DeckHero 安装于用户可写目录 `~/.local/share/deckhero/`，`mygo.Updater` 可原地替换自身并调用 `mygo.App.Relaunch()` 重启生效，且不破坏已配置的系统级 `deckhero-clash.service` 与 Polkit 规则。

## 2. 已就绪的分发源（Cloudflare R2）

- **Bucket**：`deckhero`（区域 `APAC`，`Standard`）
- **自定义域名**：`https://deckhero.gamedev.tools`（已绑 Cloudflare CDN + 自动 HTTPS）
- **目录规范**：
  - `https://deckhero.gamedev.tools/releases/latest.json`（更新清单，短缓存 `max-age=300`）
  - `https://deckhero.gamedev.tools/releases/latest/deckhero-linux`（最新稳定版直链，供 `DeckHeroInstaller.desktop` 使用）
  - `https://deckhero.gamedev.tools/releases/v0.1.0/deckhero-linux`（按版本号归档，永久缓存 `max-age=31536000, immutable`）

| 方案 | 是否需 ICP 备案 | 免费额度 | 国内直连 | 备注 |
| :--- | :---: | :--- | :---: | :--- |
| **Cloudflare R2 + 自定义域名（已启用）** | **免备案** | 10 GB 存储 + **无限免费流出流量** + 1000 万次读取/月 | ✅ 免 VPN 直连（1~5 MB/s） | 已绑定 `deckhero.gamedev.tools`；原生支持 `mygo build -upload` |
| **多吉云 / 又拍云联盟** | 需已备案域名 | 15~20 GB/月国内 HTTPS CDN 流量 | ✅ 国内全网满速 | 配合 ~1.5 MB 增量补丁，每月可支撑 10,000+ 次更新 |
| **七牛云** | 需已备案域名 | 10 GB 存储 + 10 GB HTTP 流量 | ✅ | 注意测试域名 30 天失效，且 HTTPS 流量通常另计费 |

## 3. 未来接入计划
1. 新增 `mygo.json` 配置版本号、`updates.publicKey`、`updates.url`（`https://deckhero.gamedev.tools/releases/latest.json`）及 `updates.s3`（Cloudflare R2 `deckhero` 桶）；
2. 在「设置」页增加整行列表项「检查更新」，调用 `mygo.Updater.Check(ctx)` 与 `up.Install(ctx, progress)` 展示实时进度并支持一键重启更新。
