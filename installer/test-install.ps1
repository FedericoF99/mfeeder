param([Parameter(Mandatory)] [string] $SetupPath)

$ErrorActionPreference = 'Stop'
$setup = (Resolve-Path $SetupPath).Path
$root = Join-Path ([System.IO.Path]::GetTempPath()) "mfeeder setup test $([guid]::NewGuid())"
$installDir = Join-Path $root 'Programs'
$previousDataDir = $env:MFEEDER_DATA_DIR
$taskName = 'mfeederd-' + [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
$uninstaller = Join-Path $installDir 'unins000.exe'
$cli = Join-Path $installDir 'mfeeder.exe'
$userPath = { [Environment]::GetEnvironmentVariable('Path', 'User') }
$originalPath = [string](& $userPath)
$environmentKey = 'HKCU:\Environment'
$userEnvironment = Get-Item -LiteralPath $environmentKey -ErrorAction SilentlyContinue
$expectedPathKind = if ($userEnvironment -and 'Path' -in $userEnvironment.GetValueNames()) {
    $userEnvironment.GetValueKind('Path')
} else {
    [Microsoft.Win32.RegistryValueKind]::ExpandString
}

if ((Test-Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\mfeeder_is1') -or
    (Get-ScheduledTask -TaskPath '\' -TaskName @($taskName, 'mfeederd') -ErrorAction SilentlyContinue)) {
    throw 'The installer test requires a Windows account without an existing mfeeder installation or task'
}

function Invoke-Installer($File, $Arguments, $LogName) {
    $log = Join-Path $root $LogName
    $process = Start-Process $File -ArgumentList ($Arguments + @(
        '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', ('/LOG="{0}"' -f $log)
    )) -Wait -PassThru
    if ($process.ExitCode -ne 0) {
        if (Test-Path $log) { Get-Content $log | Write-Host }
        throw "$File exited with code $($process.ExitCode)"
    }
}

function Assert-DataUnchanged {
    if ((Get-FileHash $database).Hash -ne $databaseHash -or
        (Get-FileHash $config).Hash -ne $configHash) {
        throw 'Installer changed the database or configuration'
    }
}

New-Item $root -ItemType Directory | Out-Null
try {
    $env:MFEEDER_DATA_DIR = Join-Path $root 'Data'
    $installArguments = @('/SP-', ('/DIR="{0}"' -f $installDir), '/TASKS=autostart')
    Invoke-Installer $setup $installArguments 'install.log'
    & $cli day
    if ($LASTEXITCODE -ne 0) { throw 'Installed CLI could not create the database' }

    $config = Join-Path $env:MFEEDER_DATA_DIR 'mfeeder.conf'
    $database = Join-Path $env:MFEEDER_DATA_DIR 'mfeeder.db'
    Set-Content -LiteralPath $config -Value 'EXCLUSIONS=installer-test' -Encoding utf8
    $configHash = (Get-FileHash $config).Hash
    $databaseHash = (Get-FileHash $database).Hash

    Invoke-Installer $setup $installArguments 'upgrade.log'
    Assert-DataUnchanged
    $exclusions = & $cli get ex
    if ($LASTEXITCODE -ne 0 -or $exclusions -ne 'EXCLUSIONS=installer-test') {
        throw 'Installed CLI could not read the existing configuration'
    }
    $managedEntries = ((& $userPath) -split ';') -eq $installDir
    if (@($managedEntries).Count -ne 1) { throw 'Expected one installer-managed PATH entry' }
    if ((Get-Item -LiteralPath $environmentKey).GetValueKind('Path') -ne $expectedPathKind) {
        throw 'Installer changed the registry type of the user PATH'
    }
    $task = Get-ScheduledTask -TaskName $taskName
    if ($task.Principal.RunLevel -ne 'Limited' -or $task.Principal.LogonType -ne 'Interactive' -or
        $task.Actions.Execute -ne (Join-Path $installDir 'mfeederd.exe')) {
        throw 'Expected an interactive daemon task with standard privileges'
    }

    Invoke-Installer $uninstaller @() 'uninstall.log'
    Assert-DataUnchanged
    if ((Test-Path $cli) -or ([string](& $userPath) -cne $originalPath) -or
        (Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue)) {
        throw 'Uninstall left the CLI, PATH entry, or scheduled task in place'
    }
} finally {
    $env:MFEEDER_DATA_DIR = $previousDataDir
    if (Test-Path $uninstaller) {
        Invoke-Installer $uninstaller @() 'cleanup.log'
    }
    Remove-Item -LiteralPath $root -Recurse -Force
}
