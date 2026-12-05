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

Download the latest release from the GitHub Releases page.

The release contains:

```text
mfeeder.exe
mfeederd.exe
```

Create a folder, for example:

```text
C:\mfeeder
```

Put these files inside it:

```text
C:\mfeeder\mfeeder.exe
C:\mfeeder\mfeederd.exe
```

### Configure the daemon in Task Scheduler:

To start it automatically with Windows, use Task Scheduler:

1. Open **Task Scheduler**
2. Click **Create Task**
3. In **General**:
   - name: `mfeederd`
   - enable **Run only when user is logged on**
   - leave **Run with highest privileges** unchecked for normal desktop tracking
4. In **Triggers**:
   - add a new trigger
   - begin the task: **At log on**
5. In **Actions**:
   - action: **Start a program**
   - program:
     ```text
     C:\mfeeder\mfeederd.exe
     ```
   - start in:
     ```text
     C:\mfeeder
     ```
6. In **Conditions**:
   - disable conditions you do not want, for example "start only if on AC power"
7. In **Settings**:
   - enable **Allow task to be run on demand**
   - enable **Run task as soon as possible after a scheduled start is missed**
8. Save the task
9. Right click the task and choose **Run** to test it

The `Start in` value is not required for data files anymore, but it is still a good idea to keep it set to the install folder.
The first run creates the default config file if it does not exist.
If you want to run `mfeeder.exe` from any terminal, add this folder to the Windows `Path` environment variable:

```text
C:\mfeeder
```

One way to do it:

1. Open the Windows Start menu
2. Search **Environment Variables**
3. Open **Edit environment variables for your account**
4. Select `Path`
5. Click **Edit**
6. Click **New**
7. Add:
   ```text
   C:\mfeeder
   ```
8. Save everything
9. Open a new terminal

Then check:

```powershell
mfeeder --help
```

## Updating an existing installation

1. Stop the running daemon and close the CLI. If you use Task Scheduler, end the running task and wait for `mfeederd.exe` to exit.
2. Back up the data folder (`%LOCALAPPDATA%\mfeeder` or your `MFEEDER_DATA_DIR` override).
3. Replace both executables, keep the same data folder, and start the task again.

You can keep your existing `mfeeder.db`. Starting the daemon or running `mfeeder day` upgrades a version 0 database to version 1 in a single SQLite transaction. The reports use the stored daily totals for older recordings, including any inaccurate durations recorded at the time. New recordings use `window_intervals` to store the start and last confirmed end of each opening and focus interval. To roll back, stop the daemon and restore the backup together with the old binaries.

### Checking the update on Windows

1. Start the daemon. Run `mfeeder day -e` and note the current `TIME FOCUSED` for a tracked application such as Notepad. If it has no row yet, start from zero.
2. Keep the application in the foreground for one minute, then press **Win+L** and leave the desktop locked for two minutes.
3. Unlock Windows, use the same application for one more minute, then switch to the terminal and run `mfeeder day -e` again. Its focus total should have increased by about two minutes. The two minutes spent at the lock screen should add zero.

Repeat the same check with sleep and resume. If you use Remote Desktop, also try disconnecting and reconnecting to the same session.

## Usage

The examples below assume `C:\mfeeder` is in the Windows `Path`.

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

## GitHub Actions

- Pushing to `test` runs `go vet ./...` and `go test -v ./...` on Windows. To try that branch on your laptop, build its executables with the commands above.
- Pushing to `main` runs the same checks, then uploads both executables as an artifact on the **Build** workflow run.
- To publish a GitHub release, run the **Release** workflow manually with a new version such as `v0.1.0`. It tests and builds `main` and attaches both executables to the release.

## Notes

This is a local tool. It does not upload data anywhere.

The binaries can be installed in any stable folder. Runtime data is stored under `%LOCALAPPDATA%\mfeeder`.

## Uninstall

To remove mfeeder:

1. Delete the `mfeederd` task from Task Scheduler
2. Delete the install folder, for example:
   ```text
   C:\mfeeder
   ```
3. Optionally delete local data:
   ```text
   %LOCALAPPDATA%\mfeeder
   ```
