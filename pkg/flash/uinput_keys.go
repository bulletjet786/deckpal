package flash

import "strings"

// linuxKeyCode maps a web/Flash key name to the standard Linux evdev KEY_* code
// from <linux/input-event-codes.h>.
func linuxKeyCode(key string) (uint16, bool) {
	if key == " " {
		return 57, true // KEY_SPACE
	}
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "escape", "esc":
		return 1, true
	case "1":
		return 2, true
	case "2":
		return 3, true
	case "3":
		return 4, true
	case "4":
		return 5, true
	case "5":
		return 6, true
	case "6":
		return 7, true
	case "7":
		return 8, true
	case "8":
		return 9, true
	case "9":
		return 10, true
	case "0":
		return 11, true
	case "q":
		return 16, true
	case "w":
		return 17, true
	case "e":
		return 18, true
	case "r":
		return 19, true
	case "t":
		return 20, true
	case "y":
		return 21, true
	case "u":
		return 22, true
	case "i":
		return 23, true
	case "o":
		return 24, true
	case "p":
		return 25, true
	case "enter", "return":
		return 28, true
	case "control", "ctrl", "leftctrl":
		return 29, true
	case "a":
		return 30, true
	case "s":
		return 31, true
	case "d":
		return 32, true
	case "f":
		return 33, true
	case "g":
		return 34, true
	case "h":
		return 35, true
	case "j":
		return 36, true
	case "k":
		return 37, true
	case "l":
		return 38, true
	case "shift", "leftshift":
		return 42, true
	case "z":
		return 44, true
	case "x":
		return 45, true
	case "c":
		return 46, true
	case "v":
		return 47, true
	case "b":
		return 48, true
	case "n":
		return 49, true
	case "m":
		return 50, true
	case "space":
		return 57, true
	case "arrowup", "up":
		return 103, true
	case "arrowleft", "left":
		return 105, true
	case "arrowright", "right":
		return 106, true
	case "arrowdown", "down":
		return 108, true
	default:
		return 0, false
	}
}

func allSupportedLinuxKeyCodes() []uint16 {
	return []uint16{
		1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11,
		16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 28, 29,
		30, 31, 32, 33, 34, 35, 36, 37, 38, 42,
		44, 45, 46, 47, 48, 49, 50, 57,
		103, 105, 106, 108,
	}
}
