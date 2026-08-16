# WebDAV Service Shell

**English** | [中文](README_ZH.md)

A Windows WebDAV service toolkit written in pure Go, using a **two-binary design**:

- **WebDAV-Service-Shell** — the real Windows service (managed by SCM), wrapping
  [hacdias/webdav](https://github.com/hacdias/webdav/)'s `webdav.exe` into a standard
  Windows service managed by the Service Control Manager (SCM).
- **WebDAV-Service-Manager** — manages local updates of the Shell and the WebDAV
  binary, and handles service install / uninstall / start / stop. Updates support
  GitHub proxy downloads.

```text
+-------------------------------------+
| WebDAV-Service-Manager.exe          |
|  install / uninstall / start / stop |
|  status / check / update            |
+------------------+------------------+
                   | SCM (CreateService / Start / Stop)
                   v
+-------------------------------------+
| WebDAV-Service-Shell.exe            |  <- real Windows Service
+------------------+------------------+
                   | CreateProcess (hidden console)
                   v
+-------------------------------------+
| webdav.exe --config config.yaml     |  <- hacdias/webdav child process
+------------------+------------------+
                   | stdout / stderr
                   v
              logs\webdav.log
```

## Deployment layout

```text
D:\Tools\Enviroments\webdav\
|-- WebDAV-Service-Manager.exe
|-- WebDAV-Service-Shell.exe
|-- webdav.exe              <- hacdias/webdav official binary
|-- config.yaml             <- hacdias/webdav config file
|-- manager.yaml            <- (optional) Manager configuration
|-- versions.json           <- (auto-generated) local version record
|-- updates\                <- (auto-generated) update temp directory
+-- logs\
    +-- webdav.log
```

All paths are derived by the binaries from their own executable location
(`os.Executable()`). Nothing is hard-coded, and nothing depends on the service's
default working directory `C:\Windows\System32`.

## Getting webdav.exe (hacdias/webdav)

Install directly with the Go toolchain (recommended):

```powershell
go install github.com/hacdias/webdav/v5@latest
```

Or download `windows-amd64-webdav.zip` from the
[Releases page](https://github.com/hacdias/webdav/releases), extract `webdav.exe`
and put it in the deployment directory.

## Writing config.yaml (hacdias/webdav format)

`config.yaml` is hacdias/webdav's own config file and supports YAML/JSON/TOML.
Minimal example:

```yaml
address: 0.0.0.0
port: 6065
directory: D:\Tools\Enviroments\webdav\data
permissions: R
users:
  - username: admin
    password: admin
    permissions: CRUD
log:
  outputs:
    - stdout
    - stderr
```

See the [hacdias/webdav README](https://github.com/hacdias/webdav/) for the full
field reference.

## Building

```powershell
# Local dev build (Version = dev)
.\build.ps1

# Release build: inject the version number
.\build.ps1 -Version v0.2.0
# or set the environment variable
$env:WEBDAV_SERVICE_VERSION = 'v0.2.0'
.\build.ps1
```

Produces `WebDAV-Service-Shell.exe` and `WebDAV-Service-Manager.exe`.

## Installing / uninstalling the service

The Manager requests administrator rights (UAC) automatically — no need to run it
"as administrator" manually:

```powershell
.\WebDAV-Service-Manager.exe install      # validate files -> recreate service -> configure Recovery -> start
.\WebDAV-Service-Manager.exe uninstall    # stop -> delete service (also removes legacy tiny_webdav_server)
.\WebDAV-Service-Manager.exe status       # service status + local component versions (no admin required)
.\WebDAV-Service-Manager.exe start
.\WebDAV-Service-Manager.exe stop
.\WebDAV-Service-Manager.exe restart

# Use a specific config.yaml when the webdav service starts (default: config.yaml next to the Shell)
.\WebDAV-Service-Manager.exe install --webdav-config "D:\Tools\Enviroments\webdav\config.yaml"
```

You can also configure it in `manager.yaml` (applied automatically at install
time; `--webdav-config` takes precedence):

```yaml
webdav:
  config: "D:\Tools\Enviroments\webdav\config.yaml"
```

During install, the Manager:

- validates that `WebDAV-Service-Shell.exe`, `webdav.exe` and the config file
  exist (default `config.yaml`, or the path given via `--webdav-config`);
- stops and deletes any existing service (also cleaning up the legacy
  `tiny_webdav_server`);
- creates the service with Name `webdav_service_shell`, Display Name
  `WebDAV Service Shell`, Startup Type `Automatic`;
- writes the **absolute path** of `<webdav.exe directory>\config.yaml` into the
  SCM Binary Path, so the service launches `webdav.exe --config <path>` on start.
  The path follows the actual deployment directory and is never locked to a fixed
  location; install fails with an error if the file is missing;
- uses the path from `--webdav-config` or `webdav.config` in `manager.yaml` when
  either is provided;
- configures SCM Recovery: restart after 60 seconds on the 1st/2nd/3rd failure,
  failure counter reset after 86400 seconds;
- starts the service and waits until it enters Running.

## Updating the Shell and WebDAV

```powershell
# Check only, change nothing
.\WebDAV-Service-Manager.exe check

# Update both components (auto-elevates: stop service -> replace -> restart service)
.\WebDAV-Service-Manager.exe update

# Update WebDAV only; force reinstall; pin a version; choose proxy mode
.\WebDAV-Service-Manager.exe update --component webdav
.\WebDAV-Service-Manager.exe update --force
.\WebDAV-Service-Manager.exe update --target v5.14.2
.\WebDAV-Service-Manager.exe update --proxy off
.\WebDAV-Service-Manager.exe update --proxy https://gh-proxy.com/
```

### Update flow

1. Read the local version: prefer the `versions.json` sidecar file; if missing,
   parse `WebDAV-Service-Shell.exe --version` / `webdav.exe version`;
2. Query the GitHub Release (`latest`, or `--target` for a specific tag);
3. Skip if the local version matches the target, unless `--force` is given;
4. Stop the service if it is running;
5. Download release assets (with proxy fallback), verify size and sha256 (if the
   release ships a `checksums` asset);
6. Extract the target exe, run `--version` first to confirm the version matches
   the tag;
7. Atomic replacement: the old file is moved to `*.old` first, the backup is
   deleted once the new file is in place; automatic rollback on failure;
8. Update `versions.json`;
9. Restart the service if it was running before the update.

### GitHub proxy download

`github.mode` supports three modes:

| mode | behavior |
| --- | --- |
| `off` | direct GitHub connection |
| `auto` | try direct first, then each proxy in `github.proxies` in order |
| `<URL>` | use only this proxy prefix, e.g. `https://gh-proxy.com/` |

The proxy prefix is prepended to the original GitHub URL, e.g.
`https://gh-proxy.com/https://github.com/hacdias/webdav/releases/download/v5.14.2/windows-amd64-webdav.zip`.
API requests (latest release lookup) also go through the proxy, so updates still
work when GitHub is completely unreachable.

The `--proxy` CLI flag temporarily overrides the configuration; defaults are in
[manager.yaml.example](manager.yaml.example).

## manager.yaml (optional)

Everything works without a config file; create `manager.yaml` only when you need
customizations:

```yaml
baseDir: "D:\\Tools\\Enviroments\\webdav"   # deployment directory
shell:
  repo: "your-name/webdav-service-shell"     # GitHub repo publishing the Shell
  asset: "webdav-service-shell-windows-amd64.zip"
  file: "WebDAV-Service-Shell.exe"
webdav:
  repo: "hacdias/webdav"
  asset: "windows-amd64-webdav.zip"
  file: "webdav.exe"
  config: ""                  # config.yaml used by webdav at service start (default: <baseDir>/config.yaml)
github:
  mode: "auto"
  proxies:
    - "https://gh-proxy.com/"
    - "https://ghfast.top/"
    - "https://mirror.ghproxy.com/"
```

### Asset conventions for a self-hosted Shell release

By default, Shell updates download `webdav-service-shell-windows-amd64.zip` from
the `higanoneko/webdav-service-shell` GitHub Release; the archive contains
`WebDAV-Service-Shell.exe`. If your repository lives elsewhere, override
`shell.repo` / `shell.asset` in `manager.yaml`. Attaching a `*checksums*.txt`
file (`<sha256>  <asset-name>` format) is recommended; the Manager uses it to
verify download integrity.

The [release workflow](.github/workflows/release.yml) in this repository runs
automatically on push to `master`/`main` (or manual trigger) and:

1. reads the newest `v*` tag and auto-bumps the patch version to create a new tag
   (e.g. `v1.0.0` → `v1.0.1`), pushed to the remote;
2. builds both binaries with that version, packages
   `webdav-service-shell-windows-amd64.zip` /
   `webdav-service-manager-windows-amd64.zip`, generates `checksums.txt`, and
   creates a GitHub Release;
3. keeps only the newest 5 Releases and their Tags; older Releases and Tags are
   deleted automatically.

The Manager can update directly from that Release.

> [!NOTE]
> Documentation-only changes (`*.md`, `docs/**`, license files) do **not**
> trigger the release workflow.

## Service lifecycle (Shell internals)

### Startup

```text
SCM --> WebDAV-Service-Shell.exe --> Boot: validate webdav.exe/config.yaml --> open log
    --> CreateProcess webdav.exe --> wait 2s startup grace --> SERVICE_RUNNING
```

If any precondition fails (missing files, log directory cannot be created,
process failed to start, or the process exits immediately after start), the
service never reports `SERVICE_RUNNING`.

### Stop / shutdown

```text
SERVICE_CONTROL_STOP / SHUTDOWN --> SERVICE_STOP_PENDING (CheckPoint/WaitHint)
    --> send CTRL_BREAK_EVENT to the webdav.exe process group --> wait for exit (default 12s)
    --> TerminateProcess on timeout --> SERVICE_STOPPED
```

### Abnormal exit and SCM Recovery

When `webdav.exe` exits abnormally, the Shell terminates with a non-zero exit
code without reporting `SERVICE_STOPPED` to SCM, which triggers Recovery
(automatic restart after 60 seconds).

## Logging

Service logs are written to `logs\webdav.log`: the wrapper's own messages are
prefixed with `[wrapper]`, and webdav's output is written to the same file by
hacdias/webdav's zap logger. The file content is **UTF-8** (no GBK conversion),
but hacdias/webdav's default `log.colors: true` leaves ANSI color codes in the
file (like `ESC[34mINFO ESC[0m`, displayed as `[34mINFO[0m` when pasted). To
disable colors, set in `config.yaml`:

```yaml
log:
  format: console
  colors: false
  outputs:
    - stdout
    - stderr
```

Or use `format: json` for structured JSON logs. If Chinese text looks garbled in
Windows PowerShell 5.1 / old Notepad, the viewer is decoding UTF-8 as GBK: the
new Shell writes a UTF-8 BOM when creating a new log file to help viewers detect
the encoding, or use PowerShell 7 / VS Code / the new Notepad instead.

## Debugging the Shell (foreground mode)

```powershell
# Run in foreground; Ctrl+C triggers a graceful stop
.\WebDAV-Service-Shell.exe --foreground

# Auto graceful stop after 5 seconds (unattended verification)
.\WebDAV-Service-Shell.exe --foreground --stop-after=5s

# Show version
.\WebDAV-Service-Shell.exe --version
```

## Testing

```powershell
go test ./...
go vet ./...
```

Tests cover: version parsing/comparison, GitHub proxy candidate URLs and asset
selection, Manager config merging, the versions sidecar file, and the full update
chain (local HTTP mock of GitHub Releases: download -> verify -> extract ->
replace -> service restart).

## Migrating from the old version (tiny_webdav_service)

The old service name `tiny_webdav_server` and old binary `tiny_webdav_service.exe`
are no longer used. The new Manager's `install` cleans up the old service before
creating `webdav_service_shell`; `uninstall` also removes the old service. Old
exe files left in the deployment directory can be deleted manually.
