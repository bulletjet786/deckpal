package flash

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// ServerOptions configures the local embedded Flash / Ruffle HTTP server.
type ServerOptions struct {
	// ListenAddr defaults to "127.0.0.1:17892" (falling back to "127.0.0.1:0" if busy).
	// Set to "127.0.0.1:0" to always pick a free ephemeral port (recommended for tests).
	ListenAddr string
	// RomsDir optionally specifies a directory containing additional .swf ROMs.
	RomsDir string
}

// Server hosts the embedded Ruffle WASM runtime, Flash ROMs, player UI, and SSE gamepad bridge.
type Server struct {
	URL         string
	RomsDir     string
	Hub         *GamepadHub
	ruffleFiles map[string][]byte
	listener    net.Listener
	httpServer  *http.Server
	closeOnce   sync.Once
}

// StartServer unpacks embedded Ruffle WASM assets into memory and starts the loopback HTTP server.
func StartServer(opts ServerOptions) (*Server, error) {
	ruffleFiles, err := loadRuffleFiles()
	if err != nil {
		return nil, fmt.Errorf("load embedded ruffle assets: %w", err)
	}
	if err := ValidateSWFHeader(Yanlong1SWF); err != nil {
		return nil, fmt.Errorf("invalid embedded yanlong1.swf: %w", err)
	}
	if err := ValidateSWFHeader(GoldMinerSWF); err != nil {
		return nil, fmt.Errorf("invalid embedded goldminer.swf: %w", err)
	}

	romsDir := opts.RomsDir
	if romsDir == "" {
		romsDir = DefaultRomsDir()
	}

	addr := opts.ListenAddr
	var ln net.Listener
	if addr == "" {
		ln, err = net.Listen("tcp", "127.0.0.1:17892")
		if err != nil {
			ln, err = net.Listen("tcp", "127.0.0.1:0")
		}
	} else {
		ln, err = net.Listen("tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("listen local flash server: %w", err)
	}

	tcpAddr := ln.Addr().(*net.TCPAddr)
	s := &Server{
		URL:         fmt.Sprintf("http://127.0.0.1:%d", tcpAddr.Port),
		RomsDir:     romsDir,
		Hub:         NewGamepadHub(),
		ruffleFiles: ruffleFiles,
		listener:    ln,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handlePlayer)
	mux.HandleFunc("/ruffle/", s.handleRuffleAsset)
	mux.HandleFunc("/roms/", s.handleROM)
	mux.HandleFunc("/api/games", s.handleGames)
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/gamepad/events", s.handleGamepadSSE)
	mux.HandleFunc("/api/gamepad/inject", s.handleGamepadInject)

	s.httpServer = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = s.httpServer.Serve(ln)
	}()

	return s, nil
}

// GameURL returns the full local player URL for a specific game ID.
func (s *Server) GameURL(gameID string) string {
	if gameID == "" {
		gameID = "yanlong1"
	}
	return fmt.Sprintf("%s/?game=%s", s.URL, gameID)
}

// Close gracefully shuts down the local HTTP server.
func (s *Server) Close() {
	s.closeOnce.Do(func() {
		if s.httpServer != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = s.httpServer.Shutdown(ctx)
		}
		if s.listener != nil {
			_ = s.listener.Close()
		}
	})
}

func (s *Server) handlePlayer(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/favicon.ico" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(PlayerHTML)
}

func (s *Server) handleRuffleAsset(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/ruffle/")
	if rel == "" || strings.Contains(rel, "/") || strings.Contains(rel, "\\") || strings.Contains(rel, "..") {
		http.NotFound(w, r)
		return
	}
	name := path.Clean(rel)
	data, ok := s.ruffleFiles[name]
	if !ok {
		http.NotFound(w, r)
		return
	}

	switch {
	case strings.HasSuffix(name, ".wasm"):
		w.Header().Set("Content-Type", "application/wasm")
	case strings.HasSuffix(name, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(data)
}

func (s *Server) handleROM(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/roms/")
	if rel == "" || strings.Contains(rel, "/") || strings.Contains(rel, "\\") || strings.Contains(rel, "..") {
		http.NotFound(w, r)
		return
	}
	if !strings.HasSuffix(strings.ToLower(rel), ".swf") {
		http.NotFound(w, r)
		return
	}

	id := strings.TrimSuffix(rel, ".swf")
	if id == "yanlong1" {
		w.Header().Set("Content-Type", "application/x-shockwave-flash")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(Yanlong1SWF)
		return
	}
	if id == "goldminer" {
		w.Header().Set("Content-Type", "application/x-shockwave-flash")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(GoldMinerSWF)
		return
	}

	for _, g := range ListGames(s.RomsDir) {
		if !g.Builtin && g.ID == id && g.FilePath != "" {
			data, err := os.ReadFile(g.FilePath)
			if err != nil {
				http.Error(w, "failed to read ROM", http.StatusInternalServerError)
				return
			}
			if err := ValidateSWFHeader(data); err != nil {
				http.Error(w, "invalid SWF file", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/x-shockwave-flash")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(data)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) handleGames(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(ListGames(s.RomsDir))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	names := make([]string, 0, len(s.ruffleFiles))
	for k := range s.ruffleFiles {
		names = append(names, k)
	}
	sort.Strings(names)

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"ruffle_files": names,
		"games_count":  len(ListGames(s.RomsDir)),
		"sse_clients":  s.Hub.ClientCount(),
	})
}

func (s *Server) handleGamepadSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := s.Hub.Subscribe()
	defer s.Hub.Unsubscribe(ch)

	// Send an initial ready comment so EventSource fires onopen immediately.
	_, _ = fmt.Fprintf(w, ": connected\n\n")
	flusher.Flush()

	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-keepAlive.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
			flusher.Flush()
		}
	}
}

func (s *Server) handleGamepadInject(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var ev GamepadEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&ev); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}
	if ev.Source == "" {
		ev.Source = "test"
	}
	if ev.Type == "" {
		ev.Type = "button"
	}
	s.Hub.Publish(ev)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      true,
		"clients": s.Hub.ClientCount(),
	})
}
