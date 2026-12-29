#requires -Version 7.0
# Run before mygo build -platform windows/amd64. Native output stays under target.
[CmdletBinding()]
param(
    [switch]$TestWorker,
    [ValidatePattern('^[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$')][string]$ReleaseVersion
)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path "$PSScriptRoot\..").Path
$out = Join-Path $root 'target\remote'
$release = "$out\build\Release"
$resources = "$root\go\resources\windows-amd64"
$unlock = "$release\hppet-unlock.dll"
$envNames = 'TAILRTC_MBEDTLS_PREFIX','CGO_ENABLED','HPPET_MEDIA_DLL','HPPET_TEST_WORKER'
$saved = @{}
foreach ($key in $envNames) { $saved[$key] = [Environment]::GetEnvironmentVariable($key) }

function Assert-RemoteResult([string]$phase) {
    if ($LASTEXITCODE -ne 0) { throw "$phase failed ($LASTEXITCODE)" }
}
Push-Location "$root\go"
try {
    if ((go env GOOS) -ne 'windows' -or (go env GOARCH) -ne 'amd64') { throw 'Requires Windows x64' }
    $env:TAILRTC_MBEDTLS_PREFIX = "$out\mbedtls"
    & "$PSScriptRoot\upstream\tailrtc\scripts\build_mbedtls_min.ps1" -CacheDir "$out\cache" -InstallDir "$out\mbedtls"
    Assert-RemoteResult 'Mbed TLS'
    $tarball = "$out\cache\mbedtls-3.6.4.tar.bz2"
    if ((Get-FileHash -LiteralPath $tarball).Hash -ne 'ec35b18a6c593cf98c3e30db8b98ff93e8940a8c4e690e66b41dfc011d678110') {
        throw 'Mbed TLS source verification failed'
    }
    $fixture = ''
    if (Get-Command ffmpeg.exe -ErrorAction SilentlyContinue) {
        $fixture = "$out\test.h264"
        ffmpeg.exe -loglevel error -y -f lavfi -i testsrc2=size=640x360:rate=30 -frames:v 1 -c:v libx264 -profile:v baseline -tune zerolatency -f h264 $fixture
        Assert-RemoteResult 'ffmpeg'
    }
    cmake -S $PSScriptRoot -B "$out\build" -A x64 "-DTEST_H264:FILEPATH=$fixture"
    Assert-RemoteResult 'CMake configure'
    cmake --build "$out\build" --config Release --parallel
    Assert-RemoteResult 'MSVC build'
    ctest --test-dir "$out\build" -C Release --output-on-failure
    Assert-RemoteResult 'TailRTC tests'

    $env:CGO_ENABLED = '1'
    $env:HPPET_MEDIA_DLL = "$release\hppet-media.dll"
    $flags = '-H=windowsgui -s -w'
    if ($ReleaseVersion) {
        if ((Get-Content -Raw -LiteralPath "$root\go\mygo.json" | ConvertFrom-Json).version -ne $ReleaseVersion) {
            throw 'The release version must match the hppet version'
        }
        $flags += " -X main.releaseVersion=$ReleaseVersion"
    }
    go build -trimpath -ldflags $flags -o "$release\hppet-remote.exe" ./cmd/hppet-remote
    Assert-RemoteResult 'cgo build'
    if (!(Test-Path -LiteralPath $unlock)) { throw "Missing Credential Provider: $unlock" }
    go test -count=1 ./cmd/hppet-remote ./internal/remote
    Assert-RemoteResult 'remote tests'
    if ($TestWorker) {
        go test -c -o "$release\remote.test.exe" ./internal/remote
        Assert-RemoteResult 'IPC test build'
        $env:HPPET_TEST_WORKER = '1'
        & "$release\remote.test.exe" '-test.run=^TestWorkerPipe$'
        Assert-RemoteResult 'worker IPC test'
    }
    New-Item -ItemType Directory -Force -Path $resources | Out-Null
    Copy-Item -LiteralPath "$release\hppet-remote.exe","$release\hppet-media.dll","$unlock" -Destination $resources -Force
} finally {
    foreach ($key in $envNames) { [Environment]::SetEnvironmentVariable($key, $saved[$key]) }
    Pop-Location
}
