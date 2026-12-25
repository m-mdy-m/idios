# Settings, files, and backups

Most preferences can be changed from the Web interface. You normally do not need to edit a configuration file by hand.

## Database

The default workspace database is:

- Linux / macOS: `~/.idios/idios-engine.sqlite3`
- Windows: `%USERPROFILE%\.idios\idios-engine.sqlite3`

Set `IDIOS_DB` to choose a different default path. Supported CLI commands also accept `--db PATH`.

The CLI and Web workspace use the same database when they use the same path.

## Configuration file

The default configuration path is:

- Linux / macOS: `~/.config/idios/config.json` (or `$XDG_CONFIG_HOME/idios/config.json` when set)
- Windows: `%USERPROFILE%\.config\idios\config.json`

Set `IDIOS_CONFIG` to use another configuration file. Older `~/.idios/config.json` settings are read as a compatibility fallback when the new file is absent. Optional JSON fragments in a sibling `config.d/` directory are merged in filename order.

The first launch creates default settings. The packaged Web theme defaults to a dark appearance.

## Server address

The server listens on `127.0.0.1:43170` by default. It binds to the loopback interface, so it is intended for access from the same computer. Change the host or port only when you understand the network exposure that results.

## Back up your workspace

### Download a consistent snapshot

Open **Settings → Workspace → Workspace backup** and choose **Download backup**. IDIOS creates a consistent SQLite snapshot while the local engine is running and streams it to the browser. The temporary server-side file is held in a private directory and removed when the download stream closes.

The snapshot includes SQLite workspace records and local repository file contents stored in the database. Files kept outside SQLite—such as the original Shelf PDF files in their library folders—are **not** copied by this database-only backup. Provider credentials remain encrypted at rest in SQLite, but the encryption key is stored outside the database and is **not** included in the backup. Keep the same `IDIOS_PROVIDER_ENCRYPTION_KEY` (or your configured provider-encryption key) separately in a secure password manager or secret store. Without that key, copied provider credentials cannot be decrypted after restoring the database.

To restore a downloaded snapshot:

1. Stop every IDIOS process that uses the workspace.
2. Keep a separate copy of the current database.
3. Replace the workspace database file with the downloaded `.sqlite3` snapshot.
4. Start IDIOS again so it can apply any newer schema migrations.

### Manual copy

For a manual offline copy, stop IDIOS first:

```sh
idios server stop
```

Copy `idios-engine.sqlite3` to a private backup location. Copy `config.json` separately if you also want to preserve preferences, themes, provider settings, and templates. Start IDIOS again with `idios server start` or `idios web`.

Do not delete the database as a troubleshooting shortcut. Reinstalling the executable and deleting workspace data are different operations. Never upload workspace backups to shared storage unless you intend to share all included private data.

## Remove data

Use the **Remove Items** feature for supported record deletion. Review the confirmation carefully. Removing an item is not the same as uninstalling the IDIOS executable.
