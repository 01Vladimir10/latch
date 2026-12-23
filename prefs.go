package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"latch/internal/platform"
)

// Prefs are the settings needed before the vault is unlocked. They are stored
// unencrypted, so nothing security-relevant may live here.
type Prefs struct {
	Theme         string `json:"theme"`  // "system", "light" or "dark"
	Hotkey        string `json:"hotkey"` // key of platform.Hotkeys, or ""
	KeepInTray    bool   `json:"keepInTray"`
	HideAfterCopy bool   `json:"hideAfterCopy"`
}

func defaultPrefs() Prefs {
	return Prefs{Theme: "system", Hotkey: "alt+shift+o", KeepInTray: true, HideAfterCopy: true}
}

func (p *Prefs) normalize() {
	if p.Theme != "light" && p.Theme != "dark" {
		p.Theme = "system"
	}
	if _, ok := platform.Hotkeys[p.Hotkey]; !ok {
		p.Hotkey = ""
	}
}

func loadPrefs(path string) Prefs {
	p := defaultPrefs()
	if b, err := os.ReadFile(path); err == nil && len(b) < 64<<10 {
		if json.Unmarshal(b, &p) != nil {
			p = defaultPrefs()
		}
	}
	p.normalize()
	return p
}

func savePrefs(path string, p Prefs) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}
