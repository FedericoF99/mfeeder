# mfeeder

mfeeder is a small Windows tool that records which desktop windows are open and focused.

It is made of two binaries:

- `mfeederd.exe`: the daemon that watches windows and writes data to SQLite
- `mfeeder.exe`: the CLI used to read the collected data and manage exclusions

The goal is simple: get a local summary of where time was spent during the day.

## Status

This project is currently Windows only.

Data is stored locally in:

```text
%LOCALAPPDATA%\mfeeder\mfeeder.db
```

The config file is:

```text
%LOCALAPPDATA%\mfeeder\mfeeder.conf
```

Logs are stored in:

```text
%LOCALAPPDATA%\mfeeder\logs
```

If you want to use a different data folder, set the `MFEEDER_DATA_DIR` environment variable.

Example:

```text
MFEEDER_DATA_DIR=D:\mfeeder-data
```

In that case the database, config file, and logs are stored there instead of `%LOCALAPPDATA%\mfeeder`.

## Install

1. Download `mfeeder-setup.exe` from [GitHub Releases](https://github.com/FedericoF99/mfeeder/releases/latest).
2. Run the setup with your Windows account. It installs both executables in `%LOCALAPPDATA%\Programs\mfeeder` and adds that folder to your user `Path`. The setup requires no administrator privileges.
3. Keep **Start mfeeder when I sign in to Windows** selected to record automatically at sign-in. Select **Start recording now** on the last page to start in the current session. You can also use **Start recording** under **mfeeder** in the Start menu.
4. Open a new terminal and run `mfeeder --help` or `mfeeder day`.

The daemon creates a default configuration on its first run if the data folder has none. For a custom data folder, set `MFEEDER_DATA_DIR` as a Windows user environment variable with an absolute path so that both the CLI and the daemon can use it after sign-in.

The release also includes `mfeeder.exe` and `mfeederd.exe` for manual installations. Keep them together in a stable folder and start `mfeederd.exe` in your Windows desktop session.

## Updating an existing installation

Run the new `mfeeder-setup.exe` with the same Windows account. Close any running CLI commands first. Setup closes the installed daemon before replacing the executables. Leave **Start recording now** selected to resume recording when setup finishes.

The installer keeps the database, configuration, and logs in their existing data folder (`%LOCALAPPDATA%\mfeeder` or the folder selected by `MFEEDER_DATA_DIR`). If the database still uses schema version 0, the first daemon start or `mfeeder day` makes a SQLite backup named `mfeeder.db.schema0-*.bak` alongside the database before upgrading it in a transaction. The backup retains the original schema for rollback. To roll back a schema upgrade, stop the daemon and restore that database backup together with the old binaries.

### Switching from a manual installation

If the manual installation already uses the data folder above, run the setup under the same account. If you set `MFEEDER_DATA_DIR` only in a shell or used a relative path, first set it as a Windows user environment variable pointing to the existing data folder by absolute path. Setup disables a matching `mfeederd` task from the previous instructions when it can verify that the task belongs to the current user. For a custom task, disable it and stop its daemon before running Setup. Remove the old binaries' folder from your user `Path` if you added it.

### Checking the update on Windows

1. Start the daemon. Run `mfeeder day -e` and note the current `TIME FOCUSED` for a tracked application such as Notepad. If it has no row yet, start from zero.
2. Keep the application in the foreground for one minute, then press **Win+L** and leave the desktop locked for two minutes.
3. Unlock Windows, use the same application for one more minute, then switch to the terminal and run `mfeeder day -e` again. Its focus total should have increased by about two minutes. The two minutes spent at the lock screen should add zero.

Repeat the same check with sleep and resume. If you use Remote Desktop, also try disconnecting and reconnecting to the same session.

## Usage

The examples below assume `mfeeder.exe` is on your Windows `Path`.

Show today's data:

```powershell
mfeeder day
```

Show the most recent January 31 on or before today (`MM-DD`):

```powershell
mfeeder day 01-31
```

Group by executable:

```powershell
mfeeder day -e
```

`TIME FOCUSED` counts the time a window spends in the foreground. `TIME OPENED` counts the time a tracked window is visible, including time in the background. For new recordings, `-e` groups executable names regardless of case and counts overlapping windows of the same executable once. The detail rows show each title's accumulated time. A note in the report identifies dates that include older per-window totals.

Reports use the stored daily totals for older recordings, including any inaccurate durations recorded at the time.

The CLI shows positive durations under one second in milliseconds, durations under one minute in seconds, and longer durations in hours and whole minutes.

Reports update on tracked changes and at 30-second checkpoints. Sessions that cross midnight contribute to each local day. After an interruption the report stops at the last confirmed observation. Locking, disconnecting the Windows session, or suspending the machine pauses tracking.

Group by project name, mainly useful for IDE windows:

```powershell
mfeeder day -p
```

Show current exclusions:

```powershell
mfeeder get ex
```

Add an exclusion:

```powershell
mfeeder ex add chrome
```

Remove an exclusion:

```powershell
mfeeder ex rm chrome
```

## Config

The config file contains a comma-separated list of excluded executable names, window titles, or window classes:

```text
EXCLUSIONS=chrome,explorer,WindowsTerminal
```

Executable names match regardless of case, with or without `.exe`. Titles and classes match exactly, including spaces inside a title. The daemon checks for changes every two seconds. When an exclusion takes effect, it closes the tracked window's current interval. Earlier recordings remain in the report.

Save the file as UTF-8, with or without a BOM. Keep the `EXCLUSIONS=` line even if the list is empty. If that line is missing, the daemon reports an error at startup. During a reload it keeps the last valid exclusions.

## Build From Source

Requirements:

- Go 1.26 or later
- Windows

Create the output folder:

```powershell
mkdir dist
```

Build the daemon:

```powershell
go build -ldflags="-H=windowsgui" -o .\dist\mfeederd.exe .\daemon\
```

`-H=windowsgui` prevents Windows from opening a console window when the daemon starts.

Build the CLI:

```powershell
go build -o .\dist\mfeeder.exe .\cli\
```

After building both executables for Windows x64, compile `dist\mfeeder-setup.exe` from the repository root with Inno Setup 6.7 and `ISCC.exe` on your `Path`.

```powershell
ISCC.exe /DAppVersion=1.1.0 .\installer\mfeeder.iss
```

## GitHub Actions

- Pushing to `test` runs `go vet ./...` and `go test -v ./...` on Windows. To try that branch on your laptop, build its executables with the commands above.
- Pushing to `main` runs the same checks, then uploads both executables as an artifact on the **Build** workflow run.
- To publish a GitHub release, run the **Release** workflow manually with a new version such as `v1.1.0`. It tests and builds `main`, compiles and checks the Windows installer with Inno Setup, and attaches `mfeeder-setup.exe` and both standalone executables to the release.

## Notes

This is a local tool. It does not upload data anywhere.

The binaries can be installed in any stable folder. Runtime data is stored under `%LOCALAPPDATA%\mfeeder`.

## Uninstall

In Windows **Settings → Apps → Installed apps**, select **mfeeder** and choose **Uninstall**. This stops the daemon and removes the installed executables, shortcuts, scheduled task, and the `Path` entry added by Setup. The database, configuration, and logs remain in the data folder. Delete that folder separately if you want to erase your local history and settings.

For a manual installation, stop the daemon, remove any scheduled task you created for it, and delete the standalone executables.
