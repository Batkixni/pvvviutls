//go:build !windows

package windows

import "github.com/egoist/mygo"

func hitTestWindowUnderCursor(candidates map[WindowID]*mygo.Window) (winID WindowID, dipX, dipY, dipW, dipH float32, ok bool) {
	return "", 0, 0, 0, 0, false
}
