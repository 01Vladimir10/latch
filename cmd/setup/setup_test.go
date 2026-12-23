//go:build windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"

	"latch/internal/platform"
)

// The test binary doubles as an installed app that keeps running.
func TestMain(m *testing.M) {
	if strings.EqualFold(filepath.Base(os.Args[0]), "Latch.exe") {
		if os.Getenv("LATCH_TEST_SHELL") != "" {
			if _, err := platform.StartShell("LatchSetupTest", platform.Events{}); err != nil {
				os.Exit(9)
			}
		}
		time.Sleep(time.Minute)
		return
	}
	os.Exit(m.Run())
}

func newPlace(t *testing.T) place {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Ünï 用户 name")
	p := testPlace(root)
	t.Chdir(".") // uninstall changes it; this restores it before cleanup
	for _, dir := range []string{root, p.webCache, p.vault} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, k := range []string{p.uninstallKey, p.runKey, testKey} {
			registry.DeleteKey(registry.CURRENT_USER, k)
		}
	})
	return p
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func value(key, name string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(name)
	return v
}

func TestInstallUpdateUninstall(t *testing.T) {
	p := newPlace(t)
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := install(p, self, []byte("uninstaller"), "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p.app()); !bytes.Equal(got, self) {
		t.Fatal("the installed app differs from the payload")
	}
	if got := value(p.uninstallKey, "UninstallString"); got != `"`+p.uninstaller()+`"` {
		t.Errorf("UninstallString = %s", got)
	}
	cmd := exec.Command("powershell", "-NoProfile", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; $f=(New-Object -ComObject Shell.Application).Namespace($env:D).ParseName($env:N).GetLink; $f.Path+'|'+$f.WorkingDirectory")
	cmd.Env = append(os.Environ(), "D="+filepath.Dir(p.shortcut), "N="+filepath.Base(p.shortcut))
	if out, err := cmd.CombinedOutput(); strings.TrimSpace(string(out)) != p.app()+"|"+p.dir {
		t.Errorf("shortcut points to %q (%v)", out, err)
	}

	// Update while it runs, next to another copy that must survive.
	running := exec.Command(p.app())
	other := filepath.Join(t.TempDir(), "Latch.exe")
	if err := os.WriteFile(other, self, 0o755); err != nil {
		t.Fatal(err)
	}
	bystander := exec.Command(other)
	for _, c := range []*exec.Cmd{running, bystander} {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { bystander.Process.Kill(); bystander.Wait() }()
	if err := install(p, []byte("new version"), []byte("uninstaller 2"), "1.1.0"); err != nil {
		t.Fatal(err)
	}
	running.Wait()
	if got, _ := os.ReadFile(p.app()); string(got) != "new version" {
		t.Error("not updated")
	}
	if got := value(p.uninstallKey, "DisplayVersion"); got != "1.1.0" {
		t.Errorf("DisplayVersion = %q", got)
	}
	if files, _ := os.ReadDir(p.dir); len(files) != 2 {
		t.Errorf("leftovers in the program folder: %v", files)
	}

	vault := filepath.Join(p.vault, "vault.latch")
	write(t, vault, "secret")
	write(t, filepath.Join(p.webCache, "cache"), "x")
	k, _, err := registry.CreateKey(registry.CURRENT_USER, p.runKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	k.SetStringValue(runValue, `"`+p.app()+`" --hidden`)
	k.SetStringValue("Other", "keep")
	k.Close()

	if err := uninstall(p); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{p.dir, p.shortcut, filepath.Dir(p.webCache)} {
		if exists(gone) {
			t.Errorf("%s is still there", gone)
		}
	}
	if value(p.uninstallKey, "DisplayName") != "" || value(p.runKey, runValue) != "" {
		t.Error("registry entries are still there")
	}
	if value(p.runKey, "Other") != "keep" {
		t.Error("removed another program's startup entry")
	}
	if got, _ := os.ReadFile(vault); string(got) != "secret" {
		t.Error("the vault was touched")
	}
	if p := bystander.ProcessState; p != nil {
		t.Error("another copy of the app was stopped")
	}
	if err := uninstall(p); err != nil {
		t.Errorf("uninstalling twice: %v", err)
	}
}

func TestInstallClosesCopiesFromElsewhere(t *testing.T) {
	p := newPlace(t)
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	portable := filepath.Join(t.TempDir(), "Latch.exe")
	if err := os.WriteFile(portable, self, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(portable)
	cmd.Env = append(os.Environ(), "LATCH_TEST_SHELL=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	for i := 0; nextWindow(p.shellClass, 0) == 0; i++ {
		if i > 100 {
			t.Fatal("the running copy has no window")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := install(p, []byte("app"), []byte("uninstaller"), "1.0.0"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Error("the other copy still runs")
	}
}

func TestUninstallKeepsUnknownFiles(t *testing.T) {
	p := newPlace(t)
	if err := install(p, []byte("app"), []byte("uninstaller"), "1.0.0"); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(p.dir, "my backup.latch")
	write(t, mine, "x")
	if err := uninstall(p); err != nil {
		t.Fatal(err)
	}
	if !exists(mine) || exists(p.app()) {
		t.Error("uninstall must remove its own files only")
	}
}

func TestIncompleteSetupChangesNothing(t *testing.T) {
	p := newPlace(t)
	if install(p, nil, nil, "1.0.0") == nil || exists(p.dir) {
		t.Error("an empty payload was installed")
	}
}
