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

The resident process is still the existing IDIOS local server, not a separately supervised scheduler/agent process. Scheduler work therefore stops when that server is stopped or the OS logs the user out.

Native reminder delivery is recorded in SQLite. The inbox entry and native outbox record are created atomically, each adapter attempt has its own outcome, transient errors use exponential backoff, and expired delivery leases are recovered after restart. The Notifications page exposes the delivery history and allows a permanently failed item to be queued again. The API is also available at `GET /api/notifications/deliveries?limit=100` and `POST /api/notifications/deliveries/{id}/retry`.

A delivery marked **delivered** means the operating-system adapter accepted the notification request; it cannot confirm that the operating system displayed a banner or that a person saw it. If the process crashes after the OS accepts a request but before SQLite records the result, the expired lease may cause one retry. The ledger prevents duplicate reminder creation and retry bursts, but an OS notification API cannot provide a fully transactional exactly-once guarantee with SQLite.

A standalone runtime process, independent agent-run recovery, the agent capability broker/approval flow, and privileged-action audit remain follow-up work in [issue #86](https://github.com/m-mdy-m/idios).

The service binds to loopback only. Its database and configuration remain local to the current user profile; uninstalling autostart does not delete workspace data.
