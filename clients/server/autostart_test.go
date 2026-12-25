package server

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAutostartEntriesRunHeadlessServer(t *testing.T) {
	binary := filepath.Join(t.TempDir(), `IDIOS "Workspace"`)
	if unit := systemdServiceUnit(binary); !strings.Contains(unit, " serve --no-open") {
		t.Fatalf("systemd service should run headlessly: %q", unit)
	}
	if plist := launchAgentPlist(binary, filepath.Join(t.TempDir(), "server.log")); !strings.Contains(plist, "<string>--no-open</string>") {
		t.Fatalf("macOS LaunchAgent should run headlessly: %q", plist)
	}
	if script := windowsStartupScript(binary); !strings.Contains(script, " serve --no-open") {
		t.Fatalf("Windows startup script should run headlessly: %q", script)
	}
}
