package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"idios/internal/config"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"
)

var appVersion = "dev"

const (
	defaultHost        = "127.0.0.1"
	defaultPort        = 43170
	serviceStartWindow = 12 * time.Second
	serviceProbeWindow = 10 * time.Second
)

type desktopApp struct {
	app        *application.App
	window     *application.WebviewWindow
	tray       *application.SystemTray
	baseURL    string
	cliPath    string
	startupErr error
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "version":
			fmt.Printf("IDIOS Desktop %s\n", appVersion)
			return
		case "--help", "help":
			fmt.Println("IDIOS Desktop — native window and system tray for the local IDIOS service")
			fmt.Println("The desktop shell starts or connects to the existing idios daemon.")
			fmt.Println("Options: --version, --help")
			return
		}
	}

	d, err := newDesktopApp()
	if err != nil {
		log.Fatal(err)
	}
	if d.startupErr != nil {
		log.Printf("IDIOS service is not ready: %v", d.startupErr)
	}
	if err := d.app.Run(); err != nil {
		log.Fatal(err)
	}
}

func newDesktopApp() (*desktopApp, error) {
	cfg, err := config.LoadAppConfig()
	if err != nil {
		return nil, fmt.Errorf("load IDIOS configuration: %w", err)
	}
	baseURL, err := localWorkspaceURL(cfg.Server.Host, cfg.Server.Port)
	if err != nil {
		return nil, fmt.Errorf("resolve local IDIOS address: %w", err)
	}

	cliPath, cliErr := resolveCLIBinary()
	d := &desktopApp{baseURL: baseURL, cliPath: cliPath}
	if cliErr != nil {
		d.startupErr = cliErr
	} else {
		d.startupErr = d.ensureService()
	}

	options := application.Options{
		Name:        "IDIOS",
		Description: "Local-first personal workspace",
		Icon:        idiosDesktopIcon,
		Assets:      application.AlphaAssets,
		ErrorHandler: func(err error) {
			log.Printf("Wails: %v", err)
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			DisableQuitOnLastWindowClosed: true,
			ApplicationID:                 "io.github.m-mdy-m.idios",
			ProgramName:                   "idios",
		},
	}
	d.app = application.New(options)

	windowOptions := application.WebviewWindowOptions{
		Name:      "idios-main",
		Title:     "IDIOS",
		Width:     1280,
		Height:    820,
		MinWidth:  880,
		MinHeight: 580,
	}
	if d.startupErr == nil {
		windowOptions.URL = d.baseURL
	} else {
		windowOptions.HTML = offlinePage(d.startupErr.Error())
	}
	d.window = d.app.Window.NewWithOptions(windowOptions)
	d.window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		d.window.Hide()
		event.Cancel()
	})

	d.tray = d.app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		templateIcon := idiosTrayTemplateIcon
		if len(templateIcon) == 0 {
			templateIcon = icons.SystrayMacTemplate
		}
		d.tray.SetTemplateIcon(templateIcon)
	} else {
		d.tray.SetIcon(idiosDesktopIcon)
	}
	d.tray.SetTooltip("IDIOS — local workspace")
	d.tray.SetMenu(d.createTrayMenu())
	d.tray.AttachWindow(d.window).WindowOffset(4)

	d.app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		d.window.Show().Focus()
	})

	return d, nil
}

func (d *desktopApp) createTrayMenu() *application.Menu {
	menu := d.app.NewMenu()
	menu.Add("Open IDIOS").OnClick(func(*application.Context) {
		d.window.Show().Focus()
	})
	menu.Add("Service status…").OnClick(func(*application.Context) {
		d.showServiceStatus()
	})
	menu.Add("Choose Mimi workspace folder…").OnClick(func(*application.Context) {
		d.chooseMimiWorkspaceFolder()
	})
	menu.AddSeparator()
	menu.Add("Start service").OnClick(func(*application.Context) {
		d.startService()
	})
	menu.Add("Start service at login").OnClick(func(*application.Context) {
		d.installServiceAutostart()
	})
	menu.Add("Remove service autostart and stop service…").OnClick(func(*application.Context) {
		d.confirmRemoveServiceAutostart()
	})
	menu.AddSeparator()
	menu.Add("Stop service and quit…").OnClick(func(*application.Context) {
		d.confirmStopServiceAndQuit()
	})
	menu.Add("Quit Desktop (leave service running)").OnClick(func(*application.Context) {
		d.app.Quit()
	})
	return menu
}

// chooseMimiWorkspaceFolder opens the OS-native folder picker. Selecting a
// folder is not itself a grant: the user must confirm the separate read-only
// permission dialog before IDIOS records the workspace grant.
func (d *desktopApp) chooseMimiWorkspaceFolder() {
	if err := d.ensureService(); err != nil {
		d.showError("Mimi workspace unavailable", err)
		return
	}

	folder, err := d.app.Dialog.OpenFile().
		SetTitle("Choose Mimi workspace folder").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
	if err != nil {
		d.showError("Could not choose Mimi workspace", err)
		return
	}
	if strings.TrimSpace(folder) == "" {
		return
	}

	dialog := d.app.Dialog.Question().
		SetTitle("Allow Mimi to read this folder?").
		SetMessage("Mimi will be able to list, search and read supported text files in this folder. Access is read-only: Mimi cannot edit files or run commands. You can revoke access at any time.")
	dialog.AddButton("Grant read-only access").OnClick(func() {
		d.connectMimiWorkspaceFolder(folder)
	})
	dialog.AddButton("Cancel").SetAsCancel().SetAsDefault()
	dialog.Show()
}

func (d *desktopApp) connectMimiWorkspaceFolder(folder string) {
	payload, err := json.Marshal(map[string]any{
		"path":         folder,
		"name":         "",
		"confirm_read": true,
	})
	if err != nil {
		d.showError("Could not connect Mimi workspace", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(d.baseURL, "/")+"/api/mimi/workspace", bytes.NewReader(payload))
	if err != nil {
		d.showError("Could not connect Mimi workspace", err)
		return
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		d.showError("Could not connect Mimi workspace", err)
		return
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		var apiError struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 4<<10)).Decode(&apiError)
		message := strings.TrimSpace(apiError.Error)
		if message == "" {
			message = "The IDIOS service rejected the selected folder."
		}
		d.showError("Could not connect Mimi workspace", errors.New(message))
		return
	}

	if target, err := mimiWorkspacePageURL(d.baseURL, time.Now()); err == nil {
		d.window.SetURL(target)
	}
	d.window.Show().Focus()
}

func mimiWorkspacePageURL(baseURL string, refreshAt time.Time) (string, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "http" || parsed.Host == "" {
		return "", errors.New("Mimi workspace page requires a local HTTP service URL")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/mimi"
	query := parsed.Query()
	query.Set("workspace_refresh", strconv.FormatInt(refreshAt.UnixNano(), 10))
	parsed.RawQuery = query.Encode()
	parsed.Fragment = ""
	return parsed.String(), nil
}

func (d *desktopApp) ensureService() error {
	if d.serviceHealthy() {
		return nil
	}
	if d.cliPath == "" {
		return errors.New("the idios command-line executable was not found beside IDIOS Desktop; set IDIOS_BINARY to its path")
	}
	if _, err := d.runCLI("daemon", "start"); err != nil && !d.serviceHealthy() {
		return err
	}
	if d.waitForService(serviceProbeWindow) {
		return nil
	}
	return fmt.Errorf("the IDIOS service did not become healthy at %s", d.baseURL)
}

func (d *desktopApp) startService() {
	if err := d.ensureService(); err != nil {
		d.showError("Could not start IDIOS service", err)
		return
	}
	d.window.SetURL(d.baseURL)
	d.window.Show().Focus()
	d.showInfo("IDIOS service started", "The local workspace service is running.")
}

func (d *desktopApp) showServiceStatus() {
	if d.serviceHealthy() {
		d.showInfo("IDIOS service", "Running at "+d.baseURL+"\nClosing this window keeps the service running.")
		return
	}
	d.showInfo("IDIOS service", "Stopped. Choose “Start service” to start reminders and the local workspace.")
}

func (d *desktopApp) installServiceAutostart() {
	if d.cliPath == "" {
		d.showError("Could not install startup", errors.New("the idios executable was not found"))
		return
	}
	if output, err := d.runCLI("daemon", "install"); err != nil {
		d.showError("Could not install startup", err)
		return
	} else if output != "" {
		log.Print(strings.TrimSpace(output))
	}
	if !d.waitForService(serviceProbeWindow) {
		d.showError("Startup installed, service unavailable", fmt.Errorf("the service did not become healthy at %s", d.baseURL))
		return
	}
	d.window.SetURL(d.baseURL)
	d.showInfo("Start at login enabled", "The IDIOS background service will start when you sign in. The desktop window remains opt-in.")
}

func (d *desktopApp) confirmRemoveServiceAutostart() {
	dialog := d.app.Dialog.Question().
		SetTitle("Remove service autostart?").
		SetMessage("This runs “idios daemon uninstall”. It removes the per-user login entry and stops the running service, so scheduled reminders will pause until the service is started again.")
	dialog.AddButton("Remove and stop service").OnClick(func() {
		if _, err := d.runCLI("daemon", "uninstall"); err != nil {
			d.showError("Could not remove startup", err)
			return
		}
		d.app.Quit()
	})
	dialog.AddButton("Cancel").SetAsCancel()
	dialog.Show()
}

func (d *desktopApp) confirmStopServiceAndQuit() {
	dialog := d.app.Dialog.Question().
		SetTitle("Stop IDIOS service?").
		SetMessage("Stopping the service also stops scheduled reminders and local agent execution. The database and configuration stay on this device. The desktop window will quit after the service stops.")
	dialog.AddButton("Stop service and quit").OnClick(func() {
		if _, err := d.runCLI("daemon", "stop"); err != nil {
			d.showError("Could not stop IDIOS service", err)
			return
		}
		d.app.Quit()
	})
	dialog.AddButton("Keep running").SetAsCancel().SetAsDefault()
	dialog.Show()
}

func (d *desktopApp) showInfo(title, message string) {
	dialog := d.app.Dialog.Info().SetTitle(title).SetMessage(message)
	dialog.AddButton("OK").SetAsDefault().SetAsCancel()
	dialog.Show()
}

func (d *desktopApp) showError(title string, err error) {
	dialog := d.app.Dialog.Error().SetTitle(title).SetMessage(err.Error())
	dialog.AddButton("OK").SetAsDefault().SetAsCancel()
	dialog.Show()
}

func (d *desktopApp) runCLI(args ...string) (string, error) {
	if d.cliPath == "" {
		return "", errors.New("the idios executable was not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), serviceStartWindow)
	defer cancel()
	command := exec.CommandContext(ctx, d.cliPath, args...)
	output, err := command.CombinedOutput()
	text := strings.TrimSpace(string(output))
	if err != nil {
		if ctx.Err() != nil {
			return text, fmt.Errorf("idios %s timed out: %w", strings.Join(args, " "), ctx.Err())
		}
		if text != "" {
			return text, fmt.Errorf("idios %s: %w: %s", strings.Join(args, " "), err, text)
		}
		return text, fmt.Errorf("idios %s: %w", strings.Join(args, " "), err)
	}
	return text, nil
}

func (d *desktopApp) serviceHealthy() bool {
	return probeService(d.baseURL)
}

func (d *desktopApp) waitForService(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if d.serviceHealthy() {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return d.serviceHealthy()
}

func localWorkspaceURL(host string, port int) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		host = defaultHost
	}
	if port < 1 || port > 65535 {
		port = defaultPort
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", fmt.Errorf("IDIOS must use a loopback host; got %q", host)
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func probeService(baseURL string) bool {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	request, err := http.NewRequest(http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/health", nil)
	if err != nil {
		return false
	}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return false
	}
	return payload.Status == "ok"
}

func resolveCLIBinary() (string, error) {
	if explicit := strings.TrimSpace(os.Getenv("IDIOS_BINARY")); explicit != "" {
		return resolveExecutable(explicit)
	}
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve IDIOS Desktop executable: %w", err)
	}
	name := "idios"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := filepath.Dir(executable)
	candidates := []string{
		filepath.Join(dir, name),
		filepath.Join(dir, "..", "Resources", name),
	}
	for _, candidate := range candidates {
		if resolved, err := resolveExecutable(candidate); err == nil {
			return resolved, nil
		}
	}
	if resolved, err := exec.LookPath(name); err == nil {
		return filepath.Abs(resolved)
	}
	return "", fmt.Errorf("could not find %s beside IDIOS Desktop or on PATH", name)
}

func resolveExecutable(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", absolute)
	}
	return absolute, nil
}

func offlinePage(reason string) string {
	return "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\">" +
		"<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">" +
		"<title>IDIOS service unavailable</title>" +
		"<style>:root{color-scheme:dark;font:16px/1.6 system-ui,sans-serif;background:#101419;color:#e8edf2}" +
		"body{min-height:100vh;display:grid;place-items:center;margin:0;padding:24px;box-sizing:border-box}" +
		"main{max-width:620px;padding:32px;border:1px solid #303944;border-radius:18px;background:#171e26}" +
		"h1{margin-top:0;font-size:28px}p{color:#b8c2ce}code{overflow-wrap:anywhere;color:#f1c98b}</style>" +
		"<main><h1>IDIOS service is unavailable</h1>" +
		"<p>The desktop shell is running, but it could not connect to the local workspace service.</p>" +
		"<p><code>" + html.EscapeString(reason) + "</code></p>" +
		"<p>Open the tray menu and choose <strong>Start service</strong>. You can also run " +
		"<code>idios daemon start</code> from a terminal.</p></main></html>"
}
