# Gera dist\TapoWin-portable.zip no Windows. Requer Go 1.24 ou mais novo.
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$url = 'https://github.com/AlexxIT/go2rtc/releases/download/v1.10.0/go2rtc_win64.zip'
$sha = '2bd3bbeceb099eb24474e00efdb3f50477eb252295cd30c2ea2ee99709e7af96'

if (-not (Test-Path bin\go2rtc.exe)) {
    New-Item -ItemType Directory -Force bin, dist | Out-Null
    Invoke-WebRequest $url -OutFile dist\go2rtc.zip -UseBasicParsing
    Expand-Archive dist\go2rtc.zip dist\go2rtc -Force
    Copy-Item (Get-ChildItem dist\go2rtc -Filter *.exe | Select-Object -First 1).FullName bin\go2rtc.exe
    Remove-Item dist\go2rtc, dist\go2rtc.zip -Recurse -Force
}
if ((Get-FileHash bin\go2rtc.exe -Algorithm SHA256).Hash.ToLower() -ne $sha) {
    throw 'bin\go2rtc.exe não confere com a versão esperada. Apague-o e rode de novo.'
}

New-Item -ItemType Directory -Force dist\TapoWin | Out-Null
$env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
go build -trimpath -ldflags '-H=windowsgui -s -w' -o dist\TapoWin\TapoWin.exe .
if ($LASTEXITCODE -ne 0) { throw 'A compilação falhou.' }
Copy-Item dist-files\LEIAME.txt, THIRD_PARTY_LICENSES.txt, LICENSE dist\TapoWin
Set-Content dist\TapoWin\portable.txt 'Esta pasta e portatil: os dados ficam ao lado do TapoWin.exe. Nao apague este arquivo.'
Copy-Item dist\TapoWin\TapoWin.exe dist\TapoWin-installed.exe
Compress-Archive dist\TapoWin dist\TapoWin-portable.zip -Force
Write-Host 'Pronto: dist\TapoWin-portable.zip'
