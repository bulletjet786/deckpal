---
name: deckpal-release
description: >-
  构建、Ed25519 签名、打包并发布 DeckPal（Deck 搭子）新版本到 Cloudflare R2
  （deckpal.gamedev.tools），同时支持一键安装器下载与应用内 mygo.Updater OTA
  自动更新。当用户要求发布、发版、升级版本号或推送 DeckPal 新版本时激活此技能。
---

# DeckPal（Deck 搭子）发版与 OTA 更新操作手册

每当需要向 Cloudflare R2（`https://deckpal.gamedev.tools/releases/`）发布 **DeckPal（Deck 搭子）** 新版本 `X.Y.Z` 时，严格按以下流程执行。

> **安全红线**：
> - 严禁提交 `.keys/*`，严禁将私钥或 API Token 内容写入仓库文件或日志。
> - 每次上传前必须通过 `cloudflare_cloudflare` MCP 申请 **15 分钟短期有效** 的 R2 写入 Token，上传完成后**立即删除**。
> - 必须**最后上传** `update-linux-amd64.json`，防止客户端在压缩包尚未上传完成时拉取到指向 404 的清单。

---

## 步骤 1：发版前检查

1. 确认目标通道 `CHANNEL`（`stable` 正式版 或 `beta` 测试版）、语义化版本号 `X.Y.Z`（不带前缀 `v`，正式版如 `0.1.1`，测试版如 `0.1.1-beta.1`）以及更新说明（`RELEASE_NOTES`）。
   - `stable` → R2 前缀 `releases/`，清单 `releases/update-linux-amd64.json`（影响官网安装器与所有普通用户）。
   - `beta` → R2 前缀 `releases/beta/`，清单 `releases/beta/update-linux-amd64.json`（仅影响在开发者选项中开启「接收测试版更新」的设备）。
2. 检查目标通道当前线上版本，确保 `X.Y.Z` 严格高于该通道线上版本：
   ```bash
   # stable:
   curl -sS https://deckpal.gamedev.tools/releases/update-linux-amd64.json
   # beta:
   curl -sS https://deckpal.gamedev.tools/releases/beta/update-linux-amd64.json
   ```
3. 构建前校验代码健康度：
   ```bash
   go vet ./pkg/... ./cmd/deckpal-rootctl ./cmd/rootctl-sign
   go test ./...
   ```
4. 确认本机 Ed25519 签名私钥存在（`.keys/rootctl-ed25519.key` 或 `.keys/helper-ed25519.key`）。若缺失，**必须停止并向用户确认**，切勿静默重新生成新密钥——已安装客户端会使用内置公钥校验 OTA 更新包及 `deckpal-rootctl` 自升级签名。

---

## 步骤 2：构建、签名与打包

执行统一构建脚本（`CHANNEL` 默认 `stable`，发测试版传 `CHANNEL=beta`）：

```bash
CHANNEL="stable" VERSION="X.Y.Z" RELEASE_NOTES="本次更新说明" ./scripts/build-linux.sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet -tags embed_rootctl ./...
```

该步骤会生成（设 `OUT_DIR=dist/releases` 对应 `stable`，`OUT_DIR=dist/releases/beta` 对应 `beta`）：
- `deckpal-linux`：Linux `amd64` 成品二进制，已内嵌带签名的 `deckpal-rootctl`（`-tags embed_rootctl`）并注入 `mygo.production=1` 与 `mygo.Updater` 所需 ldflags（`packageVersion`、`packageUpdateFeed`、`packageUpdateKey`）。
- `${OUT_DIR}/vX.Y.Z/deckpal-linux-amd64.tar.gz`：`mygo.Updater` 更新包（内含 `0755` 权限的 `deckpal`）。
- `${OUT_DIR}/update-linux-amd64.json`：Ed25519 签名更新清单（对 `.tar.gz` 的 SHA-256 摘要做 Ed25519 签名并 Base64 编码）。

检查 `${OUT_DIR}/update-linux-amd64.json`，确认 `version`、`url`、`size` 和 `signature` 均已正确填充。

*(可选推荐：若 Steam Deck 在线，可先运行 `./scripts/e2e-install.sh --local-bin ./deckpal-linux` 在沙箱环境验证「安装 → 卸载 → 重装」全链路后再上传。)*

---

## 步骤 3：动态查询 Cloudflare ID 并签发临时上传 Token

通过 `cloudflare_cloudflare` MCP（`execute` 工具）执行：
1. 调用 `GET /accounts` 获取 `accountId`，调用 `GET /zones?name=gamedev.tools` 获取 `zoneId`。
2. 调用 `GET /accounts/{accountId}/tokens/permission_groups` 查询 `Workers R2 Storage Write` 权限组 ID。
3. 调用 `POST /accounts/{accountId}/tokens` 创建一个 **15 分钟过期**、作用域限定为 `com.cloudflare.api.account.{accountId}`、权限为 `Workers R2 Storage Write` 的临时 Token。
4. 记录返回的 `token.id`（用于步骤 5 强制撤销）和 `token.value`。

---

## 步骤 4：按严格顺序上传产物到 R2 存储桶 `deckpal`

使用 `curl -fS -X PUT --upload-file ...` 上传至：
`https://api.cloudflare.com/client/v4/accounts/${ACCOUNT_ID}/r2/buckets/deckpal/objects/<KEY>`

**必须严格按以下顺序上传**（设 `R2_PREFIX=releases` 对应 `stable`，`R2_PREFIX=releases/beta` 对应 `beta`；一键安装器 `install.sh` 与应用内 `mygo.Updater` 均通过 `update-linux-amd64.json` 拉取同一个 `.tar.gz`）：

1. **带版本号的压缩安装包**（不可变长缓存）：
   - Key：`${R2_PREFIX}/vX.Y.Z/deckpal-linux-amd64.tar.gz`
   - 文件：`${OUT_DIR}/vX.Y.Z/deckpal-linux-amd64.tar.gz`
   - 请求头：`Content-Type: application/gzip`、`Cache-Control: public, max-age=31536000, immutable`
2. **OTA / 安装器统一更新清单（必须最后上传）**：
   - Key：`${R2_PREFIX}/update-linux-amd64.json`
   - 文件：`${OUT_DIR}/update-linux-amd64.json`
   - 请求头：`Content-Type: application/json; charset=utf-8`、`Cache-Control: public, max-age=60`

*(如果本次同时修改了 `scripts/install.sh`、`scripts/DeckPalInstaller.desktop` 或 `web/index.html`，同步上传到 `releases/latest/install.sh`、`releases/latest/DeckPalInstaller.desktop` 与/或 `index.html`，缓存头使用 `Cache-Control: public, max-age=0, must-revalidate`。)*

---

## 步骤 5：撤销临时 Token 并刷新 Cloudflare 缓存（强制）

上传完成后立即通过 `cloudflare_cloudflare` MCP（`execute`）执行：
1. `DELETE /accounts/{accountId}/tokens/{tokenId}` —— 确认返回 `success: true`。
2. `POST /zones/{zoneId}/purge_cache`，刷新以下 URL：
   ```json
   {
     "files": [
       "https://deckpal.gamedev.tools/releases/update-linux-amd64.json"
     ]
   }
   ```
   *(若同步更新了官网或安装器，一并加入 `https://deckpal.gamedev.tools/`、`https://deckpal.gamedev.tools/index.html`、`https://deckpal.gamedev.tools/releases/latest/install.sh`、`https://deckpal.gamedev.tools/releases/latest/DeckPalInstaller.desktop`。)*

---

## 步骤 6：线上验收

验证线上清单与安装包均返回 `HTTP/2 200` 且与新版本一致：

```bash
curl -sS https://deckpal.gamedev.tools/releases/update-linux-amd64.json
curl -sI "https://deckpal.gamedev.tools/releases/vX.Y.Z/deckpal-linux-amd64.tar.gz" | grep -iE '^(HTTP/|content-length|cache-control)'
```

逐项确认：
- `update-linux-amd64.json` 中的 `version` 等于 `X.Y.Z`。
- `.tar.gz` 响应头的 `content-length` 与清单中的 `size` 完全一致。
- `git status -s` 保持干净（`dist/`、`deckpal-linux`、`pkg/rootctl/assets/rootctl.*` 均未被跟踪）。

验收完成后，向用户简明汇报本次发布的版本号、安装包大小及线上链接。
