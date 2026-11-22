package clash

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/skip2/go-qrcode"
)

// PushServer is an ephemeral LAN HTTP server that displays a QR code on Steam Deck
// so the user can paste a subscription URL or YAML config from their phone.
type PushServer struct {
	URL      string
	QRPng    []byte
	token    string
	listener net.Listener
	server   *http.Server
	once     sync.Once
}

// GetLANIP returns the host's primary private LAN IPv4 address, skipping TUN/Fake-IP/virtual interfaces.
func GetLANIP() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}

	var fallback string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		nameLower := strings.ToLower(iface.Name)
		if strings.HasPrefix(nameLower, "meta") ||
			strings.HasPrefix(nameLower, "tun") ||
			strings.HasPrefix(nameLower, "utun") ||
			strings.HasPrefix(nameLower, "docker") ||
			strings.HasPrefix(nameLower, "veth") ||
			strings.HasPrefix(nameLower, "virbr") ||
			strings.HasPrefix(nameLower, "br-") {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			// Skip Clash Fake-IP / CGNAT benchmark range 198.18.0.0/15
			if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
				continue
			}

			ipStr := ip4.String()
			// Prefer standard Wi-Fi / LAN interface names or 192.168.x.x
			if strings.HasPrefix(nameLower, "wlan") || strings.HasPrefix(nameLower, "en0") || strings.HasPrefix(ipStr, "192.168.") {
				return ipStr, nil
			}
			if fallback == "" {
				fallback = ipStr
			}
		}
	}

	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("未检测到有效的局域网 IP，请确保 Steam Deck 已连接 Wi-Fi")
}

func randomToken() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// StartPushServer starts an ephemeral HTTP server on the LAN and generates its QR code PNG.
// onSuccess is invoked on a background goroutine once a subscription is successfully imported.
func StartPushServer(onSuccess func(msg string)) (*PushServer, error) {
	ip, err := GetLANIP()
	if err != nil {
		return nil, err
	}

	ln, err := net.Listen("tcp", "0.0.0.0:17890")
	if err != nil {
		// Fallback to any free ephemeral port
		ln, err = net.Listen("tcp", "0.0.0.0:0")
		if err != nil {
			return nil, fmt.Errorf("启动局域网接收服务失败: %w", err)
		}
	}

	port := ln.Addr().(*net.TCPAddr).Port
	tok := randomToken()
	pushURL := fmt.Sprintf("http://%s:%d/?t=%s", ip, port, tok)

	pngBytes, err := qrcode.Encode(pushURL, qrcode.Medium, 256)
	if err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("生成二维码失败: %w", err)
	}

	ps := &PushServer{
		URL:      pushURL,
		QRPng:    pngBytes,
		token:    tok,
		listener: ln,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") != ps.token {
			http.Error(w, "Invalid or expired QR token", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(strings.ReplaceAll(qrPushHTML, "__TOKEN__", ps.token)))
	})

	mux.HandleFunc("/api/import", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var payload struct {
			Token string `json:"token"`
			URL   string `json:"url"`
			YAML  string `json:"yaml"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "请求格式无效"})
			return
		}
		if payload.Token != ps.token {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "二维码会话已过期，请重新扫码"})
			return
		}

		var importErr error
		if strings.TrimSpace(payload.URL) != "" {
			importErr = ImportSubscription(payload.URL)
		} else if strings.TrimSpace(payload.YAML) != "" {
			importErr = ImportRawConfig(payload.YAML)
		} else {
			importErr = fmt.Errorf("请填写订阅链接或 YAML 配置内容")
		}

		if importErr != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": importErr.Error()})
			return
		}

		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "订阅已成功推送并应用到 Steam Deck！"})
		if onSuccess != nil {
			go onSuccess("已通过手机扫码成功导入并应用订阅")
		}
	})

	ps.server = &http.Server{Handler: mux}
	go func() {
		_ = ps.server.Serve(ln)
	}()

	return ps, nil
}

// Close shuts down the ephemeral LAN HTTP server.
func (ps *PushServer) Close() {
	if ps == nil {
		return
	}
	ps.once.Do(func() {
		if ps.server != nil {
			_ = ps.server.Close()
		}
		if ps.listener != nil {
			_ = ps.listener.Close()
		}
	})
}

const qrPushHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0, maximum-scale=1.0, user-scalable=no">
<title>DeckHero · 推送订阅到 Steam Deck</title>
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  body {
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
    background: linear-gradient(155deg, #0A0F1A, #131D31);
    color: #F8FAFC;
    min-height: 100vh;
    padding: 24px 18px;
    display: flex;
    flex-direction: column;
    align-items: center;
  }
  .card {
    width: 100%;
    max-width: 480px;
    background: rgba(24, 33, 49, 0.92);
    border: 1px solid rgba(255,255,255,0.09);
    border-radius: 18px;
    padding: 24px 20px;
    box-shadow: 0 18px 42px rgba(0,0,0,0.45);
  }
  .brand { display: flex; align-items: center; gap: 10px; margin-bottom: 6px; }
  .pill { width: 8px; height: 22px; border-radius: 4px; background: linear-gradient(180deg, #38BDF8, #1A9FFF); }
  h1 { font-size: 20px; font-weight: 700; }
  .sub { font-size: 13px; color: #94A3B8; margin-bottom: 20px; line-height: 1.5; }
  label { display: block; font-size: 13px; font-weight: 600; color: #CBD5E1; margin-bottom: 8px; }
  input, textarea {
    width: 100%;
    background: rgba(11, 16, 27, 0.78);
    border: 1px solid rgba(255,255,255,0.14);
    border-radius: 10px;
    color: #F8FAFC;
    font-size: 15px;
    padding: 12px 14px;
    outline: none;
    margin-bottom: 16px;
  }
  input:focus, textarea:focus { border-color: #38BDF8; }
  textarea { min-height: 120px; resize: vertical; font-family: ui-monospace, monospace; font-size: 13px; }
  .or { text-align: center; font-size: 12px; color: #64748B; margin: -6px 0 12px; }
  button {
    width: 100%;
    border: none;
    border-radius: 12px;
    padding: 14px;
    font-size: 16px;
    font-weight: 700;
    color: #fff;
    background: linear-gradient(135deg, #1A9FFF, #0068E8);
    cursor: pointer;
    box-shadow: 0 8px 22px rgba(26, 159, 255, 0.35);
  }
  button:disabled { opacity: 0.6; cursor: not-allowed; }
  .msg { margin-top: 16px; padding: 12px 14px; border-radius: 10px; font-size: 14px; display: none; line-height: 1.45; }
  .msg.ok { display: block; background: rgba(16,185,129,0.15); border: 1px solid rgba(16,185,129,0.35); color: #34D399; }
  .msg.err { display: block; background: rgba(239,68,68,0.15); border: 1px solid rgba(239,68,68,0.35); color: #FCA5A5; }
</style>
</head>
<body>
  <div class="card">
    <div class="brand"><div class="pill"></div><h1>DeckHero 订阅推送</h1></div>
    <p class="sub">粘贴你的 Clash / Mihomo 订阅链接或配置文本，一键推送到 Steam Deck 并自动生效。</p>

    <label for="url">方式一：粘贴订阅链接</label>
    <input id="url" type="url" placeholder="https://example.com/subscribe?token=..." autocomplete="off">

    <div class="or">— 或者 —</div>

    <label for="yaml">方式二：直接粘贴 YAML 配置</label>
    <textarea id="yaml" placeholder="proxies:&#10;  - name: ..."></textarea>

    <button id="btn" onclick="pushConfig()">推送并应用到 Steam Deck</button>
    <div id="msg" class="msg"></div>
  </div>

<script>
const TOKEN = "__TOKEN__";
async function pushConfig() {
  const btn = document.getElementById("btn");
  const msg = document.getElementById("msg");
  const url = document.getElementById("url").value.trim();
  const yaml = document.getElementById("yaml").value.trim();
  msg.className = "msg";
  if (!url && !yaml) {
    msg.className = "msg err";
    msg.textContent = "请先粘贴订阅链接或 YAML 配置内容";
    return;
  }
  btn.disabled = true;
  btn.textContent = "正在推送并应用...";
  try {
    const res = await fetch("/api/import", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ token: TOKEN, url, yaml })
    });
    const data = await res.json();
    if (!res.ok) {
      msg.className = "msg err";
      msg.textContent = data.error || "导入失败";
    } else {
      msg.className = "msg ok";
      msg.textContent = data.message || "推送成功！你可以关闭此页面，返回 Steam Deck 畅玩。";
    }
  } catch (e) {
    msg.className = "msg err";
    msg.textContent = "连接 Steam Deck 失败，请确认手机与掌机在同一 Wi-Fi 下";
  } finally {
    btn.disabled = false;
    btn.textContent = "推送并应用到 Steam Deck";
  }
}
</script>
</body>
</html>`
