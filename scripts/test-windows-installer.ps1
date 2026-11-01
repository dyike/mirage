$ErrorActionPreference = 'Stop'
# Test orchestration with fake tools/certificates. No real keys are used and
# this test does not establish Authenticode trust for an actual release.
$fixture = Join-Path ([IO.Path]::GetTempPath()) ('mirage-signing-test-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path (Join-Path $fixture 'scripts') -Force | Out-Null
$build = Join-Path $fixture 'scripts\build-windows-installer.ps1'
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'build-windows-installer.ps1') -Destination $build
'{"version":"1.2.3","build":4}' | Set-Content -LiteralPath (Join-Path $fixture 'keel.json')
$signTool = Join-Path $fixture 'sign tool.ps1'
$compiler = Join-Path $fixture 'inno compiler.ps1'
@'
$global:mirageInstallerTest.calls.Add("$($args[0]):$(Split-Path $args[-1] -Leaf)")
$global:LASTEXITCODE = 0
if ($args[0] -eq 'verify' -and $global:mirageInstallerTest.failVerify) { $global:LASTEXITCODE = 1 }
'@ | Set-Content -LiteralPath $signTool
@'
$global:mirageInstallerTest.calls.Add('compile')
$global:mirageInstallerTest.compilerArgs = $args
[IO.File]::WriteAllText((Join-Path $global:mirageInstallerTest.root 'dist\Mirage-1.2.3.4-windows-amd64-setup.exe'), 'fake installer')
$global:LASTEXITCODE = 0
'@ | Set-Content -LiteralPath $compiler

function keel {
    $global:mirageInstallerTest.calls.Add('build')
    $stage = $args[[array]::IndexOf($args, '-o') + 1]
    New-Item -ItemType Directory -Path $stage -Force | Out-Null
    [IO.File]::WriteAllText((Join-Path $stage 'mirage.exe'), 'fake executable')
    $global:LASTEXITCODE = 0
}
function Get-Item {
    param([string]$LiteralPath)
    if ($LiteralPath -like 'Cert:*') { return [pscustomobject]@{ HasPrivateKey = $true; NotAfter = (Get-Date).AddDays(30) } }
    Microsoft.PowerShell.Management\Get-Item -LiteralPath $LiteralPath
}
function Get-AuthenticodeSignature {
    param([string]$LiteralPath)
    $state = $global:mirageInstallerTest
    $status = if ($state.signed) { 'Valid' } else { 'NotSigned' }
    $timestamp = if ($state.noTimestamp) { $null } else { [pscustomobject]@{} }
    [pscustomobject]@{ Status = $status; SignerCertificate = [pscustomobject]@{ Thumbprint = $state.thumbprint }; TimeStamperCertificate = $timestamp }
}
function Reset-Case([bool]$Signed) {
    $global:mirageInstallerTest = @{ root = $fixture; signed = $Signed; thumbprint = ('A' * 40); calls = [Collections.Generic.List[string]]::new() }
}
function Assert-Throws([scriptblock]$Action, [string]$Message) {
    try { & $Action } catch {
        if ($_.Exception.Message -notlike "*$Message*") { throw }
        return
    }
    throw "Expected failure: $Message"
}

try {
    Reset-Case $false
    Assert-Throws { & $build -CertificateThumbprint '' -RequireSignature } 'Release signing requires'
    if ($global:mirageInstallerTest.calls.Count) { throw 'Unsigned release guard ran build tools' }

    & $build -CertificateThumbprint '' -InnoSetupPath $compiler
    if ($global:mirageInstallerTest.compilerArgs -contains '/DSigning=1') { throw 'Development build tried to sign' }

    Reset-Case $true
    $signedArgs = @{ CertificateThumbprint = ('A' * 40); RequireSignature = $true; SignToolPath = $signTool; InnoSetupPath = $compiler }
    & $build @signedArgs
    $state = $global:mirageInstallerTest
    if (($state.calls -join ',') -ne 'build,sign:mirage.exe,verify:mirage.exe,compile,verify:Mirage-1.2.3.4-windows-amd64-setup.exe') {
        throw "Application was not signed and verified before packaging: $($state.calls -join ',')"
    }
    $signCommand = @($state.compilerArgs | Where-Object { $_ -like '/Smirage=*' })
    if ($state.compilerArgs -notcontains '/DSigning=1' -or $signCommand.Count -ne 1 -or $signCommand[0] -notlike '*$q*sign tool.ps1$q sign*/fd SHA256*/tr $q*$q /td SHA256*/d Mirage $f') {
        throw 'Inno signing command lost quoting, timestamping, or the filename placeholder'
    }
    $installer = Join-Path $fixture 'dist\Mirage-1.2.3.4-windows-amd64-setup.exe'
    $manifest = Get-Content -LiteralPath "$installer.manifest.json" -Raw | ConvertFrom-Json
    if (@($manifest.files).Count -ne 2 -or $manifest.files[0].file -ne 'windows-amd64/mirage.exe' -or $manifest.files[1].sha256 -ne (Get-FileHash -LiteralPath $installer).Hash.ToLowerInvariant()) {
        throw 'Release manifest does not describe the final packaged artifacts'
    }

    Reset-Case $true
    $global:mirageInstallerTest.failVerify = $true
    Assert-Throws { & $build @signedArgs } 'Signature verification failed'
    if ($global:mirageInstallerTest.calls.Contains('compile')) { throw 'Packaged an invalid application signature' }

    Reset-Case $true
    $global:mirageInstallerTest.noTimestamp = $true
    Assert-Throws { & $build @signedArgs } 'Missing trusted, timestamped signature'
    if ($global:mirageInstallerTest.calls.Contains('compile')) { throw 'Packaged an application without a timestamp' }
    Write-Host 'Windows installer orchestration tests passed (fake signing tools).'
} finally {
    Remove-Variable -Name mirageInstallerTest -Scope Global -ErrorAction SilentlyContinue
    $resolvedFixture = [IO.Path]::GetFullPath($fixture)
    $tempRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\') + '\'
    if (-not $resolvedFixture.StartsWith($tempRoot, [StringComparison]::OrdinalIgnoreCase) -or
        (Split-Path $resolvedFixture -Leaf) -notmatch '^mirage-signing-test-[0-9a-f]{32}$') { throw 'Invalid test cleanup target' }
    Remove-Item -LiteralPath $resolvedFixture -Recurse -Force
}
