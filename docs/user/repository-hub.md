# Connected Repository Hub

The Repository Hub contains provider-linked repositories. It is separate from IDIOS's original local/simulated repository records. Connecting a provider does not import every project automatically: search a connection, then explicitly link the repositories you choose.

## Before connecting an account

The IDIOS server must have a stable encryption key. Generate one once:

```sh
openssl rand -base64 32
```

Set the result in the environment of the process that runs `idios serve`:

```sh
export IDIOS_PROVIDER_ENCRYPTION_KEY='YOUR_PERSISTENT_BASE64_32_BYTE_KEY'
idios serve
```

On Windows PowerShell, reuse a key already present in the current process or Windows User environment. Generate and persist one only when none exists:

```powershell
$key = $env:IDIOS_PROVIDER_ENCRYPTION_KEY
if (-not $key) {
  $key = [Environment]::GetEnvironmentVariable('IDIOS_PROVIDER_ENCRYPTION_KEY', 'User')
}
if (-not $key) {
  $bytes = New-Object byte[] 32
  $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
  $rng.GetBytes($bytes)
  $key = [Convert]::ToBase64String($bytes)
  $rng.Dispose()
  [Environment]::SetEnvironmentVariable('IDIOS_PROVIDER_ENCRYPTION_KEY', $key, 'User')
}
$env:IDIOS_PROVIDER_ENCRYPTION_KEY = $key
idios serve
```

If IDIOS is already running, stop that process first. The Repository Hub service reads the key when the Go server is initialized; changing the environment after startup does not unlock an existing process. Start IDIOS from this PowerShell session, or configure the same variable in the service manager that launches it. Refresh the Repository Hub after the restart to re-check credential-storage readiness.

Do not generate a new key every time IDIOS starts. Keep the same key in a protected service-manager secret or user environment. Back it up separately from the SQLite database. Losing or rotating the key makes saved provider credentials unreadable; reconnect those provider accounts after a key change. The key is never stored in the Web client or returned by the API.

If the key is absent or invalid, provider connections stay disabled and IDIOS displays the configuration requirement.

## GitHub OAuth

1. Create a GitHub OAuth App in your GitHub account's developer settings. This is currently an OAuth App flow, not GitHub App installation discovery.
2. Set its Authorization callback URL to `http://127.0.0.1:43170/api/hub/oauth/callback` when using the default local IDIOS address. If IDIOS uses a different loopback port, register that exact callback.
3. Set the OAuth App credentials in the server environment:

   ```sh
   export IDIOS_GITHUB_OAUTH_CLIENT_ID='...'
   export IDIOS_GITHUB_OAUTH_CLIENT_SECRET='...'
   ```

4. Restart IDIOS and select **Connected repositories → GitHub → Continue with GitHub OAuth**.

IDIOS requests the `repo` and `read:user` scopes. The access token, refresh token (when issued), token type, and expiry are stored together inside the AES-GCM encrypted credential envelope. When an OAuth access token approaches expiry, IDIOS exchanges its refresh token and persists the rotated token material before continuing. OAuth Apps that do not issue refresh tokens continue to work while their access token remains valid. GitHub App installation discovery and installation-token creation are not implemented yet. A personal access token can also be connected directly; manually supplied PATs must be rotated by the user.

## GitLab OAuth

1. Register an OAuth application on the GitLab instance you want to connect.
2. Register the same local callback URI: `http://127.0.0.1:43170/api/hub/oauth/callback` for the default IDIOS address.
3. Enable the `api` scope. IDIOS uses Authorization Code with PKCE (S256); a public client can omit its client secret.
4. Set the application ID (and optionally its secret) in the IDIOS server environment:

   ```sh
   export IDIOS_GITLAB_OAUTH_CLIENT_ID='...'
   export IDIOS_GITLAB_OAUTH_CLIENT_SECRET='...'
   ```

For a single GitLab OAuth application, configure `IDIOS_GITLAB_OAUTH_CLIENT_ID` and optionally `IDIOS_GITLAB_OAUTH_CLIENT_SECRET`. The instance must also be listed in `IDIOS_GITLAB_ALLOWED_HOSTS` unless it is GitLab.com. For multiple self-managed instances with different OAuth applications, use a JSON map keyed by normalized host origin:

```sh
export IDIOS_GITLAB_OAUTH_CLIENTS='{"https://gitlab.example.com":{"client_id":"instance-one-id","client_secret":"instance-one-secret"},"https://code.example.net":{"client_id":"instance-two-id","client_secret":"instance-two-secret"}}'
```

A matching host entry takes precedence over the single-instance fallback. Keep these values in the server's protected environment; do not commit them.

1. Restart IDIOS. Choose GitLab and the GitLab host, then select **Continue with GitLab OAuth**.

For self-managed GitLab, enter the instance origin only, for example `https://gitlab.example.com`. HTTPS is required. Because IDIOS makes server-side requests to this host, self-managed origins must also be explicitly trusted by the IDIOS operator. Add comma-separated origins to the server environment:

```sh
export IDIOS_GITLAB_ALLOWED_HOSTS='https://gitlab.example.com,https://code.example.net'
```

GitLab.com is allowed by default. Loopback is available only when `IDIOS_GITLAB_ALLOW_LOOPBACK=true` is explicitly set (for local development and integration tests only); do not enable it in production. The callback is restricted to the local IDIOS origin. The OAuth state is random, short-lived, stored as a hash, and consumed once. The access token, refresh token (when issued), token type, and expiry are stored in an encrypted envelope. IDIOS refreshes the access token before it expires and persists rotated refresh tokens.

## SourceForge / Allura

SourceForge Allura uses its own OAuth settings page to issue a Bearer token for the REST API. Create a token at [SourceForge OAuth settings](https://sourceforge.net/auth/oauth/), then choose SourceForge and paste the generated Bearer token into the IDIOS connection form. IDIOS does not put that token in a URL.

SourceForge capabilities differ from GitHub and GitLab:

| Capability | Current behavior |
|---|---|
| Discover Git tools associated with the account | Allura REST API |
| Tracker issues and ticket discussion | Allura Tracker and Discussion APIs when mounted |
| Pull/Merge Requests | Not provided by the Allura Tracker/Discussion API |
| Branches, tree, file and commit reads | HTTPS Git transport when Git is installed and a clone URL is available |
| Remote file writes / push | Not advertised through the Allura REST API |

Remote repository trees are loaded directory by directory. Expanding a folder requests only its immediate entries; GitLab directory results are paginated, and the root directory exposes an explicit Load more action. Search operates on paths already loaded in the browser. SourceForge uses a temporary Git clone and `git ls-tree` to list only the requested directory rather than returning a recursive tree to the UI.

SourceForge code browsing needs the `git` executable on the machine running IDIOS. By default, IDIOS uses the anonymous HTTPS clone URL returned by Allura. This is suitable for public repositories only. The Allura Bearer token is used for Tracker/REST calls and is deliberately not forwarded to Git transport.

For private SourceForge repositories, configure SSH transport in the environment of the IDIOS server before starting it:

```sh
export IDIOS_SOURCEFORGE_GIT_TRANSPORT=ssh
```

Load the SourceForge-authorized private key into the user's OpenSSH agent (`ssh-agent` / `ssh-add`) and ensure `git.code.sf.net` has a verified entry in that user's `known_hosts`. IDIOS sets `BatchMode=yes` and `StrictHostKeyChecking=yes`; it never accepts an unknown host key automatically or stores a private key. The SSH clone URL uses the connected SourceForge account name as the SSH username. This option enables read-only Branch, Tree, File and Commit browsing. IDIOS creates a temporary shallow clone for a read request and removes it when the request finishes. No SourceForge Git write or push is emulated or reported as successful.

## Capabilities and provider differences

| Provider | Code read/write | Branches / commits | Issues / comments | Change requests |
|---|---|---|---|---|
| GitHub | REST read; revision-checked file commits when account can push | REST | REST | Pull Requests, approve, merge |
| GitLab | REST read; revision-checked file commits when role permits | REST | REST | Merge Requests, approve, merge |
| SourceForge | Git read transport; no REST file push | Git read transport | Allura Tracker / Discussion | Unsupported |

The UI checks the capability list returned for each linked repository. Unsupported actions are not shown as supported. A provider can still reject a request due to branch protection, project-level permission, policy, rate limits, or repository state; IDIOS surfaces that response rather than bypassing it.

## Explore public repositories

Open **Explore public repositories** to search public GitHub or GitLab projects before connecting an account. Search results are separate from the linked Repository Hub; IDIOS does not import them automatically. Select **Preview** to inspect the root README and file/folder list before deciding what to do.

Available actions depend on provider capabilities and the selected account:

- **Clone** creates a new local IDIOS repository and asks the Local Git engine to create a real working copy from the provider's clone URL. It requires a working Git backend and network access.
- **Link** imports only a reference to the selected upstream repository. It does not clone files.
- **Fork** asks GitHub or GitLab to create a fork under the selected connected account. The action is shown only when the provider exposes a fork capability; provider permissions and repository policy are still authoritative.

Public search does not require an account connection. Link and Fork do. GitLab self-managed hosts must be configured in the IDIOS server's `IDIOS_GITLAB_ALLOWED_HOSTS` allowlist. GitHub public search uses anonymous API access and is subject to provider rate limits.

SourceForge's documented Allura REST API is project-scoped and does not provide a global public repository-search endpoint. The Explore panel therefore links to the official SourceForge Directory search rather than inventing API results. SourceForge repositories can still be connected and discovered through the account-specific Allura tool discovery described above.

Provider metadata that is absent from an unauthenticated response is shown as unavailable. In particular, a missing star/fork count is not interpreted as zero, and Fork remains disabled unless the provider explicitly reports the capability.

## Using the Hub

1. Open **Repositories → Connected repositories**.
1. Connect a provider account using OAuth (GitHub/GitLab when configured) or a token.
1. Search repositories for that connection.
1. Click **Link** beside only the repositories you want IDIOS to track.
1. Open a linked repository to browse its remote code and work items.
1. Use **Sync metadata** to refresh name, default branch, permission, capabilities, and open-item counts.
1. Create, comment on, edit, and close remote Issues where the selected provider exposes those operations. SourceForge Tracker fields include project-defined status, assignee, private visibility, discussion settings, and custom fields.
1. Create and manage Pull/Merge Requests on GitHub and GitLab. SourceForge Allura does not provide equivalent Merge Request actions.
1. Use **Local organization & preferences** for an alias, pin, collection membership, and a private local note.
1. Add typed relations between linked repositories where useful.

Collections, pins, aliases, and repository relations are local IDIOS metadata. Unlinking a repository removes the IDIOS link and its local preferences; it does not delete the remote repository or revoke the provider account connection. Disconnecting a provider removes the connection and all Hub links belonging to it.

## Inspecting commit history

Open **Commits** on a linked repository to browse its paginated history. The list shows the author and committer as separate identities, including their emails and timestamps when the provider returns them. Open **Details** on a commit to inspect its full SHA, signature verification, status checks, changed files, line counts and diff.

Signature status is not inferred from an email address, avatar, or CI result. GitHub verification is shown from the provider's verification response; GitLab uses its commit-signature verification endpoint; SourceForge is checked locally with `git verify-commit` against the IDIOS server's configured Git keyring. A local verification result describes only that server's keyring and trust configuration.

The UI distinguishes **Verified**, **Unverified**, **Unsigned**, **Unknown** and **Unavailable**. Status checks and pipelines are displayed separately from cryptographic signatures. Providers that do not expose a check or verification endpoint are reported as unavailable rather than as a passing or failing result. SourceForge does not expose provider-hosted CI checks through the current Allura integration. For SourceForge SSH-signed commits, set `IDIOS_SOURCEFORGE_SSH_ALLOWED_SIGNERS_FILE` to the absolute path of a trusted OpenSSH allowed-signers file in the IDIOS server environment. The file is read locally and is never sent to SourceForge. GPG verification uses the local GPG keyring available to the IDIOS server process.

## Releases, tags and comparisons

Open **Releases** to view provider releases in bounded pages, starting with the newest entries. Each release shows its version/tag, publication date, notes, draft or prerelease state when the provider reports it, and downloadable assets. Asset size, content type, download count and checksum/digest are shown only when supplied by the provider; missing values are not treated as zero or inferred from the URL. Platform labels are filename hints, not a verified compatibility statement.

Open **Tags** to browse Git tags separately from Releases. Lightweight tags point directly to a commit; annotated tags retain their tag object and annotation when the provider exposes them. The tag view shows the target commit and the relationship to a release when that relationship is available. Older tags are fetched only when requested.

**Compare tags** compares two loaded tag names and reports the commit interval and changed files where the provider supports that operation. Some providers do not report ahead/behind counts or complete diff patches; IDIOS marks unavailable or truncated fields instead of inventing them.

Provider differences are intentional:

- GitHub exposes release assets with size, content type, download count and digest when present, and exposes annotated tag objects through its Git database API.
- GitLab exposes release links and repository tags, including annotated tag messages and release relations, but its release links do not provide all GitHub-style asset metadata.
- SourceForge Allura has no provider-backed Releases API in this integration. Git tags and comparisons are read from the temporary Git clone; provider-hosted release assets are therefore unavailable.

Remote Hub Releases and Tags are not the local IDIOS simulated release/tag records. They remain separate provider-backed data and do not create or modify local tags.

## Data and security boundary

- Provider credentials are encrypted at rest with AES-256-GCM. The provider, host, and stable account ID are authenticated as associated data.
- Raw OAuth state is never stored; only its SHA-256 digest and PKCE verifier are persisted. States expire after ten minutes and are single-use.
- Provider API calls are made by the local Go server. The browser never receives a provider access token or OAuth client secret.
- Repository discovery is read-only. A repository becomes linked only after the user selects **Link**.
- Local IDIOS repositories and their simulated files, branches, commits, issues, and reviews remain separate from remote Hub repositories.
- Remote file updates on GitHub/GitLab require the revision returned by the previous read plus a commit message. A stale revision is rejected rather than overwritten.
- Remote Issue creation, comments, change-request creation, approval and merge act on the selected provider immediately.
- SourceForge code reads use temporary clone directories. Do not treat those files as IDIOS-local repository snapshots.
- Back up the encryption key and SQLite database together. If the key is unavailable, saved credentials cannot be decrypted.

## Troubleshooting

- **Credential storage is disabled:** configure `IDIOS_PROVIDER_ENCRYPTION_KEY` and restart IDIOS.
- **OAuth is not configured:** set the provider OAuth client ID/secret as shown above, then restart.
- **OAuth callback fails:** check the exact callback URL registered with the provider and ensure it matches the local IDIOS host and port.
- **Provider says unauthorized:** reconnect the account or check provider token scopes.
- **Permission denied:** the account cannot perform that operation, or the provider policy/branch protection blocks it.
- **Too many requests:** wait for the provider's rate limit to reset and retry.
- **SourceForge code browser is unavailable:** install Git on the IDIOS host and make sure the linked tool returned an HTTPS clone URL.
- **SourceForge cannot create a change request:** Allura Tracker/Discussion is not a Pull/Merge Request API; IDIOS reports this as unsupported.

## Offline Sync Center

Local Git work remains available offline. Provider operations are queued in a durable outbox and remain visible across application restarts, provider disconnects and repository unlinking. When connectivity is available again, choose **Sync** to process eligible queued work; the application does not silently publish just because a connection becomes available.

The queued operations include branch pushes, tag publication, Change Request creation or updates, and release publication. A Change Request or Release can depend on a preceding branch or tag push, so it is not attempted out of order. Every enqueue request includes an idempotency key: repeating the same intent returns the original entry, while reusing the key for different intent is rejected.

The Sync Center distinguishes **Queued**, **Running**, **Succeeded**, **Blocked**, **Failed**, and **Discarded**. **Sync now** runs the queue and also retries every failed operation, such as one attempted while offline. Retry returns a single failed or blocked operation to the queue; operations that depend on it are released with it. Reassign allows a blocked or failed item to use another connected account on the same provider host. Discard marks the publishing intent as discarded; it does not delete local branches, commits or tags.

A non-fast-forward push is never forced. It becomes a conflict that requires review. Ensure the working tree is clean, then choose **Rebase** or **Merge**. IDIOS fetches the remote branch first and applies the selected local Git operation. The push is queued again only after conflict resolution succeeds.

Provider access tokens are obtained only when a queued operation executes. HTTPS authentication is supplied to the Git process transiently and is not written into the working copy's Git configuration. SSH remotes use the local SSH agent/key configuration. Pushes are allowed only when the working copy's origin points to the same host and repository as the linked remote reference.

GitHub and GitLab support the provider-backed branch/tag publishing, Change Request and Release actions. SourceForge remains browseable and linkable, but its Allura account token is not a Git transport credential and publishing through this outbox is not supported there. Unsupported actions are rejected rather than simulated.
