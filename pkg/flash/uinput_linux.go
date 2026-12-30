//go:build linux

package flash

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const (
	// Linux uinput ioctl constants (x86_64 / arm64 generic ABI)
	uiDevCreate  = 0x5501
	uiDevDestroy = 0x5502
	uiDevSetup   = 0x405c5503 // _IOW('U', 3, struct uinput_setup [92 bytes])
	uiSetEvBit   = 0x40045564 // _IOW('U', 100, int)
	uiSetKeyBit  = 0x40045565 // _IOW('U', 101, int)
	uiSetRelBit  = 0x40045566 // _IOW('U', 102, int)

	evSyn = 0x00
	evKey = 0x01
	evRel = 0x02

	synReport = 0x00

	relX = 0x00
	relY = 0x01

	btnLeft  = 0x110
	btnRight = 0x111

	busVirtual = 0x06
)

type inputID struct {
	BusType uint16
	Vendor  uint16
	Product uint16
	Version uint16
}

type uinputSetup struct {
	ID           inputID
	Name         [80]byte
	FFEffectsMax uint32
}

// linuxInputEvent matches struct input_event on 64-bit Linux (24 bytes).
type linuxInputEvent struct {
	Sec   int64
	Usec  int64
	Type  uint16
	Code  uint16
	Value int32
}

// VirtualInput is a pure-Go /dev/uinput virtual keyboard + mouse used on SteamOS
// to forward Steam Deck gamepad buttons, Left Stick, and Right Stick mouse/clicks
// directly into the fullscreen Ruffle window inside Gamescope (no root, no CGO).
type VirtualInput struct {
	mu      sync.Mutex
	f       *os.File
	held    map[uint16]bool
	mouseL  bool
	closed  bool
	keymap  map[string]uint16 // gamepad button name -> Linux KEY_* code
	keyHeld map[uint16]map[string]struct{}
}

// OpenVirtualInput creates a kernel virtual keyboard+mouse via /dev/uinput for the given Game.
func OpenVirtualInput(game Game) (*VirtualInput, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/uinput: %w", err)
	}

	ioctl := func(req, arg uintptr) error {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, arg)
		if errno != 0 {
			return errno
		}
		return nil
	}

	// Enable key + relative mouse movement events
	for _, ev := range []uintptr{evKey, evRel} {
		if err := ioctl(uiSetEvBit, ev); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("UI_SET_EVBIT(%d): %w", ev, err)
		}
	}
	for _, rel := range []uintptr{relX, relY} {
		if err := ioctl(uiSetRelBit, rel); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("UI_SET_RELBIT(%d): %w", rel, err)
		}
	}

	// Register mouse buttons + all supported keyboard keys
	if err := ioctl(uiSetKeyBit, btnLeft); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("UI_SET_KEYBIT(BTN_LEFT): %w", err)
	}
	if err := ioctl(uiSetKeyBit, btnRight); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("UI_SET_KEYBIT(BTN_RIGHT): %w", err)
	}
	for _, code := range allSupportedLinuxKeyCodes() {
		if err := ioctl(uiSetKeyBit, uintptr(code)); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("UI_SET_KEYBIT(%d): %w", code, err)
		}
	}

	var setup uinputSetup
	setup.ID = inputID{
		BusType: busVirtual,
		Vendor:  0x1d6b,
		Product: 0x0104,
		Version: 1,
	}
	copy(setup.Name[:], "DeckPal Flash Virtual Input")

	if err := ioctl(uiDevSetup, uintptr(unsafe.Pointer(&setup))); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("UI_DEV_SETUP: %w", err)
	}
	if err := ioctl(uiDevCreate, 0); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("UI_DEV_CREATE: %w", err)
	}

	km := make(map[string]uint16, len(game.Keymap))
	for _, b := range game.Keymap {
		if code, ok := linuxKeyCode(b.Key); ok {
			km[strings.ToLower(strings.TrimSpace(b.Gamepad))] = code
		}
	}

	return &VirtualInput{
		f:       f,
		held:    make(map[uint16]bool),
		keymap:  km,
		keyHeld: make(map[uint16]map[string]struct{}),
	}, nil
}

func (v *VirtualInput) writeEvents(events ...linuxInputEvent) {
	if v.closed || v.f == nil {
		return
	}
	buf := make([]byte, 0, len(events)*24)
	for _, ev := range events {
		var rec [24]byte
		binary.LittleEndian.PutUint64(rec[0:8], uint64(ev.Sec))
		binary.LittleEndian.PutUint64(rec[8:16], uint64(ev.Usec))
		binary.LittleEndian.PutUint16(rec[16:18], ev.Type)
		binary.LittleEndian.PutUint16(rec[18:20], ev.Code)
		binary.LittleEndian.PutUint32(rec[20:24], uint32(ev.Value))
		buf = append(buf, rec[:]...)
	}
	_, _ = v.f.Write(buf)
}

// SetButton updates a logical gamepad button (e.g. "dpad_right", "x", "a", "b")
// and emits the mapped Linux kernel keyboard event with reference-counted anti-double-release.
func (v *VirtualInput) SetButton(button string, pressed bool) {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return
	}

	btn := strings.ToLower(strings.TrimSpace(button))
	code, ok := v.keymap[btn]
	if !ok {
		return
	}

	sources := v.keyHeld[code]
	if sources == nil {
		sources = make(map[string]struct{})
		v.keyHeld[code] = sources
	}
	wasHeld := len(sources) > 0
	if pressed {
		sources[btn] = struct{}{}
	} else {
		delete(sources, btn)
	}
	isHeld := len(sources) > 0

	if isHeld != wasHeld {
		val := int32(0)
		if isHeld {
			val = 1
		}
		v.held[code] = isHeld
		v.writeEvents(
			linuxInputEvent{Type: evKey, Code: code, Value: val},
			linuxInputEvent{Type: evSyn, Code: synReport, Value: 0},
		)
	}
}

// MoveMouse moves the OS cursor relatively by (dx, dy) pixels.
func (v *VirtualInput) MoveMouse(dx, dy int32) {
	if v == nil || (dx == 0 && dy == 0) {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return
	}
	var evs []linuxInputEvent
	if dx != 0 {
		evs = append(evs, linuxInputEvent{Type: evRel, Code: relX, Value: dx})
	}
	if dy != 0 {
		evs = append(evs, linuxInputEvent{Type: evRel, Code: relY, Value: dy})
	}
	evs = append(evs, linuxInputEvent{Type: evSyn, Code: synReport, Value: 0})
	v.writeEvents(evs...)
}

// SetMouseLeft updates the virtual left mouse button state.
func (v *VirtualInput) SetMouseLeft(pressed bool) {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed || v.mouseL == pressed {
		return
	}
	v.mouseL = pressed
	val := int32(0)
	if pressed {
		val = 1
	}
	v.writeEvents(
		linuxInputEvent{Type: evKey, Code: btnLeft, Value: val},
		linuxInputEvent{Type: evSyn, Code: synReport, Value: 0},
	)
}

// Close releases all held keys/buttons and destroys the virtual uinput device.
func (v *VirtualInput) Close() {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return
	}

	var release []linuxInputEvent
	for code, isHeld := range v.held {
		if isHeld {
			release = append(release, linuxInputEvent{Type: evKey, Code: code, Value: 0})
		}
	}
	if v.mouseL {
		release = append(release, linuxInputEvent{Type: evKey, Code: btnLeft, Value: 0})
		v.mouseL = false
	}
	if len(release) > 0 {
		release = append(release, linuxInputEvent{Type: evSyn, Code: synReport, Value: 0})
		v.writeEvents(release...)
	}

	v.closed = true
	if v.f != nil {
		_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, v.f.Fd(), uiDevDestroy, 0)
		_ = v.f.Close()
		v.f = nil
	}
}
