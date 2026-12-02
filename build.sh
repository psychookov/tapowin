#!/bin/sh
# Compila o TapoWin para Windows a partir do Linux ou macOS. Requer Go 1.24+, curl, unzip e zip.
set -eu
cd "$(dirname "$0")"
URL=https://github.com/AlexxIT/go2rtc/releases/download/v1.10.0/go2rtc_win64.zip
SHA=2bd3bbeceb099eb24474e00efdb3f50477eb252295cd30c2ea2ee99709e7af96

mkdir -p bin dist/TapoWin
if [ ! -f bin/go2rtc.exe ]; then
	curl -fsSL -o dist/go2rtc.zip "$URL"
	unzip -p dist/go2rtc.zip '*.exe' > bin/go2rtc.exe
	rm dist/go2rtc.zip
fi
if command -v sha256sum >/dev/null; then HASH=$(sha256sum bin/go2rtc.exe); else HASH=$(shasum -a 256 bin/go2rtc.exe); fi
[ "${HASH%% *}" = "$SHA" ] || { echo "bin/go2rtc.exe não confere com a versão esperada" >&2; exit 1; }

GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H=windowsgui -s -w" -o dist/TapoWin/TapoWin.exe .
cp dist-files/LEIAME.txt THIRD_PARTY_LICENSES.txt LICENSE dist/TapoWin/
printf "Esta pasta e portatil: os dados ficam ao lado do TapoWin.exe. Nao apague este arquivo.\r\n" > dist/TapoWin/portable.txt
cp dist/TapoWin/TapoWin.exe dist/TapoWin-installed.exe
(cd dist && rm -f TapoWin-portable.zip && zip -qr TapoWin-portable.zip TapoWin)
echo "Pronto: dist/TapoWin-portable.zip"
