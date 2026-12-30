//go:build !linux

package flash

import "fmt"

// VirtualInput is a no-op stub on non-Linux platforms (macOS uses the browser WASM player).
type VirtualInput struct{}

func OpenVirtualInput(_ Game) (*VirtualInput, error) {
	return nil, fmt.Errorf("uinput virtual input is only available on Linux")
}

func (v *VirtualInput) SetButton(_ string, _ bool) {}
func (v *VirtualInput) MoveMouse(_, _ int32)       {}
func (v *VirtualInput) SetMouseLeft(_ bool)        {}
func (v *VirtualInput) Close()                     {}
