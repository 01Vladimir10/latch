package platform

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestMain doubles as the victim process for TestHardenBlocksMemoryAccess.
func TestMain(m *testing.M) {
	switch os.Getenv("LATCH_VICTIM") {
	case "hardened":
		if err := Harden(); err != nil {
			os.Stdout.WriteString(err.Error() + "\n")
			os.Exit(1)
		}
		fallthrough
	case "plain":
		os.Stdout.WriteString("ready\n")
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestHardenBlocksMemoryAccess(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"plain", "hardened"} {
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), "LATCH_VICTIM="+mode)
		in, _ := cmd.StdinPipe()
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if line, _ := bufio.NewReader(out).ReadString('\n'); line != "ready\n" {
			t.Fatalf("%s: %q", mode, line)
		}
		for name, access := range map[string]uint32{
			"read memory": windows.PROCESS_VM_READ, "write memory": windows.PROCESS_VM_WRITE,
			"create thread": windows.PROCESS_CREATE_THREAD, "duplicate handles": windows.PROCESS_DUP_HANDLE,
			"change permissions": windows.WRITE_DAC,
		} {
			h, err := windows.OpenProcess(access, false, uint32(cmd.Process.Pid))
			if err == nil {
				windows.CloseHandle(h)
			}
			if allowed := err == nil; allowed != (mode == "plain") {
				t.Errorf("%s process: %s allowed=%v (%v)", mode, name, allowed, err)
			}
		}
		in.Close()
		cmd.Wait()
	}
}

func TestShellLifecycle(t *testing.T) {
	s, err := StartShell("LatchTest", Events{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetHotkey(""); err != nil {
		t.Error(err)
	}
	s.Close()
	if err := s.invoke(func() {}); err == nil {
		t.Error("invoke succeeded after Close")
	}
}

func TestIdleTime(t *testing.T) {
	if d := IdleTime(); d < 0 || d > 60*24*time.Hour {
		t.Errorf("got %v", d)
	}
}

func TestClearWebViewOverrides(t *testing.T) {
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--remote-debugging-port=1")
	t.Setenv("WebView2_User_Data_Folder", "x")
	ClearWebViewOverrides()
	if os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") != "" || os.Getenv("WEBVIEW2_USER_DATA_FOLDER") != "" {
		t.Error("overrides survived")
	}
}

// Replaces the clipboard of whoever runs it, so it is opt-in.
func TestClipboard(t *testing.T) {
	if os.Getenv("LATCH_TEST_CLIPBOARD") == "" {
		t.Skip("set LATCH_TEST_CLIPBOARD=1 to run")
	}
	s, err := StartShell("LatchTest", Events{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	read := func() string {
		b, _ := exec.Command("powershell", "-NoProfile", "-Command", "Get-Clipboard").Output()
		return string(b)
	}
	first, err := s.CopySecret("123456")
	if err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "123456\r\n" {
		t.Errorf("clipboard holds %q", got)
	}
	second, err := s.CopySecret("654321")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ClearClipboard(first); err != nil {
		t.Error(err)
	}
	if got := read(); got != "654321\r\n" {
		t.Errorf("a stale token cleared newer content: %q", got)
	}
	if err := s.ClearClipboard(second); err != nil {
		t.Error(err)
	}
	if got := read(); got != "" && got != "\r\n" {
		t.Errorf("not cleared: %q", got)
	}
}
