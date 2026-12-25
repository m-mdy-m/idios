# Resident IDIOS service

The IDIOS local server is a resident, headless process. It owns the HTTP API, SQLite workspace connection, scheduled-job poller, native notification adapter, and local AI Runtime. **The browser and native desktop window are clients**: closing a browser tab or hiding/closing the IDIOS window does not stop the local server or its scheduler.

## Control the service

```sh
idios daemon start
idios daemon status
idios daemon stop
```

Install or remove per-user startup on login:

```sh
idios daemon install
idios daemon uninstall
```

The existing aliases remain available: `idios server …` and `idios serve start|stop|status|install|uninstall`.

## Important lifecycle boundary

The Wails-based IDIOS Desktop shell provides a native WebView window and system tray. Closing the window hides it; **Quit Desktop** exits only the UI and leaves the service running. The tray exposes service status, start, per-user service autostart, and explicit stop/quit actions. Stopping the service pauses scheduled reminders and local agent execution; the UI warns before doing so.

The resident process is still the existing IDIOS local server, not a separately supervised scheduler/agent process. Scheduler work therefore stops when that server is stopped or the OS logs the user out. Durable notification delivery history, a standalone runtime process, independent agent-run recovery, the agent capability broker/approval flow, and privileged-action audit remain follow-up work in [issue #86](https://github.com/m-mdy-m/idios).

The service binds to loopback only. Its database and configuration remain local to the current user profile; uninstalling autostart does not delete workspace data.
