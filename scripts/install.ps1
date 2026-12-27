# Install memortex from a GitHub release on Windows (amd64).
#
# Usage (PowerShell):
#   irm https://raw.githubusercontent.com/shod/memortex/main/scripts/install.ps1 | iex
#
# Environment variables (all optional):
#   MEMORTEX_REPO         GitHub repository to install from, owner/name (default: shod/memortex)
#   MEMORTEX_VERSION      release tag to install, for example v0.1.0 (default: the latest release)
#   MEMORTEX_INSTALL_DIR  folder for the binaries (default: %LOCALAPPDATA%\Programs\memortex)
#   MEMORTEX_BASE_URL     download folder of the release (for tests; default: GitHub Releases)
#   MEMORTEX_NO_PATH      set to 1 to keep the user PATH as it is

# The script block keeps the settings and variables out of the caller session (irm | iex).
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # Invoke-WebRequest is very slow with the progress bar

    # Windows PowerShell 5.1 does not enable TLS 1.2 by default.
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $repo = $env:MEMORTEX_REPO
    if (-not $repo) { $repo = 'shod/memortex' }
    $binaries = @('memortex', 'memortex-tui', 'memortex-panel', 'memortex-tray')

    function Stop-Install([string]$message) {
        Write-Host "install.ps1: $message" -ForegroundColor Red
        throw $message
    }

    if ($env:PROCESSOR_ARCHITECTURE -ne 'AMD64' -and $env:PROCESSOR_ARCHITEW6432 -ne 'AMD64') {
        Stop-Install "no release build for Windows on $($env:PROCESSOR_ARCHITECTURE). Build from source: see docs/installation.md"
    }

    $installDir = $env:MEMORTEX_INSTALL_DIR
    if (-not $installDir) {
        $installDir = Join-Path $env:LOCALAPPDATA 'Programs\memortex'
    }

    # A running binary cannot be replaced on Windows. Programs from other folders do not matter.
    $prefix = [IO.Path]::GetFullPath($installDir).TrimEnd('\') + '\'
    $running = Get-Process -Name $binaries -ErrorAction SilentlyContinue |
        Where-Object { $_.Path -and $_.Path.StartsWith($prefix, [StringComparison]::OrdinalIgnoreCase) }
    if ($running) {
        $names = ($running | Select-Object -ExpandProperty ProcessName -Unique) -join ', '
        Stop-Install "stop these programs first, then run the installer again: $names"
    }

    $tag = $env:MEMORTEX_VERSION
    if (-not $tag) {
        try {
            $release = Invoke-RestMethod -UseBasicParsing -Uri "https://api.github.com/repos/$repo/releases/latest"
            $tag = $release.tag_name
        } catch {
            Stop-Install "cannot find the latest release: $($_.Exception.Message)"
        }
    }
    $version = $tag -replace '^v', ''

    $baseUrl = $env:MEMORTEX_BASE_URL
    if (-not $baseUrl) {
        $baseUrl = "https://github.com/$repo/releases/download/$tag"
    }
    $archive = "memortex_${version}_windows_amd64.zip"

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("memortex-" + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        Write-Host "Downloading memortex $tag for windows/amd64..."
        $zipPath = Join-Path $tmp $archive
        $sumPath = Join-Path $tmp 'checksums.txt'
        Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/$archive" -OutFile $zipPath
        Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/checksums.txt" -OutFile $sumPath

        $line = Get-Content $sumPath | Where-Object { ($_ -split '\s+')[1] -eq $archive } | Select-Object -First 1
        if (-not $line) {
            Stop-Install "checksums.txt has no line for $archive"
        }
        $expected = ($line -split '\s+')[0].ToLowerInvariant()
        $actual = (Get-FileHash -Algorithm SHA256 -Path $zipPath).Hash.ToLowerInvariant()
        if ($expected -ne $actual) {
            Stop-Install "checksum mismatch for $archive"
        }

        $extractDir = Join-Path $tmp 'x'
        Expand-Archive -Path $zipPath -DestinationPath $extractDir
        New-Item -ItemType Directory -Force -Path $installDir | Out-Null
        $installed = @()
        foreach ($bin in $binaries) {
            $src = Join-Path $extractDir "$bin.exe"
            if (Test-Path $src) {
                $dst = Join-Path $installDir "$bin.exe"
                Copy-Item -Force -Path $src -Destination $dst
                # Remove the "downloaded from the internet" mark, so SmartScreen does not ask on every start.
                Unblock-File -Path $dst
                $installed += $bin
            }
        }
        if ($installed.Count -eq 0) {
            Stop-Install 'the archive has no binaries'
        }
    } finally {
        Remove-Item -Recurse -Force -Path $tmp -ErrorAction SilentlyContinue
    }

    Write-Host "Installed to ${installDir}: $($installed -join ', ')"

    if ($env:MEMORTEX_NO_PATH -ne '1') {
        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        $parts = @()
        if ($userPath) {
            $parts = $userPath -split ';' | Where-Object { $_ }
        }
        if ($parts -notcontains $installDir) {
            [Environment]::SetEnvironmentVariable('Path', (($parts + $installDir) -join ';'), 'User')
            Write-Host "Added $installDir to the user PATH. Open a new terminal to use it."
        }
    }

    Write-Host ''
    Write-Host "Next: run 'memortex version', then follow docs/installation.md (First start)."
}
