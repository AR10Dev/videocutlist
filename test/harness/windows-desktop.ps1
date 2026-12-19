$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if (-not $IsWindows -or $env:GITHUB_ACTIONS -ne 'true') {
    throw 'Run only on a disposable Windows Actions runner'
}
$program = "$env:LOCALAPPDATA\Programs\VideoCutList"
$exe = "$program\VideoCutList.exe"
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'VideoCutList.lnk'
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\VideoCutList'
$data = "$env:APPDATA\VideoCutList"
foreach ($path in $program, $shortcut, $key, $data) {
    if (Test-Path -LiteralPath $path) { throw "Expected a clean runner: $path already exists" }
}

$info = ConvertFrom-StringData (Get-Content dist/BUILDINFO.txt -Raw)
$setup = (Get-Item "dist/VideoCutList-$($info.version)-windows-amd64-setup.exe").FullName
$install = Start-Process $setup '/S' -Wait -PassThru
if ($install.ExitCode) { throw "Installer failed: $($install.ExitCode)" }
if ((Get-FileHash $exe).Hash -ne $info.windows_exe_sha256) { throw 'Unexpected installed executable' }
if ((Get-ItemProperty $key).DisplayVersion -ne $info.version.Substring(1)) { throw 'Incorrect registered version' }
if (-not (Test-Path -LiteralPath $shortcut)) { throw 'Missing Start menu shortcut' }

# A saved local workspace exercises the embedded UI and Go bridge, not just the window frame.
$media = (New-Item -ItemType Directory "$env:RUNNER_TEMP\Sample media").FullName
$exports = (New-Item -ItemType Directory "$env:RUNNER_TEMP\Sample exports").FullName
$hash = [Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($media))
$id = [Convert]::ToHexString($hash).Substring(0, 32).ToLowerInvariant()
$profile = @{ id = $id; library = $media; exports = $exports; auto = $true }
$database = "$data\$id\library.db"
$null = New-Item -ItemType Directory $data
$profiles = "$data\workspaces.json"
$profile | ConvertTo-Json -AsArray | Set-Content $profiles -Encoding utf8NoBOM

$app = Start-Process $exe -PassThru
try {
    for ($i = 0; $i -lt 45; $i++) {
        $app.Refresh()
        if ($app.HasExited) { throw 'Editor exited during startup' }
        # Connect rewrites the profile with its defaults only after startup succeeds.
        if ($app.MainWindowTitle -eq 'VideoCutList' -and (Test-Path $database) -and
            (Select-String -LiteralPath $profiles -SimpleMatch '"saved"' -Quiet)) { break }
        Start-Sleep -Seconds 1
    }
    if ($i -eq 45) { throw 'Editor did not open the local workspace' }
    if (-not $app.CloseMainWindow() -or -not $app.WaitForExit(15000) -or $app.ExitCode) {
        throw 'Editor did not shut down cleanly'
    }
} finally {
    if (-not $app.HasExited) { $app.Kill($true) }
}

if ((Get-Item $database).Length -eq 0) { throw 'Empty workspace database' }
$before = Get-FileHash $database, $profiles
$uninstall = Start-Process "$program\Uninstall.exe" '/S' -Wait -PassThru
if ($uninstall.ExitCode) { throw "Uninstall failed: $($uninstall.ExitCode)" }
foreach ($path in $program, $shortcut, $key) {
    if (Test-Path -LiteralPath $path) { throw "Uninstall left $path" }
}
foreach ($file in $before) {
    if ((Get-FileHash $file.Path).Hash -ne $file.Hash) { throw "Uninstall changed $($file.Path)" }
}
