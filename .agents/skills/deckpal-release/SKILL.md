---
name: deckpal-release
description: >-
  构建、Ed25519 签名、打包并发布 DeckPal（Deck 搭子）新版本到 Cloudflare R2
  （deckpal.gamedev.tools），支持「灰度预发布（Canary / Beta）→ 真机 OTA 验收 →
  字节级一键转正（Promote）」两段式发版流程。当用户要求发布、灰度、转正、
  发版、升级版本号或推送 DeckPal 新版本时激活此技能。
---

# DeckPal（Deck 搭子）灰度预发布与转正发版手册

DeckPal 采用 **「一次构建 → 灰度预发布 → 零重编一键转正」** 流程，防止未经验证的更新直接影响正式用户：

- **灰度预发布（Canary）**：上传 `releases/vX.Y.Z/deckpal-linux-amd64.tar.gz`，仅更新灰度清单 `releases/beta/update-linux-amd64.json`（普通用户与官网安装器 0% 感知）。开发者在 Steam Deck 上用 `DECKPAL_UPDATE_CHANNEL=beta ~/.local/share/deckpal/deckpal` 实测完整 OTA。
- **一键转正（Promote）**：真机 OTA 验收通过后，**无需重新编译或重传 `.tar.gz`**，直接将同一份 `update-linux-amd64.json` 覆写到正式清单 `releases/update-linux-amd64.json` 并刷新 CDN 缓存，保证正式用户拿到的与灰度验收的是**字节级完全一致**的同一个包。

> **安全红线**：
> - 严禁提交 `.keys/*`，严禁将私钥或 API Token 内容写入仓库文件或日志。
> - 每次上传大文件前必须通过 `cloudflare_cloudflare` MCP 申请 **15 分钟短期有效** 的 R2 写入 Token，上传完成后**立即删除**。
> - 必须**先上传 `.tar.gz`、最后上传 `update-linux-amd64.json`**，防止客户端拉取到指向 404 的清单。

---

## 阶段 A：灰度预发布（Canary）

### 步骤 1：发版前检查
1. 确认目标正式版本号 `X.Y.Z`（不带前缀 `v`，如 `0.1.1`）以及更新说明（`RELEASE_NOTES`）。
2. 检查线上正式与灰度清单，确保 `X.Y.Z` 严格高于正式版：
   ```bash
   curl -sS https://deckpal.gamedev.tools/releases/update-linux-amd64.json
   curl -sS https://deckpal.gamedev.tools/releases/beta/update-linux-amd64.json
   ```
3. 校验代码健康度：
   ```bash
   go vet ./pkg/... ./cmd/deckpal-rootctl ./cmd/rootctl-sign
   go test ./...
   ```
4. 确认本机 Ed25519 签名私钥存在（`.keys/rootctl-ed25519.key` 或 `.keys/helper-ed25519.key`）。若缺失，**必须停止并向用户确认**，切勿重新生成。

### 步骤 2：一次构建、签名与打包
```bash
VERSION="X.Y.Z" RELEASE_NOTES="本次更新说明" ./scripts/build-linux.sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet -tags embed_rootctl ./...
```
生成产物：
- `deckpal-linux`（已内嵌带签名 `deckpal-rootctl`、注入 `mygo.production=1` 与 `mygo.Updater` ldflags）
- `dist/releases/vX.Y.Z/deckpal-linux-amd64.tar.gz`
- `dist/releases/update-linux-amd64.json`

*(可选推荐：先跑 `./scripts/e2e-install.sh --local-bin ./deckpal-linux` 在 Steam Deck 沙箱验证安装/卸载/重装。)*

### 步骤 3：申请临时 Token 并上传至灰度通道
通过 `cloudflare_cloudflare` MCP（`execute`）查询 `accountId`、`zoneId` 并创建 15 分钟有效、具备 `Workers R2 Storage Write` 权限的临时 Token，然后按严格顺序上传：

1. **压缩安装包**（正式路径，供灰度与转正共用，不可变长缓存）：
   - Key：`releases/vX.Y.Z/deckpal-linux-amd64.tar.gz`
   - 文件：`dist/releases/vX.Y.Z/deckpal-linux-amd64.tar.gz`
   - 请求头：`Content-Type: application/gzip`、`Cache-Control: public, max-age=31536000, immutable`
2. **灰度清单（最后上传，不影响正式用户）**：
   - Key：`releases/beta/update-linux-amd64.json`
   - 文件：`dist/releases/update-linux-amd64.json`
   - 请求头：`Content-Type: application/json; charset=utf-8`、`Cache-Control: public, max-age=60`

### 步骤 4：撤销 Token、刷新灰度缓存并提示真机验收
通过 `cloudflare_cloudflare` MCP 立即：
1. `DELETE /accounts/{accountId}/tokens/{tokenId}`
2. `POST /zones/{zoneId}/purge_cache` 刷新 `https://deckpal.gamedev.tools/releases/beta/update-linux-amd64.json`。

验收 `curl -sS https://deckpal.gamedev.tools/releases/beta/update-linux-amd64.json` 后，引导用户在 Steam Deck 上执行以下命令启动并实测完整 OTA：
```bash
DECKPAL_UPDATE_CHANNEL=beta ~/.local/share/deckpal/deckpal
```

---

## 阶段 B：一键转正放量（Promote to Stable）

当用户在 Steam Deck 上完成灰度 OTA 验收并确认可以全量发布时，**无需重新编译或重传 `.tar.gz`**，直接通过 `cloudflare_cloudflare` MCP（`execute`）完成秒级转正：

1. 读取已验证的 `https://deckpal.gamedev.tools/releases/beta/update-linux-amd64.json`（或本地 `dist/releases/update-linux-amd64.json`），核对 `version`、`url`、`size`、`signature`。
2. `PUT /accounts/{accountId}/r2/buckets/deckpal/objects/releases/update-linux-amd64.json`（`Content-Type: application/json; charset=utf-8`、`Cache-Control: public, max-age=60`）。
3. `POST /zones/{zoneId}/purge_cache` 刷新 `https://deckpal.gamedev.tools/releases/update-linux-amd64.json`（若本次同时改了 `install.sh` / `DeckPalInstaller.desktop` / `index.html`，一并上传并刷新）。
4. 线上验收：
   ```bash
   curl -sS https://deckpal.gamedev.tools/releases/update-linux-amd64.json
   curl -sI "https://deckpal.gamedev.tools/releases/vX.Y.Z/deckpal-linux-amd64.tar.gz" | grep -iE '^(HTTP/|content-length|cache-control)'
   ```
   确认 `version` 正确、`content-length == size`、`git status -s` 干净，汇报给用户。
