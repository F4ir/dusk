package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestVerhuisdoos(t *testing.T) {
	p := Profile{App: "Dusk", Version: "t", Created: "2026-12-19", Apps: []string{"Valve.Steam"}, Tweaks: []string{"wol"}, Settings: json.RawMessage(`{"wol":[{"name":"NAS","mac":"00-11-32-7D-7A-FF"}]}`)}
	data, err := packProfile(p, true)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	q, err := unpackProfile(data, dir)
	if err != nil || q.Apps[0] != "Valve.Steam" || q.Tweaks[0] != "wol" || string(q.Settings) == "" {
		t.Fatalf("%v %+v", err, q)
	}
	// oud formaat (alleen json) werkt nog
	old, _ := json.Marshal(Profile{App: "Dusk", Apps: []string{"Git.Git"}})
	if r, err := unpackProfile(old, dir); err != nil || r.Apps[0] != "Git.Git" {
		t.Fatal("oud formaat", err)
	}
	if _, err := unpackProfile([]byte("onzin"), dir); err == nil {
		t.Fatal("onzin geaccepteerd")
	}
	if _, err := os.Stat(filepath.Join(dir, "wifi")); err != nil {
		t.Fatal("wifi-map")
	}
}
