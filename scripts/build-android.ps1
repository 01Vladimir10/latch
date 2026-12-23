<#
.SYNOPSIS
  Builds the Android app: build\bin\Latch.apk, or with -TestHooks the debug
  build that the end-to-end test uses, build\bin\Latch-test.apk. Needs the
  Android SDK with an NDK, and Android Studio's Java.
#>
param([switch]$TestHooks)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot)

if (-not $env:ANDROID_HOME) { $env:ANDROID_HOME = "$env:LOCALAPPDATA\Android\Sdk" }
$env:ANDROID_NDK_HOME = (Get-ChildItem "$env:ANDROID_HOME\ndk" -Directory | Sort-Object { [version]$_.Name } | Select-Object -Last 1).FullName
$env:JAVA_HOME = "$env:ProgramFiles\Android\Android Studio\jbr"
$tools = Join-Path $PWD 'build\tools'
$env:PATH = "$tools;$env:JAVA_HOME\bin;$env:PATH"

# The signing key identifies the app to Android and Google. Losing it means
# phones have to remove Latch before they can install a newer build.
$signing = 'android\signing'
if (-not (Test-Path "$signing\latch.jks")) {
    New-Item -ItemType Directory -Force $signing | Out-Null
    $password = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(24))
    $env:LATCH_KEY_PASSWORD = $password
    & keytool -genkeypair -alias latch -keyalg RSA -keysize 4096 -validity 20000 -dname 'CN=Latch' `
        -keystore "$signing\latch.jks" -storetype PKCS12 '-storepass:env' LATCH_KEY_PASSWORD 2>$null
    $env:LATCH_KEY_PASSWORD = $null
    if ($LASTEXITCODE) { throw 'The signing key could not be created' }
    "password=$password" | Set-Content "$signing\signing.properties"
    Write-Host "Created a signing key in $signing. Keep a backup of that folder."
}

$mobile = go list -m -f '{{.Version}}' golang.org/x/mobile
if (-not (Test-Path "$tools\gomobile.exe") -or (go version -m "$tools\gomobile.exe") -notmatch [regex]::Escape($mobile)) {
    $env:GOBIN = $tools
    go install "golang.org/x/mobile/cmd/gomobile@$mobile" "golang.org/x/mobile/cmd/gobind@$mobile"
    if ($LASTEXITCODE) { throw 'gomobile could not be installed' }
}
New-Item -ItemType Directory -Force android\app\libs, build\bin | Out-Null
gomobile bind '-target=android/arm64,android/amd64' -androidapi 30 -javapkg app.latch -trimpath -ldflags '-s -w' -o android\app\libs\core.aar ./mobile
if ($LASTEXITCODE) { throw 'The core could not be built' }
Remove-Item android\app\libs\core-sources.jar -ErrorAction Ignore

$kind = $TestHooks ? 'debug' : 'release'
$task = $TestHooks ? @('assembleDebug') : @('assembleRelease', 'lintRelease')
& android\gradlew.bat -p android --console=plain -q @task
if ($LASTEXITCODE) { throw 'The app could not be built' }
$apk = $TestHooks ? 'build\bin\Latch-test.apk' : 'build\bin\Latch.apk'
Copy-Item "android\app\build\outputs\apk\$kind\app-$kind.apk" $apk
Write-Host "$apk  $((Get-FileHash $apk).Hash)"
