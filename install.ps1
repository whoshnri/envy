# envy installer for Windows. No Go toolchain needed.
#
#   irm https://raw.githubusercontent.com/whoshnri/envy/main/install.ps1 | iex
#
# To pass options, download the script first:
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/whoshnri/envy/main/install.ps1))) -NoGuard
#
# Installs the envy binary (checksum-verified), the skill into
# ~\.claude\skills\envy, and the Claude Code guard (hook + deny rules).
param(
    [string]$Version = "latest",
    [string]$BinDir = "$env:LOCALAPPDATA\Programs\envy",
    [switch]$NoSkill,
    [switch]$NoGuard
)
$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"

$repo = "whoshnri/envy"
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
if ($Version -eq "latest") {
    $base = "https://github.com/$repo/releases/latest/download"
} else {
    if (-not $Version.StartsWith("v")) { $Version = "v$Version" }
    $base = "https://github.com/$repo/releases/download/cli/$Version"
}

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("envy-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    $sums = (Invoke-WebRequest "$base/checksums.txt" -UseBasicParsing).Content -split "`n"
    function Confirm-Checksum($file, $name) {
        $line = $sums | Where-Object { ($_ -split '\s+')[1] -in @($name, "*$name") } | Select-Object -First 1
        if (-not $line) { throw "no checksum listed for $name" }
        $want = ($line -split '\s+')[0]
        $got = (Get-FileHash $file -Algorithm SHA256).Hash.ToLower()
        if ($got -ne $want) { throw "checksum mismatch for $name; refusing to install" }
    }

    $asset = "envy_windows_$arch.zip"
    Write-Host "envy-install: downloading $asset ($Version)"
    Invoke-WebRequest "$base/$asset" -OutFile "$tmp\$asset" -UseBasicParsing
    Confirm-Checksum "$tmp\$asset" $asset
    Expand-Archive "$tmp\$asset" -DestinationPath "$tmp\x"
    New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
    Copy-Item "$tmp\x\envy.exe" "$BinDir\envy.exe" -Force
    $envy = "$BinDir\envy.exe"
    Write-Host "envy-install: installed $(& $envy version) to $envy"

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (($userPath -split ";") -notcontains $BinDir) {
        [Environment]::SetEnvironmentVariable("Path", "$userPath;$BinDir", "User")
        Write-Host "envy-install: added $BinDir to your user PATH (open a new terminal)"
    }

    if (-not $NoSkill) {
        $skillDir = Join-Path $HOME ".claude\skills\envy"
        New-Item -ItemType Directory -Force -Path $skillDir | Out-Null
        Invoke-WebRequest "$base/SKILL.md" -OutFile "$tmp\SKILL.md" -UseBasicParsing
        Confirm-Checksum "$tmp\SKILL.md" "SKILL.md"
        Copy-Item "$tmp\SKILL.md" "$skillDir\SKILL.md" -Force
        Write-Host "envy-install: installed skill to $skillDir\SKILL.md"
    }

    if (-not $NoGuard) { & $envy guard install }
    Write-Host "envy-install: done"
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
