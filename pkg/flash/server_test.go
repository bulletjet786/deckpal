package flash

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEmbeddedAssetsValid(t *testing.T) {
	files, err := loadRuffleFiles()
	if err != nil {
		t.Fatalf("loadRuffleFiles failed: %v", err)
	}
	if len(files["ruffle.js"]) == 0 {
		t.Fatal("expected non-empty ruffle.js")
	}

	hasWasm := false
	for name, data := range files {
		if strings.HasSuffix(name, ".wasm") {
			hasWasm = true
			if len(data) < 4 || string(data[:4]) != "\x00asm" {
				t.Fatalf("wasm file %q missing WebAssembly magic header", name)
			}
		}
	}
	if !hasWasm {
		t.Fatal("expected at least one .wasm file in embedded ruffle bundle")
	}

	if err := ValidateSWFHeader(Yanlong1SWF); err != nil {
		t.Fatalf("embedded yanlong1.swf invalid: %v", err)
	}
	if err := ValidateSWFHeader(GoldMinerSWF); err != nil {
		t.Fatalf("embedded goldminer.swf invalid: %v", err)
	}
}

func TestServerEndpointsAndCustomROM(t *testing.T) {
	tmpDir := t.TempDir()
	// Write a minimal valid FWS custom ROM and an invalid file to verify filtering & serving.
	customSWF := []byte("FWS\x09\x08\x00\x00\x00")
	if err := os.WriteFile(filepath.Join(tmpDir, "demo_test.swf"), customSWF, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "readme.txt"), []byte("ignore me"), 0644); err != nil {
		t.Fatal(err)
	}

	srv, err := StartServer(ServerOptions{
		ListenAddr: "127.0.0.1:0",
		RomsDir:    tmpDir,
	})
	if err != nil {
		t.Fatalf("StartServer failed: %v", err)
	}
	defer srv.Close()

	// 1. Check /api/health
	resp, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	var health struct {
		OK          bool     `json:"ok"`
		RuffleFiles []string `json:"ruffle_files"`
		GamesCount  int      `json:"games_count"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		resp.Body.Close()
		t.Fatalf("decode /api/health: %v", err)
	}
	resp.Body.Close()
	if !health.OK || health.GamesCount != 3 {
		t.Fatalf("unexpected health response: %+v", health)
	}

	// 2. Check /api/games returns yanlong1 + goldminer + demo_test
	resp, err = http.Get(srv.URL + "/api/games")
	if err != nil {
		t.Fatalf("GET /api/games: %v", err)
	}
	var games []Game
	if err := json.NewDecoder(resp.Body).Decode(&games); err != nil {
		resp.Body.Close()
		t.Fatalf("decode /api/games: %v", err)
	}
	resp.Body.Close()
	if len(games) != 3 || games[0].ID != "yanlong1" || games[1].ID != "goldminer" || games[2].ID != "demo_test" {
		t.Fatalf("unexpected games list: %+v", games)
	}

	// 3. Check Ruffle JS & WASM MIME types
	var wasmName string
	for _, f := range health.RuffleFiles {
		if strings.HasSuffix(f, ".wasm") {
			wasmName = f
			break
		}
	}
	if wasmName == "" {
		t.Fatal("health did not list any .wasm file")
	}

	resp, err = http.Get(srv.URL + "/ruffle/" + wasmName)
	if err != nil {
		t.Fatalf("GET wasm: %v", err)
	}
	ct := resp.Header.Get("Content-Type")
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || ct != "application/wasm" {
		t.Fatalf("wasm endpoint status=%d content-type=%q", resp.StatusCode, ct)
	}

	// 4. Check built-in SWFs and custom SWF
	for _, path := range []string{"/roms/yanlong1.swf", "/roms/goldminer.swf", "/roms/demo_test.swf"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, resp.StatusCode)
		}
		if err := ValidateSWFHeader(body); err != nil {
			t.Fatalf("GET %s invalid SWF header: %v", path, err)
		}
	}

	// 5. Path traversal protection
	for _, bad := range []string{"/ruffle/..%2Fembed.go", "/roms/../yanlong1.swf", "/roms/readme.txt"} {
		resp, err := http.Get(srv.URL + bad)
		if err != nil {
			t.Fatalf("GET %s: %v", bad, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for %s, got %d", bad, resp.StatusCode)
		}
	}
}

func TestGamepadSSEBridge(t *testing.T) {
	srv, err := StartServer(ServerOptions{
		ListenAddr: "127.0.0.1:0",
		RomsDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("StartServer failed: %v", err)
	}
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/gamepad/events")
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	reader := bufio.NewReader(resp.Body)
	// Read initial ": connected" comment
	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, ": connected") {
		t.Fatalf("expected initial SSE comment, got %q (err=%v)", line, err)
	}
	_, _ = reader.ReadString('\n') // blank line

	// Inject event via POST /api/gamepad/inject
	payload, _ := json.Marshal(GamepadEvent{
		Type:    "button",
		Button:  "x",
		Pressed: true,
		Source:  "evdev",
	})
	postResp, err := http.Post(srv.URL+"/api/gamepad/inject", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("POST inject: %v", err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusOK {
		t.Fatalf("inject status=%d", postResp.StatusCode)
	}

	// Read streamed event with timeout
	done := make(chan GamepadEvent, 1)
	go func() {
		for {
			l, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(l, "data: ") {
				var ev GamepadEvent
				if json.Unmarshal([]byte(strings.TrimPrefix(l, "data: ")), &ev) == nil {
					done <- ev
					return
				}
			}
		}
	}()

	select {
	case got := <-done:
		if got.Button != "x" || !got.Pressed || got.Source != "evdev" {
			t.Fatalf("unexpected SSE event: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE gamepad event")
	}
}
