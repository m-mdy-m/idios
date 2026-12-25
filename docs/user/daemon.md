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

Native reminder delivery is tracked per Inbox item in SQLite. The Inbox shows whether desktop delivery is queued, in progress, delivered or failed, the total number of OS-adapter attempts, the latest adapter error, and the next retry time. Every attempt is retained as a separate history entry (started, delivered, failed, or interrupted). A transient error uses exponential backoff starting at 30 seconds; automatic retries stop after eight failed/interrupted attempts. A failed item can then be explicitly queued again from the Notifications page without erasing its previous attempt history. Reading the Inbox records an acknowledgement timestamp.

A delivery marked **delivered** means the operating-system adapter accepted the notification request; IDIOS cannot confirm that the OS visibly displayed a banner or that a person saw it. SQLite and the OS notification API do not share a transaction. If the process crashes after the OS accepts a notification but before IDIOS records the result, the expired one-minute lease is recorded as an interrupted attempt and may be retried after backoff. The system prevents duplicate inbox creation and retry bursts, but cannot promise strict exactly-once OS banners across that crash window.

Existing pending entries from the older JSON outbox are migrated into the per-notification SQLite state on first run.

The scheduler uses a database-scoped SQLite lease so only one IDIOS process sharing a workspace database runs scheduled work. The owner renews the lease every 10 seconds (45-second expiry); a second process waits and can take over after expiry. Shutdown releases the lease when possible, while a crashed process leaves only a time-bounded lease.

The service binds to loopback only. Its database and configuration remain local to the current user profile; uninstalling autostart does not delete workspace data.
