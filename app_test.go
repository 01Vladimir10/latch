package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestShouldAutoLock(t *testing.T) {
	const m = time.Minute
	for _, tc := range []struct {
		limit      int
		idle, open time.Duration
		want       bool
	}{
		{10, 9 * m, 60 * m, false},
		{10, 10 * m, 60 * m, true},
		{10, 60 * m, 1 * m, false}, // just unlocked on an idle computer
		{10, 60 * m, 10 * m, true},
		{0, 9999 * m, 9999 * m, false}, // never
	} {
		if got := shouldAutoLock(tc.limit, tc.idle, tc.open); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}

func TestPasswordRules(t *testing.T) {
	a := newApp(t.TempDir())
	for _, weak := range []string{"", "short", "password1234", "aaaaaaaaaaaaaaaa", "qwertyuiopas", "latchlatchlatch", "123456789012"} {
		if s := a.PasswordStrength(weak); s.OK || s.Hint == "" {
			t.Errorf("%q: %+v", weak, s)
		}
	}
	for _, good := range []string{"violet anchor monsoon ledger", "x9$Kq!vR2#mZ7p"} {
		if s := a.PasswordStrength(good); !s.OK {
			t.Errorf("%q: %+v", good, s)
		}
	}
}

func TestPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "preferences.json")
	if p := loadPrefs(path); p != defaultPrefs() {
		t.Errorf("missing file: %+v", p)
	}
	want := Prefs{Theme: "dark", Hotkey: "ctrl+alt+space", KeepInTray: false, HideAfterCopy: true}
	if err := savePrefs(path, want); err != nil {
		t.Fatal(err)
	}
	if p := loadPrefs(path); p != want {
		t.Errorf("got %+v", p)
	}
	bad := Prefs{Theme: "<script>", Hotkey: "ctrl+c"}
	bad.normalize()
	if bad.Theme != "system" || bad.Hotkey != "" {
		t.Errorf("got %+v", bad)
	}
}
