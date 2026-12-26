# Deck 搭子（DeckPal）· Steam Deck 游戏模式语音输入设计方案

> 状态：设计已归档，待后续按阶段原型验证并实现。  
> 适用平台：**Steam Deck（SteamOS，Gaming Mode & Desktop Mode）**

---

## 1. 核心目标与交互体验

解决 Steam Deck 在游戏模式（Gamescope）下使用虚拟键盘打中文效率极低的痛点，实现**全局跨应用、免切桌面、松手即上屏**的掌机语音输入：

```text
按住背键（默认 L5，可配置 L4/L5/R4/R5）
   │  轻微触觉震动 / 提示音（开始录音）
   ▼
PipeWire 录制内置降噪麦克风（16kHz 单声道 WAV）
   │  松开背键（结束录音）
   ▼
① 语音转文字（ASR）：硅基流动 FunAudioLLM/SenseVoiceSmall（免费，~0.3s）
   │
   ▼
② 大模型文本校准（可选开关）：ModelScope Qwen（每日 ~2000 次免费，~0.5s）
   │  去除口癖、修正同音字与游戏专有名词、补全标点
   ▼
③ 写入剪贴板 + 通过 /dev/uinput 虚拟键盘触发 Ctrl+V 自动粘贴到当前输入框
```

---

## 2. Steam Deck 实机底层可行性验证结论

已在 Steam Deck 真机上完成硬件与权限验证，**全程免 root 即可实现**：

| 环节 | Steam Deck 实机状态 | 实现方案 |
| :--- | :--- | :--- |
| **背键全局监听** | `/dev/hidraw0`、`hidraw2`、`hidraw3`（Valve VID `28DE`），权限 `crw-rw----+`（`deck` 用户直接可读） | 纯 Go 直接解析 Steam Controller 64 字节 HID 原始报文，提取 `L4 / L5 / R4 / R5` 比特位，不依赖 Steam Input，游戏模式与桌面模式全局生效 |
| **麦克风录音** | 系统内置 `/usr/bin/pw-record`，默认录音源已绑定硬件降噪内置麦（`Internal_Mic__source`） | 调用 `pw-record --rate=16000 --channels=1 --format=s16` 录至内存/临时 WAV，松手发送 SIGINT 立即停止 |
| **虚拟键盘注入** | `/dev/uinput` 权限 `crw-rw----+`（`deck` 用户直接可写） | 纯 Go 通过 `ioctl` 创建内核级虚拟键盘，自动注入 `Ctrl+V` 完成粘贴 |
| **剪贴板写入** | SteamOS 默认未预装 `wl-copy` / `xclip` / `xsel` | 采用纯 Go 直接实现 X11 Selection（覆盖 Gamescope XWayland 实例 `:0` / `:1`），零外部命令依赖；**Phase 1 需重点实机验证跨 Gamescope 窗口的剪贴板互通** |

---

## 3. 模型与服务选型对比

| 维度 | 云端双免 API（主力推荐） | 本地 Gemma 4 E2B (`llama.cpp`) | 本地 `SenseVoiceSmall INT8` (`sherpa-onnx`，未来离线备选) |
| :--- | :--- | :--- | :--- |
| **中文 & 中英混读准确度** | **极高（96%～98%+）**，对游戏黑话与中英混读极稳 | 中等（~88%～92%），中文口语弱于专用 ASR | **很高（94%～96%）** |
| **端到端延迟（5 秒语音）** | **0.8～1.8 秒** | 2～4 秒（冷启动加载权重需额外 3～5 秒） | **0.3～0.6 秒** |
| **内存占用** | **< 20 MB** | **~3.5～4.5 GB（严重挤占 16 GB 统一内存）** | ~300 MB |
| **运行 3A 大作时影响** | ✅ **0 掉帧，完全无感** | ❌ 极易抢显存/内存导致游戏掉帧或 OOM | ✅ 基本无感 |
| **国内普通用户成本** | **免费**（国内直连免梯子） | 免费（离线） | 免费（离线） |

### 为什么主力选择「云端双免 API」
1. **不抢占掌机内存与 GPU**：Steam Deck 整机仅 16 GB 统一内存，3A 游戏常占 12～14 GB，后台常驻 ~4 GB 的 Gemma 4 E2B 不现实；云端方案常驻守护进程仅占十几 MB 内存。
2. **面向普通用户的国内免费额度**：
   - **ASR（语音转文字）**：**硅基流动（SiliconFlow）`FunAudioLLM/SenseVoiceSmall`** —— 平台长期免费模型，国内直连无需代理，自带标点，5 秒音频识别约 0.3 秒。
   - **LLM（文本校准，可选开关）**：**魔搭社区（ModelScope）API-Inference** —— 普通用户注册绑定后每日提供约 **2000 次免费调用**（OpenAI 兼容接口 `https://api-inference.modelscope.cn/v1/`，国内直连），可调用 `Qwen` 系列轻量中文模型做同音字与游戏词汇纠错。
   - *体验优化*：短句搜索（如搜游戏名）直接用 SenseVoiceSmall 即可 0.3 秒上屏；长句聊天/写评测再开启大模型校准。

---

## 4. 架构设计与配置方式

### 4.1 后台守护进程（用户级 systemd，免 root）
- 语音输入必须独立于 Deck 搭子 GUI 窗口运行（玩游戏、逛 Steam 商店时 GUI 并未打开）。
- 通过子命令 `deckpal voice-daemon` 启动，注册为用户级服务 `~/.config/systemd/user/deckpal-voice.service`（`systemctl --user enable --now deckpal-voice.service`），免 root、开机自启、OTA 升级不失效。

### 4.2 手机扫码配置 API Key
- 复用 Deck 搭子现有的局域网扫码推送交互，在「设置 → 语音输入」中提供手机扫码页，用户在手机上粘贴免费的硅基流动 Key（必填）与 ModelScope Key（选填），自动写入 `~/.config/deckpal/voice.json`（权限 `0600`）。

### 4.3 规划包结构（`pkg/voice/`）
- `pkg/voice/hid.go`：Steam Deck Valve HID 报文监听，支持 `L4/L5/R4/R5` 触发键与防误触最短按住时长（如 `>= 300ms`）。
- `pkg/voice/recorder.go`：`pw-record` 录音控制与静音检测。
- `pkg/voice/asr.go`：OpenAI 兼容 `/v1/audio/transcriptions` 客户端（默认对接硅基流动 `FunAudioLLM/SenseVoiceSmall`）。
- `pkg/voice/refine.go`：OpenAI 兼容 `/v1/chat/completions` 客户端（默认对接 ModelScope `Qwen` 校准，附严格“只输出修正后纯文本、不解释”系统提示词）。
- `pkg/voice/paste.go`：纯 Go X11 剪贴板写入 + `/dev/uinput` 虚拟键盘 `Ctrl+V` 注入。

---

## 5. 分阶段实施路线

1. **Phase 1 · 底层原型验证（Steam Deck 游戏模式实机）**
   - 验证 `/dev/hidraw*` 精准读取 `L5` 按下/松开状态（且不干扰游戏内其他按键）；
   - 验证 `pw-record` 录音清晰度；
   - 验证在 Gamescope 游戏模式下，向 Steam 搜索框、内置浏览器、游戏内输入框注入剪贴板 + `Ctrl+V` 中文上屏。
2. **Phase 2 · 云端双免引擎接入**
   - 接入硅基流动 `SenseVoiceSmall` + 可选 ModelScope `Qwen` 校准，实测端到端延迟与中文游戏词准确率。
3. **Phase 3 · 融入 Deck 搭子 UI**
   - 设置页新增「语音输入」开关、背键选择（`L4/L5/R4/R5`）、大模型校准开关与手机扫码配 Key；
   - 危险区卸载同步清理 `deckpal-voice.service` 与 `voice.json`。
4. **Phase 4 · 离线备选（按需）**
   - 评估按需下载 `sherpa-onnx` + `SenseVoiceSmall INT8`（~230 MB）作为零 Key 纯离线模式。
