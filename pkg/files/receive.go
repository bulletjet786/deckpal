package files

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/skip2/go-qrcode"
)

// ReceiveServer is an ephemeral, upload-only LAN HTTP server that streams files
// from Windows / macOS / phone browsers directly into a fixed directory (~/Downloads).
type ReceiveServer struct {
	URL      string
	Dir      string
	QRPng    []byte
	listener net.Listener
	server   *http.Server
	once     sync.Once
}

// GetReceiveDir returns the default fixed receive directory (~/Downloads).
func GetReceiveDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

// getLANIP returns the host's primary private LAN IPv4 address, skipping TUN/Fake-IP/virtual interfaces.
func getLANIP() (string, error) {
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
			if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
				continue
			}
			ipStr := ip4.String()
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
	return "", fmt.Errorf("未检测到有效的局域网 IP，请确保已连接 Wi-Fi")
}

// StartReceiveServer starts an upload-only LAN HTTP server saving into dstDir (defaults to ~/Downloads).
func StartReceiveServer(dstDir string, onReceived func(name string, size int64)) (*ReceiveServer, error) {
	if dstDir == "" {
		dstDir = GetReceiveDir()
	}
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return nil, fmt.Errorf("创建接收目录失败: %w", err)
	}

	ip, err := getLANIP()
	if err != nil {
		return nil, err
	}

	ln, err := net.Listen("tcp", "0.0.0.0:17891")
	if err != nil {
		ln, err = net.Listen("tcp", "0.0.0.0:0")
		if err != nil {
			return nil, fmt.Errorf("启动局域网接收服务失败: %w", err)
		}
	}

	port := ln.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("http://%s:%d", ip, port)

	qrPng, err := qrcode.Encode(url, qrcode.Medium, 256)
	if err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("生成二维码失败: %w", err)
	}

	rs := &ReceiveServer{
		URL:      url,
		Dir:      dstDir,
		QRPng:    qrPng,
		listener: ln,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page := strings.ReplaceAll(receiveHTML, "__DEST_DIR__", dstDir)
		_, _ = w.Write([]byte(page))
	})

	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		mr, err := r.MultipartReader()
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "无效的上传请求"})
			return
		}

		var saved []string
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("读取上传流失败: %v", err)})
				return
			}

			origName := filepath.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
			if origName == "" || origName == "." || origName == "/" {
				_ = part.Close()
				continue
			}

			finalPath := uniqueDestPath(dstDir, origName)
			tmpPath := finalPath + ".uploading"
			out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
			if err != nil {
				_ = part.Close()
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("创建文件失败: %v", err)})
				return
			}

			written, copyErr := io.Copy(out, part)
			_ = part.Close()
			closeErr := out.Close()
			if copyErr != nil || closeErr != nil {
				_ = os.Remove(tmpPath)
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "文件写入中断"})
				return
			}

			if err := os.Rename(tmpPath, finalPath); err != nil {
				_ = os.Remove(tmpPath)
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "保存文件失败"})
				return
			}

			finalName := filepath.Base(finalPath)
			saved = append(saved, finalName)
			if onReceived != nil {
				go onReceived(finalName, written)
			}
		}

		if len(saved) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "未收到任何文件"})
			return
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"files":  saved,
		})
	})

	rs.server = &http.Server{Handler: mux}
	go func() {
		_ = rs.server.Serve(ln)
	}()

	return rs, nil
}

// Close shuts down the ephemeral upload server.
func (rs *ReceiveServer) Close() {
	if rs == nil {
		return
	}
	rs.once.Do(func() {
		if rs.server != nil {
			_ = rs.server.Close()
		}
		if rs.listener != nil {
			_ = rs.listener.Close()
		}
	})
}

const receiveHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>DeckHero · 传文件到 Steam Deck</title>
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  body {
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
    background: linear-gradient(155deg, #090D16, #131D31);
    color: #F8FAFC;
    min-height: 100vh;
    padding: 32px 18px;
    display: flex;
    justify-content: center;
    align-items: flex-start;
  }
  .card {
    width: 100%;
    max-width: 560px;
    background: rgba(22, 29, 43, 0.90);
    border: 1px solid rgba(255,255,255,0.10);
    border-radius: 18px;
    padding: 28px 24px;
    box-shadow: 0 20px 48px rgba(0,0,0,0.45);
  }
  .brand { display: flex; align-items: center; gap: 10px; margin-bottom: 6px; }
  .pill { width: 7px; height: 22px; border-radius: 4px; background: linear-gradient(180deg, #7DD3FC, #0EA5E9); }
  h1 { font-size: 21px; font-weight: 700; }
  .sub { font-size: 13px; color: #94A3B8; margin-bottom: 20px; }
  .dir { color: #38BDF8; font-family: ui-monospace, monospace; }
  .drop {
    border: 2px dashed rgba(56, 189, 248, 0.45);
    background: rgba(10, 15, 26, 0.60);
    border-radius: 14px;
    padding: 44px 20px;
    text-align: center;
    cursor: pointer;
    transition: all 0.15s ease;
  }
  .drop.over { border-color: #38BDF8; background: rgba(56, 189, 248, 0.12); }
  .drop-title { font-size: 17px; font-weight: 600; margin-bottom: 6px; }
  .drop-hint { font-size: 13px; color: #94A3B8; }
  input[type=file] { display: none; }
  .queue { margin-top: 18px; display: flex; flex-direction: column; gap: 10px; }
  .item {
    background: rgba(255,255,255,0.04);
    border: 1px solid rgba(255,255,255,0.08);
    border-radius: 10px;
    padding: 12px 14px;
  }
  .item-top { display: flex; justify-content: space-between; font-size: 13px; margin-bottom: 8px; gap: 12px; }
  .item-name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .item-stat { color: #94A3B8; flex-shrink: 0; }
  .bar-bg { height: 6px; border-radius: 3px; background: rgba(255,255,255,0.10); overflow: hidden; }
  .bar { height: 100%; width: 0%; background: linear-gradient(90deg, #38BDF8, #1D7AFC); transition: width 0.1s linear; }
  .bar.done { background: #10B981; }
  .bar.err { background: #EF4444; }
</style>
</head>
<body>
  <div class="card">
    <div class="brand"><div class="pill"></div><h1>传输文件到 Steam Deck</h1></div>
    <p class="sub">文件将流式直传保存至：<span class="dir">__DEST_DIR__</span></p>

    <div id="drop" class="drop" onclick="document.getElementById('picker').click()">
      <div class="drop-title">拖拽文件到这里，或点击选择文件</div>
      <div class="drop-hint">支持任意大文件与多选（软件、压缩包、Mod、ROM 等）</div>
      <input id="picker" type="file" multiple>
    </div>

    <div id="queue" class="queue"></div>
  </div>

<script>
const drop = document.getElementById("drop");
const picker = document.getElementById("picker");
const queue = document.getElementById("queue");

["dragenter","dragover"].forEach(ev => drop.addEventListener(ev, e => { e.preventDefault(); drop.classList.add("over"); }));
["dragleave","drop"].forEach(ev => drop.addEventListener(ev, e => { e.preventDefault(); drop.classList.remove("over"); }));
drop.addEventListener("drop", e => handleFiles(e.dataTransfer.files));
picker.addEventListener("change", e => { handleFiles(e.target.files); picker.value = ""; });

function fmtSize(b) {
  if (b >= 1073741824) return (b / 1073741824).toFixed(2) + " GB";
  if (b >= 1048576) return (b / 1048576).toFixed(1) + " MB";
  if (b >= 1024) return (b / 1024).toFixed(1) + " KB";
  return b + " B";
}

function handleFiles(fileList) {
  Array.from(fileList).forEach(uploadOne);
}

function uploadOne(file) {
  const el = document.createElement("div");
  el.className = "item";
  el.innerHTML = '<div class="item-top"><span class="item-name"></span><span class="item-stat">等待中...</span></div><div class="bar-bg"><div class="bar"></div></div>';
  el.querySelector(".item-name").textContent = file.name + " (" + fmtSize(file.size) + ")";
  const stat = el.querySelector(".item-stat");
  const bar = el.querySelector(".bar");
  queue.prepend(el);

  const form = new FormData();
  form.append("file", file, file.name);

  const xhr = new XMLHttpRequest();
  const t0 = Date.now();
  xhr.open("POST", "/upload");
  xhr.upload.onprogress = e => {
    if (!e.lengthComputable) return;
    const pct = Math.round((e.loaded / e.total) * 100);
    const sec = Math.max((Date.now() - t0) / 1000, 0.1);
    const speed = fmtSize(e.loaded / sec) + "/s";
    bar.style.width = pct + "%";
    stat.textContent = pct + "% · " + speed;
  };
  xhr.onload = () => {
    if (xhr.status >= 200 && xhr.status < 300) {
      bar.style.width = "100%";
      bar.classList.add("done");
      stat.textContent = "已完成";
      stat.style.color = "#34D399";
    } else {
      bar.classList.add("err");
      stat.textContent = "失败";
      stat.style.color = "#FCA5A5";
    }
  };
  xhr.onerror = () => {
    bar.classList.add("err");
    stat.textContent = "连接中断";
    stat.style.color = "#FCA5A5";
  };
  xhr.send(form);
}
</script>
</body>
</html>`
