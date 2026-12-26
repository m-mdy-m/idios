# Theme and notification verification

## Theme matrix

The built-in appearance options are Graphite, Midnight, Slate, OLED, Forest, Sand, Light, Violet, Rose, and System. Also verify a user-defined palette. For each theme, inspect:

- Overview, navigation/sidebar, tables and forms, dialogs, toasts, empty/loading/error states, notification inbox, Shelf reader, Graph canvas, and AI/Agents pages.
- Contrast for body text, muted text, borders, active navigation, focus ring, success/warning/error badges, graph node categories, and selected PDF text.
- Narrow viewport layout, keyboard focus, reduced-motion mode, and OS light/dark preference when System is selected.
- Save, reload, restart the server, and confirm the selected theme remains applied.

The automated theme contract check validates that every built-in ID is present, semantic tokens are mapped, custom themes remain supported, and reduced-motion styles exist. It is not a visual screenshot or contrast-ratio audit; those still require browser testing.

Run: node clients/web/scripts/check-theme-contract.mjs

## Notification adapter matrix

The adapter contract tests build the exact command plan for Linux (notify-send/libnotify), macOS (osascript/Notification Center), and Windows (native Windows Shell toast notifications with the Windows default notification sound and the IDIOS AppUserModelID). Windows toasts are informational and do not activate the notification's local action URL; follow-up actions remain available from the durable IDIOS inbox entry. They cover command selection, XML escaping, payload truncation, AppUserModelID selection, the system sound URI, and UTF-16LE command encoding. The Windows installer must create the IDIOS Start Menu shortcut and register its `System.AppUserModel.ID` property before native toasts can be shown. These tests run on every OS runner and do not claim that a desktop notification was visibly displayed.

Run: go test ./internal/desktopnotify -count=1

The live desktop smoke is separate. Run it from an interactive logged-in desktop session with the notification service enabled. Linux needs a working user DBus session and notify-send; macOS needs a logged-in GUI session with notifications permitted; Windows needs an interactive user session, the IDIOS Start Menu shortcut registered with `IDIOS.Desktop`, and Windows notification banners/sounds enabled for IDIOS. Headless CI can validate adapter plans but cannot prove the OS displayed a banner.

## Scheduler and delivery behavior

Run storage delivery state and retry tests:

```sh
go test ./internal/storage/sqlite -run 'TestNotificationDelivery|TestInterruptedDesktopDelivery|TestDesktopNotificationAutomaticRetries|TestManualDesktopNotificationRetry' -count=1
go test ./clients/server -run 'TestScheduler' -count=1
```

The SQLite checks cover per-attempt history, exponential retry timing, the automatic retry ceiling, manual retry without deleting history, acknowledgement timestamps and recovery of an expired delivery lease. A live GUI smoke test is still required to confirm how each operating system presents the notification.

## Agent runtime and memory

Run the persistent profile and memory lifecycle checks:

- `go test ./internal/ai -run 'TestWorkspaceAgentMigrationAddsBuiltinsWithoutOverwritingCustomProfiles|TestAgentMemoryLifecyclePersistsAndScopesNotes|TestAgentMemoryRequiresKnownAgentAndBoundsContent|TestDeletingAgentAlsoDeletesItsMemory' -count=1`
- `go test ./clients/server -run TestAIAgentMemoryEndpointsCreateListUpdateAndDelete -count=1`
- `node clients/web/scripts/check-agent-workbench.mjs`

These verify AI Runtime profile migration, one-time import of legacy memory notes, SQLite memory/conversation CRUD and API behavior. They do not test cross-device synchronization or automatic write access to module records.

Verify: UI closed while the service remains alive; due reminder; native-adapter success; native-adapter failure and retry after restart; muted global/per-job options; sleep/resume; local timezone and daylight-saving transitions; duplicate prevention; durable inbox record. Issue #86 defines the resident daemon requirement: until that daemon is implemented, closing the current Go server still stops the scheduler.
