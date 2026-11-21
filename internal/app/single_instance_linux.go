//go:build linux && !android

package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// acquireSingleInstance ensures only one Mirage GUI window runs per Linux user
// session. If another instance already holds the lock, it activates/restores
// the existing window and returns ok=false.
func acquireSingleInstance() (release func(), ok bool) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, fmt.Sprintf("mirage-%d.lock", os.Getuid()))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		pid := readLockPID(f)
		_ = f.Close()
		focusExistingLinuxWindow(pid)
		return func() {}, false
	}
	_ = f.Truncate(0)
	_, _ = f.Seek(0, 0)
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true
}

func readLockPID(f *os.File) int {
	buf := make([]byte, 32)
	n, _ := f.ReadAt(buf, 0)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	return pid
}

func focusExistingLinuxWindow(pid int) {
	if hyprctl, err := exec.LookPath("hyprctl"); err == nil {
		if focusHyprlandWindow(hyprctl, pid) {
			return
		}
		_ = exec.Command(hyprctl, "dispatch", "focuswindow", "class:^(mirage|Mirage)$").Run()
		return
	}
	if wmctrl, err := exec.LookPath("wmctrl"); err == nil {
		_ = exec.Command(wmctrl, "-xa", "mirage").Run()
	}
}

func focusHyprlandWindow(hyprctl string, pid int) bool {
	out, err := exec.Command(hyprctl, "-j", "clients").Output()
	if err != nil {
		return false
	}
	var clients []struct {
		Address   string `json:"address"`
		Class     string `json:"class"`
		PID       int    `json:"pid"`
		Floating  bool   `json:"floating"`
		Workspace struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"workspace"`
	}
	if json.Unmarshal(out, &clients) != nil {
		return false
	}
	target := -1
	for i, c := range clients {
		if pid > 0 && c.PID == pid {
			target = i
			break
		}
		if target < 0 && strings.EqualFold(c.Class, "mirage") {
			target = i
		}
	}
	if target < 0 {
		return false
	}
	win := clients[target]
	// If minimized to a special workspace (e.g. special:minimized), move it
	// back to the currently active workspace before focusing.
	if win.Workspace.ID < 0 || strings.HasPrefix(win.Workspace.Name, "special:") {
		if wsOut, err := exec.Command(hyprctl, "-j", "activeworkspace").Output(); err == nil {
			var active struct {
				ID int `json:"id"`
			}
			if json.Unmarshal(wsOut, &active) == nil && active.ID > 0 {
				_ = exec.Command(hyprctl, "dispatch", "movetoworkspace", fmt.Sprintf("%d,address:%s", active.ID, win.Address)).Run()
			}
		}
	}
	_ = exec.Command(hyprctl, "dispatch", "focuswindow", "address:"+win.Address).Run()
	if win.Floating {
		_ = exec.Command(hyprctl, "dispatch", "alterzorder", "top,address:"+win.Address).Run()
	}
	return true
}
