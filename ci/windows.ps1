# Run from the repository root after the consolidated checks.
param(
    [Parameter(Mandatory)][string]$OutputDirectory,
    [switch]$PrepareOnly,
    [string]$Compiler = "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe",
    [string]$DependencyDirectory = "$env:LOCALAPPDATA\LifeOS-Build"
)
$ErrorActionPreference='Stop'
$version=((Get-Content mobile/lib/desktop_services.dart | Select-String "^const _desktopVersion = '(\d+\.\d+\.\d+)';").Matches[0].Groups[1].Value)
if (!$version) {throw 'Windows version missing'}
$versionParts=$version.Split('.')
$expectedBuild=10000*[int]$versionParts[0]+100*[int]$versionParts[1]+[int]$versionParts[2]
if (!(Select-String -Path mobile/lib/desktop_services.dart -Pattern "^const _desktopBuild = $expectedBuild;$" -Quiet)) {
    throw 'Windows build number does not match the installer version'
}
if (!(Select-String -Path mobile/pubspec.yaml -Pattern ("^version: "+[regex]::Escape($version)+"\+") -Quiet)) {
    throw 'Windows and Android versions must agree'
}
$bundle=Join-Path $OutputDirectory "LifeOS-$version-Setup-x64.exe"
$release='mobile/build/windows/x64/runner/Release'
if (!(Test-Path "$release/LifeOS.exe")) {throw 'Build the Flutter Windows release first'}
if (!(Test-Path -LiteralPath $Compiler)) {throw 'Supply -Compiler with the path to Inno Setup 6.7.4 ISCC.exe'}
New-Item -ItemType Directory -Path $OutputDirectory,$DependencyDirectory -Force | Out-Null
$msi=Join-Path $DependencyDirectory 'wireguard-amd64-1.1.1.msi'
if (!(Test-Path -LiteralPath $msi)) {
    Invoke-WebRequest 'https://download.wireguard.com/windows-client/wireguard-amd64-1.1.1.msi' -OutFile $msi
}
$signature=Get-AuthenticodeSignature -LiteralPath $msi
if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch '^CN=WireGuard LLC,' -or
    (Get-FileHash -LiteralPath $msi).Hash -ne '7BFED60AD61B785C914B38B61555A975488E1D3EC472DBFB2FCDF498FCA75242') {
    throw 'WireGuard MSI failed signature or checksum verification'
}
$edge=Join-Path $DependencyDirectory 'MicrosoftEdgeWebView2RuntimeInstallerX64.exe'
if (!(Test-Path -LiteralPath $edge)) {
 Invoke-WebRequest 'https://go.microsoft.com/fwlink/?linkid=2124701' -OutFile $edge
}
$cert=Get-AuthenticodeSignature -LiteralPath $edge
if($cert.Status -ne 'Valid' -or $cert.SignerCertificate.Subject -notmatch '^CN=Microsoft Corporation,' -or (Get-Item $edge).Length -lt 100MB){throw 'Invalid offline WebView2 runtime'}
$gatewayFlags = "-s -w -H=windowsgui"
foreach ($name in 'host','gatewayPublic','gatewayEndpoint','gatewayExit') {
    $value = [Environment]::GetEnvironmentVariable("LIFEOS_SHIELD_$($name.ToUpperInvariant())")
    if ($value) {
        if ($value -notmatch '^[a-zA-Z0-9.+/:=_-]+$') { throw 'Invalid Shield configuration' }
        $gatewayFlags += " -X main.$name=$value"
    }
}
go build -trimpath -ldflags="$gatewayFlags" -o "$release/ShieldVPN.exe" ./cmd/shieldlink
if ($LASTEXITCODE) {throw 'ShieldLink build failed'}
Copy-Item mobile/windows/GETTING-STARTED.txt -Destination $release
Copy-Item docs/third-party-notices.txt -Destination $release
$vs=& "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe" -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
$crt=Get-Item "$vs\VC\Redist\MSVC\*\x64\Microsoft.VC*.CRT" | Sort-Object FullName -Descending | Select-Object -First 1
if(!$crt){throw 'Visual C++ Redistributable missing'}
Copy-Item "$($crt.FullName)\*.dll" -Destination $release
foreach ($file in @('data/app.so','data/icudtl.dat','data/flutter_assets/AssetManifest.bin','flutter_windows.dll',
        'webview_flutter_windows_plugin.dll','ShieldVPN.exe','vcruntime140.dll','msvcp140.dll','libmpv-2.dll','pdfium.dll','pdfrx_pdfium_gate.dll',
        'flutter_secure_storage_windows_plugin.dll','local_auth_windows_plugin.dll')) {
    if (!(Test-Path -LiteralPath "$release/$file")) {throw "Incomplete release. Missing $file"}
}
& $Compiler /Qp "/DVersion=$version" "/DReleaseDir=$(Resolve-Path $release)" "/DWireGuard=$(Resolve-Path $msi)" "/DEdge=$(Resolve-Path $edge)" "/O$(Resolve-Path $OutputDirectory)" mobile/windows/LifeOS.iss
if ($LASTEXITCODE -or !(Test-Path -LiteralPath $bundle)) {throw 'Windows installer build failed'}
if ($PrepareOnly) {
    # The GitHub build runner does not have access to a signing key.
    $blocks = dart mobile/tool/windows_index.dart (Resolve-Path -LiteralPath $bundle).Path
    if ($LASTEXITCODE -or !$blocks -or $blocks -isnot [string] -or $blocks.Length -gt 54KB) {throw 'Invalid Windows block map'}
    [IO.File]::WriteAllText((Join-Path $OutputDirectory 'blocks.txt'),$blocks,[Text.Encoding]::ASCII)
    return
}
$hash=(Get-FileHash $bundle).Hash.ToLowerInvariant()
$code=$expectedBuild
$bytes=(Get-Item $bundle).Length
$key="$env:LOCALAPPDATA\LifeOS-Build\updates.dpapi"
$payload="LifeOS-Setup-x64`n$version`n$code`n$hash`n$bytes"
# The release signing identity is bound to the Windows build user. Never pass it on the command line.
$sign=@'
const c=require('node:crypto'),fs=require('node:fs');
const key=c.createPrivateKey({key:Buffer.from(fs.readFileSync(0,'utf8'),'base64'),type:'pkcs8',format:'der'});
if(c.createPublicKey(key).export({format:'jwk'}).x!=='S1olxPOyCI3bgQ_aX62o4yryu88XpJXTRCWGz2pYRv8')process.exit(2);
console.log(c.sign(null,Buffer.from(process.argv[1],'base64'),key).toString('base64'));
'@
function New-ReleaseSignature([string]$message) {
    $signed=[Convert]::ToBase64String([Security.Cryptography.ProtectedData]::Unprotect([IO.File]::ReadAllBytes($key),$null,'CurrentUser')) | node -e $sign ([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($message)))
    if ($LASTEXITCODE -or !$signed) {throw 'Windows update signing failed'}
    return $signed
}
$sig = New-ReleaseSignature $payload
# One compact index for all previous releases, in the existing manifest.
$blocks = dart mobile/tool/windows_index.dart (Resolve-Path -LiteralPath $bundle).Path
if ($LASTEXITCODE -or !$blocks -or $blocks -isnot [string] -or $blocks.Length -gt 54KB) { throw 'Windows update index failed' }
$sha = [Security.Cryptography.SHA256]::Create()
try {
    $blocksHash = -join ($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($blocks)) | ForEach-Object { $_.ToString('x2') })
} finally { $sha.Dispose() }
$blocksSignature = New-ReleaseSignature "LifeOS-Blocks-v1`n$hash`n$blocksHash"
$notes=Get-Content -Raw -Encoding UTF8 mobile/assets/updates/notes.json | ConvertFrom-Json
if ($notes.version -ne $version) {throw 'Windows release notes missing'}
$manifest=@{versionName=$version; releaseNotes=(($notes.highlights | ForEach-Object {$_.title}) -join ' · '); versionCode=$code; sha256=$hash; sizeBytes=$bytes; signature=$sig; blocksV1=$blocks; blocksSignature=$blocksSignature} | ConvertTo-Json -Compress
if ([Text.Encoding]::UTF8.GetByteCount($manifest) -ge 64KB) {throw 'Windows release manifest too large'}
[IO.File]::WriteAllText((Join-Path $OutputDirectory 'windows.json'),$manifest)
dart mobile/tool/windows_index.dart verify (Join-Path $OutputDirectory 'windows.json')
if ($LASTEXITCODE) {throw 'Signed Windows block index verification failed'}
Get-FileHash $bundle
