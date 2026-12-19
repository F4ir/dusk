//go:build windows

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func currentWallpaper() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\Desktop`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	p, _, err := k.GetStringValue("WallPaper")
	if err != nil || p == "" {
		return ""
	}
	if _, err := os.Stat(p); err != nil {
		// Windows bewaart soms alleen een kopie
		p = filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Themes\TranscodedWallpaper`)
		if _, err := os.Stat(p); err != nil {
			return ""
		}
	}
	return p
}

var procSPI = windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW")

func setWallpaper(path string) error {
	p, _ := windows.UTF16PtrFromString(path)
	r, _, err := procSPI.Call(0x0014, 0, uintptr(unsafe.Pointer(p)), 0x01|0x02) // SPI_SETDESKWALLPAPER, ini + broadcast
	if r == 0 {
		return err
	}
	return nil
}

var (
	reWiFiFile = regexp.MustCompile(`[^A-Za-z0-9 ._-]`)
	reWiFiName = regexp.MustCompile(`<name>([^<]+)</name>`)
)

// exportWiFi: alle wifi-profielen als xml. Met admin staan de wachtwoorden erin (key=clear).
func exportWiFi() (map[string][]byte, bool) {
	tmp, err := os.MkdirTemp("", "dusk-wifi-*")
	if err != nil {
		return nil, false
	}
	defer os.RemoveAll(tmp)
	args := []string{"netsh", "wlan", "export", "profile", "folder=" + tmp}
	if isAdmin() {
		args = append(args, "key=clear")
	}
	runOut(args)
	out := map[string][]byte{}
	m, _ := filepath.Glob(filepath.Join(tmp, "*.xml"))
	keys := false
	for _, f := range m {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(f), ".xml")
		if m := reWiFiName.FindSubmatch(b); m != nil { // de echte netwerknaam uit het profiel
			name = string(m[1])
		}
		if strings.Contains(string(b), "<keyMaterial>") {
			keys = true
		}
		out[reWiFiFile.ReplaceAllString(name, "_")] = b
	}
	return out, keys
}

func importWiFi(file string) error {
	_, err := runOut([]string{"netsh", "wlan", "add", "profile", "filename=" + file, "user=current"})
	return err
}
