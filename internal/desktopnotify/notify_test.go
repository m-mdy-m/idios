package desktopnotify

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestCompactCollapsesWhitespaceAndTruncatesUnicode(t *testing.T) {
	if got := compact("  hello\n\tworld  ", 20); got != "hello world" {
		t.Fatalf("compact whitespace = %q", got)
	}
	got := compact(strings.Repeat("ک", 5), 4)
	if got != "ککک…" {
		t.Fatalf("compact unicode truncation = %q, want %q", got, "ککک…")
	}
}

func TestPowerShellEscapingDoublesSingleQuotes(t *testing.T) {
	if got := escapePowerShell("don't 'break'"); got != "don''t ''break''" {
		t.Fatalf("PowerShell escaping = %q", got)
	}
}

func TestUTF16LEEncoding(t *testing.T) {
	got := utf16LE("A")
	if len(got) != 2 || got[0] != 0x41 || got[1] != 0x00 {
		t.Fatalf("UTF-16LE encoding = %v, want [65 0]", got)
	}
}

func TestWindowsNotificationsUseNativeToastAndSystemSound(t *testing.T) {
	plan, err := buildCommandPlan("windows", "Build finished", "Your task is ready.", "", func(name string) (string, error) {
		if name == "powershell.exe" {
			return "powershell.exe", nil
		}
		return "", fmt.Errorf("unexpected executable %s", name)
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.path != "powershell.exe" {
		t.Fatalf("PowerShell path = %q", plan.path)
	}
	if len(plan.args) == 0 {
		t.Fatal("missing encoded PowerShell command")
	}
	raw, err := base64.StdEncoding.DecodeString(plan.args[len(plan.args)-1])
	if err != nil {
		t.Fatal(err)
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	script := string(utf16.Decode(units))
	for _, expected := range []string{
		"ToastNotificationManager",
		"IDIOS.Desktop",
		"ms-winsoundevent:Notification.Default",
		"ToastGeneric",
	} {
		if !strings.Contains(script, expected) {
			t.Fatalf("Windows toast script is missing %q", expected)
		}
	}
	if strings.Contains(script, "NotifyIcon") || strings.Contains(script, "ShowBalloonTip") {
		t.Fatal("Windows must not fall back to the legacy tray balloon API")
	}
}

func TestWindowsToastContentIsXMLQuoted(t *testing.T) {
	plan, err := buildCommandPlan("windows", "Build <done> & safe", "Use 'quotes' & <tags>.", "", func(string) (string, error) {
		return "powershell.exe", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(plan.args[len(plan.args)-1])
	if err != nil {
		t.Fatal(err)
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	script := string(utf16.Decode(units))
	if !strings.Contains(script, "Build &lt;done&gt; &amp; safe") || !strings.Contains(script, "Use &#39;quotes&#39; &amp; &lt;tags&gt;.") {
		t.Fatalf("toast XML did not safely escape user content: %s", script)
	}
}
