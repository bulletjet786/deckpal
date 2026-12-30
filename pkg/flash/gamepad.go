package flash

import (
	"fmt"
	"os/exec"
	"runtime"
	"sync"

	"deckpal/pkg/sites"
)

// GamepadEvent represents a gamepad button/stick transition forwarded from
// DeckPal's native evdev poller (or test harness) to the browser player via SSE.
type GamepadEvent struct {
	Type    string `json:"type"`              // "button" or "key"
	Button  string `json:"button,omitempty"`  // e.g. "dpad_left", "x", "a", "b", "y", "start"
	Key     string `json:"key,omitempty"`     // optional direct key override
	Code    string `json:"code,omitempty"`    // optional direct code override
	KeyCode int    `json:"keyCode,omitempty"` // optional direct keyCode override
	Pressed bool   `json:"pressed"`
	Source  string `json:"source,omitempty"` // "evdev" or "test"
}

// GamepadHub broadcasts GamepadEvents to connected SSE browser clients.
type GamepadHub struct {
	mu      sync.RWMutex
	clients map[chan GamepadEvent]struct{}
}

// NewGamepadHub creates a new SSE event broadcaster for gamepad inputs.
func NewGamepadHub() *GamepadHub {
	return &GamepadHub{
		clients: make(map[chan GamepadEvent]struct{}),
	}
}

// Subscribe registers a new SSE client channel.
func (h *GamepadHub) Subscribe() chan GamepadEvent {
	ch := make(chan GamepadEvent, 64)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

// Unsubscribe removes and closes a client channel.
func (h *GamepadHub) Unsubscribe(ch chan GamepadEvent) {
	h.mu.Lock()
	if _, ok := h.clients[ch]; ok {
		delete(h.clients, ch)
		close(ch)
	}
	h.mu.Unlock()
}

// Publish non-blockingly fans out an event to all active SSE clients.
func (h *GamepadHub) Publish(ev GamepadEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients {
		select {
		case ch <- ev:
		default:
			// Drop oldest burst if a slow client falls behind
		}
	}
}

// ClientCount returns the number of currently connected SSE browser clients.
func (h *GamepadHub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// OpenInBrowser opens the local Flash player URL using Steam's built-in browser on SteamOS
// (`steam steam://openurl/<url>`), with macOS `open` and Linux `xdg-open` fallbacks for local dev.
func OpenInBrowser(rawURL string) error {
	cleaned, err := sites.ValidateURL(rawURL)
	if err != nil {
		return err
	}

	var cmd *exec.Cmd
	if _, err := exec.LookPath("steam"); err == nil {
		cmd = exec.Command("steam", "steam://openurl/"+cleaned)
	} else if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", cleaned)
	} else if _, err := exec.LookPath("xdg-open"); err == nil {
		cmd = exec.Command("xdg-open", cleaned)
	} else {
		return fmt.Errorf("no supported browser launcher found (steam / xdg-open / open)")
	}

	return cmd.Start()
}
