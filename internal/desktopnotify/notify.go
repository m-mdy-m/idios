// Package desktopnotify delivers a short native desktop notification where supported.
// IDIOS still records the message in its own inbox if the operating-system delivery fails.
package desktopnotify

import (
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
)

type commandPlan struct {
	path string
	args []string
}

// Send attempts a platform-native notification. It never invokes a shell on Unix-like systems.
func Send(ctx context.Context, title, body string) error {
	return SendWithAction(ctx, title, body, "")
}

// SendWithAction carries a local follow-up URL for platform adapters that support click actions.
// Windows Shell toasts are intentionally informational for now; actionURL is not activated there.
// Open the corresponding durable IDIOS inbox entry to follow its action.
func SendWithAction(ctx context.Context, title, body, actionURL string) error {
	title = compact(title, 100)
	body = compact(body, 400)
	if title == "" {
		title = "IDIOS"
	}
	if body == "" {
		body = "You have a new notification."
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	plan, err := buildCommandPlan(runtime.GOOS, title, body, actionURL, exec.LookPath)
	if err != nil {
		return err
	}
	return run(ctx, plan.path, plan.args...)
}

// buildCommandPlan creates the exact native adapter invocation without executing it. Keeping this
// deterministic lets CI verify Windows, macOS, and Linux command construction from any host.
func buildCommandPlan(goos, title, body, actionURL string, lookPath func(string) (string, error)) (commandPlan, error) {
	switch goos {
	case "linux":
		path, err := lookPath("notify-send")
		if err != nil {
			return commandPlan{}, fmt.Errorf("no supported Linux notification command found (install notify-send/libnotify)")
		}
		return commandPlan{path: path, args: []string{"--app-name=IDIOS", "--icon=dialog-information", title, body}}, nil
	case "darwin":
		path, err := lookPath("osascript")
		if err != nil {
			return commandPlan{}, fmt.Errorf("osascript is unavailable: %w", err)
		}
		script := `display notification "` + escapeAppleScript(body) + `" with title "` + escapeAppleScript(title) + `"`
		return commandPlan{path: path, args: []string{"-e", script}}, nil
	case "windows":
		path, err := lookPath("powershell.exe")
		if err != nil {
			path, err = lookPath("powershell")
			if err != nil {
				return commandPlan{}, fmt.Errorf("PowerShell is unavailable for Windows desktop notification: %w", err)
			}
		}
		// Use the Windows Shell toast API rather than the legacy WinForms tray balloon.
		// The installer registers this exact AppUserModelID on IDIOS's Start Menu shortcut.
		const appUserModelID = "IDIOS.Desktop"
		toastXML := "<toast><visual><binding template=\"ToastGeneric\"><text>" +
			html.EscapeString(title) + "</text><text>" + html.EscapeString(body) +
			"</text></binding></visual><audio src=\"ms-winsoundevent:Notification.Default\" /></toast>"
		script := "$ErrorActionPreference='Stop'; " +
			"$null=[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType=WindowsRuntime]; " +
			"$null=[Windows.UI.Notifications.ToastNotification, Windows.UI.Notifications, ContentType=WindowsRuntime]; " +
			"$null=[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType=WindowsRuntime]; " +
			"$xml=New-Object Windows.Data.Xml.Dom.XmlDocument; $xml.LoadXml('" + escapePowerShell(toastXML) + "'); " +
			"$toast=[Windows.UI.Notifications.ToastNotification]::new($xml); " +
			"[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('" + appUserModelID + "').Show($toast)"
		encoded := base64.StdEncoding.EncodeToString(utf16LE(script))
		return commandPlan{path: path, args: []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-STA", "-EncodedCommand", encoded}}, nil
	default:
		return commandPlan{}, fmt.Errorf("desktop notifications are not implemented for %s", goos)
	}
}

func run(ctx context.Context, path string, args ...string) error {
	cmd := exec.CommandContext(ctx, path, args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			return fmt.Errorf("%s failed: %w", path, err)
		}
		return fmt.Errorf("%s failed: %w: %s", path, err, compact(message, 240))
	}
	return nil
}

func escapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `"`, `\"`)
}

func escapePowerShell(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func utf16LE(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, len(units)*2)
	for i, unit := range units {
		out[i*2] = byte(unit)
		out[i*2+1] = byte(unit >> 8)
	}
	return out
}

func compact(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if maxRunes > 0 && len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return s
}
