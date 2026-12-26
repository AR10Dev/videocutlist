$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if (-not $IsWindows -or $env:GITHUB_ACTIONS -ne 'true') {
    throw 'Run only on a disposable Windows Actions runner'
}
$program = "$env:LOCALAPPDATA\Programs\VideoCutList"
$exe = "$program\VideoCutList.exe"
$tools = "$program\tools"
$uninstaller = "$program\Uninstall.exe"
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'VideoCutList.lnk'
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\VideoCutList'
$data = "$env:APPDATA\VideoCutList"
foreach ($path in $program, $shortcut, $key, $data) {
    if (Test-Path -LiteralPath $path) { throw "Expected a clean runner: $path already exists" }
}

$info = ConvertFrom-StringData (Get-Content dist/BUILDINFO.txt -Raw)
$setup = (Get-Item "dist/VideoCutList-$($info.version)-windows-amd64-setup.exe").FullName
function Install-App {
    $install = Start-Process $setup '/S' -Wait -PassThru
    if ($install.ExitCode) { throw "Installer failed: $($install.ExitCode)" }
    if ((Get-FileHash "$tools\ffmpeg.exe").Hash -ne $info.ffmpeg_sha256 -or
        (Get-FileHash "$tools\ffprobe.exe").Hash -ne $info.ffprobe_sha256) {
        throw 'Unexpected installed media tools'
    }
    if ([Environment]::GetEnvironmentVariable('Path', 'User') -ne $userPath) { throw 'Installer changed PATH' }
}
Install-App
foreach ($file in 'NOTICE.txt', 'FFmpeg-COPYING.txt', 'FFmpeg-LICENSE.md', 'x264-COPYING.txt',
    'source\build-media-tools.sh', 'source\ffmpeg.tar.xz', 'source\x264.tar.xz') {
    if ((Get-Item "$tools\$file").Length -eq 0) { throw "Empty $file" }
}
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

# Hide runner-provided codecs from the editor without changing the user or machine PATH.
$originalPath = $env:Path
$env:Path = "$env:SystemRoot\System32;$env:SystemRoot"
if (Get-Command ffmpeg, ffprobe -ErrorAction SilentlyContinue) { throw 'Found system media tools' }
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
    foreach ($name in 'ffmpeg', 'ffprobe') {
        try {
            $handle = [IO.File]::OpenWrite("$tools\$name.exe")
            $handle.Dispose()
            throw "Workspace did not lock $name"
        } catch [IO.IOException] {
            # The validated copy must remain read-only throughout the session.
        }
    }
    if (-not $app.CloseMainWindow() -or -not $app.WaitForExit(15000) -or $app.ExitCode) {
        throw 'Editor did not shut down cleanly'
    }
} finally {
    $env:Path = $originalPath
    if (-not $app.HasExited) { $app.Kill($true) }
}

if ((Get-Item $database).Length -eq 0) { throw 'Empty workspace database' }
$before = Get-FileHash $database, $profiles
# A running tool must not cause partial removal. NSIS may run a temporary child uninstaller.
$lock = [IO.File]::OpenRead("$tools\ffprobe.exe")
try {
    Start-Process $uninstaller '/S' -Wait
    foreach ($path in $exe, $key, $uninstaller, "$tools\ffmpeg.exe") {
        if (-not (Test-Path -LiteralPath $path)) { throw "Partial uninstall: $path" }
    }
} finally { $lock.Dispose() }

$outside = (New-Item -ItemType Directory "$env:RUNNER_TEMP\Unrelated").FullName
Set-Content "$outside\ffmpeg.exe" 'unrelated'
Move-Item $tools "$program\original"
$junction = New-Item -ItemType Junction -Path $tools -Target $outside
try {
    Start-Process $uninstaller '/S' -Wait
    if (-not (Test-Path $exe) -or (Get-Content "$outside\ffmpeg.exe") -ne 'unrelated') {
        throw 'Uninstall followed a directory junction'
    }
} finally {
    $junction.Delete()
    Move-Item "$program\original" $tools
}

# A second install repairs an incomplete pair, without touching project or user files.
$sentinel = "$tools\keep.txt"
Set-Content $sentinel 'user file'
Remove-Item "$tools\ffprobe.exe"
Install-App
$env:VCL_TEST_FFMPEG = '1'
$env:Path = "$tools;$originalPath"
try {
    foreach ($name in 'ffmpeg', 'ffprobe') {
        if ((Get-Command $name).Source -ne "$tools\$name.exe") { throw "Wrong $name" }
    }
    go test -count=1 -v ./internal/fdinput ./internal/export -run '^Test(SeekableStdin|Platform)'
    if ($LASTEXITCODE) { throw 'Bundled media processing failed' }
    go test -count=1 ./internal/desktop
    if ($LASTEXITCODE) { throw 'Desktop sessions failed' }
} finally { $env:Path = $originalPath }

$uninstall = Start-Process $uninstaller '/S' -Wait -PassThru
if ($uninstall.ExitCode) { throw "Uninstall failed: $($uninstall.ExitCode)" }
if ((Get-Content $sentinel) -ne 'user file') { throw 'Uninstall changed an unrelated file' }
if ([Environment]::GetEnvironmentVariable('Path', 'User') -ne $userPath) { throw 'Uninstall changed PATH' }
Remove-Item $sentinel
# Non-recursive deletion fails if any installed files or source directories survived.
[IO.Directory]::Delete($tools)
[IO.Directory]::Delete($program)
foreach ($path in $program, $shortcut, $key) {
    if (Test-Path -LiteralPath $path) { throw "Uninstall left $path" }
}
foreach ($file in $before) {
    if ((Get-FileHash $file.Path).Hash -ne $file.Hash) { throw "Upgrade or uninstall changed $($file.Path)" }
}
