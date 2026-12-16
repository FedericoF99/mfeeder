param(
    [Parameter(Mandatory)]
    [ValidatePattern('\Av[0-9]+\.[0-9]+\.[0-9]+\z')]
    [string] $Version
)

$ErrorActionPreference = 'Stop'
$compiler = Get-Command ISCC.exe -CommandType Application -ErrorAction SilentlyContinue
$iscc = if ($compiler) { $compiler.Source } else {
    Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6\ISCC.exe'
}
if (-not (Test-Path -LiteralPath $iscc -PathType Leaf)) {
    throw 'Inno Setup compiler not found'
}

$previousGoArch = $env:GOARCH
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    $env:GOARCH = 'amd64'
    New-Item -Path dist -ItemType Directory -Force | Out-Null

    go build -ldflags='-H=windowsgui' -o ./dist/mfeederd.exe ./daemon/
    if ($LASTEXITCODE -ne 0) { throw "Daemon build failed with exit code $LASTEXITCODE" }

    go build -o ./dist/mfeeder.exe ./cli/
    if ($LASTEXITCODE -ne 0) { throw "CLI build failed with exit code $LASTEXITCODE" }

    & $iscc "/DAppVersion=$($Version.Substring(1))" ./installer/mfeeder.iss
    if ($LASTEXITCODE -ne 0) { throw "Installer build failed with exit code $LASTEXITCODE" }

    ./installer/test-install.ps1 -SetupPath ./dist/mfeeder-setup.exe
} finally {
    $env:GOARCH = $previousGoArch
    Pop-Location
}
