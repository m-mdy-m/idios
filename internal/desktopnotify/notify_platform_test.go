package desktopnotify

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf16"
)

type lookupError string

func (e lookupError) Error() string { return string(e) }

func fakeLookPath(found map[string]string) func(string) (string, error) {
	return func(name string) (string, error) {
		path, ok := found[name]
		if !ok {
			return "", lookupError(name + " not found")
		}
		return path, nil
	}
}

func TestPlatformCommandPlans(t *testing.T) {
	tests := []struct {
		name       string
		goos       string
		paths      map[string]string
		wantPath   string
		wantPrefix []string
	}{
		{name: "linux", goos: "linux", paths: map[string]string{"notify-send": "/usr/bin/notify-send"}, wantPath: "/usr/bin/notify-send", wantPrefix: []string{"--app-name=IDIOS", "--icon=dialog-information"}},
		{name: "macOS", goos: "darwin", paths: map[string]string{"osascript": "/usr/bin/osascript"}, wantPath: "/usr/bin/osascript", wantPrefix: []string{"-e"}},
		{name: "windows", goos: "windows", paths: map[string]string{"powershell.exe": "C:/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"}, wantPath: "C:/Windows/System32/WindowsPowerShell/v1.0/powershell.exe", wantPrefix: []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-STA", "-EncodedCommand"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plan, err := buildCommandPlan(test.goos, "IDIOS title", "Body text", "", fakeLookPath(test.paths))
			if err != nil {
				t.Fatal(err)
			}
			if plan.path != test.wantPath {
				t.Fatalf("command path = %q, want %q", plan.path, test.wantPath)
			}
			if len(plan.args) < len(test.wantPrefix) {
				t.Fatalf("args = %#v, want prefix %#v", plan.args, test.wantPrefix)
			}
			for i, want := range test.wantPrefix {
				if plan.args[i] != want {
					t.Fatalf("args[%d] = %q, want %q", i, plan.args[i], want)
				}
			}
			if test.goos == "linux" && (plan.args[2] != "IDIOS title" || plan.args[3] != "Body text") {
				t.Fatalf("Linux payload arguments = %#v", plan.args)
			}
			if test.goos == "darwin" && !strings.Contains(plan.args[1], "IDIOS title") {
				t.Fatalf("macOS AppleScript did not include title: %#v", plan.args)
			}
		})
	}
}

func decodePowerShell(t *testing.T, encoded string) string {
	t.Helper()
	bytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if len(bytes)%2 != 0 {
		t.Fatalf("UTF-16LE payload has odd byte count: %d", len(bytes))
	}
	units := make([]uint16, len(bytes)/2)
	for i := range units {
		units[i] = uint16(bytes[i*2]) | uint16(bytes[i*2+1])<<8
	}
	return string(utf16.Decode(units))
}

func TestWindowsCommandEncodesPowerShellAsUTF16LEAndRestrictsActions(t *testing.T) {
	lookup := fakeLookPath(map[string]string{"powershell.exe": "powershell.exe"})
	plan, err := buildCommandPlan("windows", "IDIOS", "A reminder", "http://127.0.0.1:43170/plans", lookup)
	if err != nil {
		t.Fatal(err)
	}
	script := decodePowerShell(t, plan.args[len(plan.args)-1])
	for _, expected := range []string{"ToastNotificationManager", "ToastGeneric", "ms-winsoundevent:Notification.Default", "IDIOS.Desktop"} {
		if !strings.Contains(script, expected) {
			t.Fatalf("Windows toast script missing %q: %s", expected, script)
		}
	}
	// The toast intentionally contains no click-action payload: IDIOS inbox entries
	// remain actionable, while the OS banner is a native informational notification.
	for _, forbidden := range []string{"127.0.0.1:43170", "example.com", "NotifyIcon", "ShowBalloonTip"} {
		if strings.Contains(script, forbidden) {
			t.Fatalf("Windows toast unexpectedly contains legacy or unhandled action data %q: %s", forbidden, script)
		}
	}

	external, err := buildCommandPlan("windows", "IDIOS", "A reminder", "https://example.com/", lookup)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(decodePowerShell(t, external.args[len(external.args)-1]), "example.com") {
		t.Fatal("external action URL must not be embedded in the PowerShell notification")
	}
}

func TestWindowsFallsBackToPowerShellCommandName(t *testing.T) {
	plan, err := buildCommandPlan("windows", "Title", "Body", "", fakeLookPath(map[string]string{"powershell": "powershell"}))
	if err != nil || plan.path != "powershell" {
		t.Fatalf("fallback command plan = %#v, %v", plan, err)
	}
}

func TestPlatformCommandPlansReportMissingAdapters(t *testing.T) {
	_, err := buildCommandPlan("linux", "Title", "Body", "", fakeLookPath(nil))
	if err == nil || !strings.Contains(err.Error(), "notify-send") {
		t.Fatalf("missing Linux adapter error = %v", err)
	}
	_, err = buildCommandPlan("darwin", "Title", "Body", "", fakeLookPath(nil))
	if err == nil || !strings.Contains(err.Error(), "osascript") {
		t.Fatalf("missing macOS adapter error = %v", err)
	}
	_, err = buildCommandPlan("windows", "Title", "Body", "", fakeLookPath(nil))
	if err == nil || !strings.Contains(err.Error(), "PowerShell") {
		t.Fatalf("missing Windows adapter error = %v", err)
	}
}

func TestUnknownOSReturnsExplicitError(t *testing.T) {
	_, err := buildCommandPlan("freebsd", "Title", "Body", "", fakeLookPath(nil))
	if err == nil || !strings.Contains(err.Error(), "freebsd") {
		t.Fatalf("unsupported OS error = %v", err)
	}
}

func TestAppleScriptEscapesQuotesAndBackslashesExactlyOnce(t *testing.T) {
	input := `C:\temp "quoted"`
	got := escapeAppleScript(input)
	want := `C:\\temp \"quoted\"`
	if got != want {
		t.Fatalf("escapeAppleScript(%q) = %q, want %q", input, got, want)
	}
}

func TestMacOSCommandPlanPreservesQuotedNotificationText(t *testing.T) {
	plan, err := buildCommandPlan("darwin", `IDIOS "Desk"`, `A "quoted" reminder`, "", fakeLookPath(map[string]string{"osascript": "/usr/bin/osascript"}))
	if err != nil {
		t.Fatal(err)
	}
	script := plan.args[1]
	expected := []string{
		"display notification \"A \\\"quoted\\\" reminder\"",
		"with title \"IDIOS \\\"Desk\\\"\"",
	}
	for _, snippet := range expected {
		if !strings.Contains(script, snippet) {
			t.Fatalf("AppleScript %q does not contain properly escaped %q", script, snippet)
		}
	}
}
