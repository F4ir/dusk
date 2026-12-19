package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Profile = de verhuisdoos: je apps, tweaks, Dusk-instellingen, achtergrond en (als je wilt) wifi-netwerken.
// Het .dusk-bestand is een zip met profile.json (oude .dusk-bestanden zijn alleen json: die werken ook nog).
type Profile struct {
	App       string          `json:"app"`
	Version   string          `json:"version"`
	Created   string          `json:"created"`
	Apps      []string        `json:"apps"`   // winget-ID's uit de lijst van Dusk
	Tweaks    []string        `json:"tweaks"` // tweaks die aan staan
	Settings  json.RawMessage `json:"settings,omitempty"`
	Wallpaper string          `json:"wallpaper,omitempty"` // bestandsnaam in de zip
	WiFi      []string        `json:"wifi,omitempty"`      // namen van wifi-netwerken
	WiFiKeys  bool            `json:"wifiKeys,omitempty"`  // met wachtwoorden
}

// ExportProfile maakt de verhuisdoos. settings = Dusk-instellingen uit de app, wifi = wifi-netwerken meenemen.
func (a *App) ExportProfile(settings string, wifi bool) (string, error) {
	p := Profile{App: "Dusk", Version: version, Created: time.Now().Format("2006-01-02")}
	a.mu.Lock()
	st := a.last
	a.mu.Unlock()
	if st == nil {
		st, _ = scanApps()
	}
	for _, c := range catalog {
		if st[c.ID].Installed && c.Cat != "oem" && webApps[c.ID] == "" {
			p.Apps = append(p.Apps, c.ID)
		}
	}
	for _, t := range tweaks {
		if tweakState(t) {
			p.Tweaks = append(p.Tweaks, t.ID)
		}
	}
	if json.Valid([]byte(settings)) {
		p.Settings = json.RawMessage(settings)
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: "Dusk-verhuisdoos-" + time.Now().Format("2006-01-02") + ".dusk",
		Filters:         []runtime.FileFilter{{DisplayName: "Dusk (*.dusk)", Pattern: "*.dusk"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	data, err := packProfile(p, wifi)
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o600)
}

// packProfile maakt de zip (los van het opslaan-venster, zodat het ook te testen is).
func packProfile(p Profile, wifi bool) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if wp := currentWallpaper(); wp != "" {
		if f, err := os.Open(wp); err == nil {
			name := "wallpaper" + strings.ToLower(filepath.Ext(wp))
			if w, err := zw.Create(name); err == nil && copyLimited(w, f, 60<<20) == nil {
				p.Wallpaper = name
			}
			f.Close()
		}
	}
	if wifi {
		files, withKeys := exportWiFi()
		for name, data := range files {
			if w, err := zw.Create("wifi/" + name + ".xml"); err == nil {
				w.Write(data)
				p.WiFi = append(p.WiFi, name)
			}
		}
		p.WiFiKeys = withKeys
	}
	w, _ := zw.Create("profile.json")
	b, _ := json.MarshalIndent(p, "", "  ")
	w.Write(b)
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func copyLimited(w io.Writer, r io.Reader, max int64) error {
	n, err := io.Copy(w, io.LimitReader(r, max+1))
	if err == nil && n > max {
		return os.ErrInvalid
	}
	return err
}

// importDir: hier worden achtergrond en wifi uit de laatst geopende verhuisdoos neergezet.
func importDir() string {
	d := filepath.Join(userDataPath(), "verhuisdoos")
	os.RemoveAll(d)
	os.MkdirAll(filepath.Join(d, "wifi"), 0o700)
	return d
}

// ImportProfile laat je een .dusk-bestand kiezen en geeft de inhoud terug (de app laat eerst zien wat er gebeurt).
func (a *App) ImportProfile() (*Profile, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Filters: []runtime.FileFilter{{DisplayName: "Dusk (*.dusk)", Pattern: "*.dusk"}},
	})
	if err != nil || path == "" {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return unpackProfile(b, importDir())
}

// unpackProfile leest een .dusk (zip of oud json) en zet achtergrond/wifi in dir.
func unpackProfile(b []byte, dir string) (*Profile, error) {
	var p Profile
	if !bytes.HasPrefix(b, []byte("PK")) { // oud formaat: alleen json
		if err := json.Unmarshal(b, &p); err != nil || p.App != "Dusk" {
			return nil, os.ErrInvalid
		}
		return &p, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, os.ErrInvalid
	}
	os.MkdirAll(filepath.Join(dir, "wifi"), 0o700)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(rc, 64<<20))
		rc.Close()
		name := filepath.ToSlash(f.Name)
		switch {
		case name == "profile.json":
			json.Unmarshal(data, &p)
		case strings.HasPrefix(name, "wallpaper."):
			os.WriteFile(filepath.Join(dir, filepath.Base(name)), data, 0o600)
		case strings.HasPrefix(name, "wifi/") && strings.HasSuffix(name, ".xml") && !strings.Contains(name[5:], "/"):
			os.WriteFile(filepath.Join(dir, "wifi", filepath.Base(name)), data, 0o600)
		}
	}
	if p.App != "Dusk" {
		return nil, os.ErrInvalid
	}
	return &p, nil
}

// ApplyExtras zet achtergrond en/of wifi-netwerken uit de geopende verhuisdoos op deze pc.
func (a *App) ApplyExtras(wallpaper, wifi bool) map[string]any {
	res := map[string]any{}
	dir := filepath.Join(userDataPath(), "verhuisdoos")
	if wallpaper {
		m, _ := filepath.Glob(filepath.Join(dir, "wallpaper.*"))
		if len(m) > 0 {
			dst := filepath.Join(userDataPath(), "achtergrond"+filepath.Ext(m[0]))
			if b, err := os.ReadFile(m[0]); err == nil && os.WriteFile(dst, b, 0o644) == nil {
				res["wallpaper"] = setWallpaper(dst) == nil
			}
		}
	}
	if wifi {
		m, _ := filepath.Glob(filepath.Join(dir, "wifi", "*.xml"))
		ok := 0
		for _, f := range m {
			if importWiFi(f) == nil {
				ok++
			}
		}
		res["wifi"] = ok
	}
	os.RemoveAll(dir) // wachtwoorden niet laten slingeren
	return res
}
