<picture>
  <source media="(prefers-color-scheme: dark)" srcset="brand/tapowin-logo-dark.svg">
  <img src="brand/tapowin-logo-light.svg" alt="TapoWin" height="64">
</picture>

Programa portátil para **ver e controlar câmeras Tapo C210 no Windows**, sem instalação.

![Tela do TapoWin com uma imagem ilustrativa](docs/tela.png)

## Recursos

- Até 9 câmeras, com **visão dividida** que se organiza sozinha conforme o número de câmeras
- Vídeo ao vivo em HD ou SD, com som, foto e tela cheia
- Giro e inclinação pelo controle circular ou pelas setas do teclado
- Posições salvas
- Painel lateral recolhível, para ampliar a imagem
- Funciona do mesmo jeito com uma única câmera: a grade e as abas só aparecem com duas ou mais
- Gravação opcional no PC, em trechos, por câmera ou de todas, com limite de espaço
- Janela própria (WebView2) e interface que se ajusta ao tamanho da janela

## Preparar a câmera

No app Tapo, no celular:

1. Em **Configurações avançadas → Conta da câmera**, crie um usuário e uma senha (não é o login da TP-Link).
2. Ative a **Compatibilidade com terceiros**, se a opção existir.
3. Anote o IP da câmera.

No TapoWin, use **Ajustes → Câmeras → Adicionar câmera** para cada uma. Clique em uma câmera da grade para controlá-la e dê dois cliques para ampliar.

> **Vídeo não abre (`wrong response on SETUP`)?** Desligue a câmera, retire o cartão SD e ligue de novo.

## Download

Na página de [Releases](https://github.com/psychookov/tapowin/releases):

- **Instalador** (`TapoWin-Setup-*.exe`): instala só para o seu usuário, com atalhos. Configurações, fotos (Imagens) e gravações (Vídeos) ficam fora da pasta do programa e são mantidas ao desinstalar.
- **Portátil** (`TapoWin-*-portable.zip`): extraia e abra. Tudo fica ao lado do `.exe`.

Os arquivos **não têm assinatura digital**, então o Windows pode mostrar o aviso do SmartScreen. Confira a integridade com `SHA256SUMS.txt`.

## Compilar

Requer [Go](https://go.dev/dl/) 1.24 ou mais novo. No PowerShell, dentro da pasta do projeto:

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

No Linux ou macOS: `./build.sh`. O resultado é `dist/TapoWin-portable.zip`. O instalador é gerado pelo GitHub Actions ao publicar uma tag `v*` (veja `.github/workflows/release.yml` e `installer/TapoWin.iss`). O script baixa o [go2rtc](https://github.com/AlexxIT/go2rtc) 1.10.0 e confere o hash.

## Como funciona

| Parte | Função |
|---|---|
| `main.go` | servidor local (somente `127.0.0.1`) e motor de vídeo |
| `cameras.go` | cadastro de câmeras |
| `onvif.go` | movimento e posições (ONVIF, porta 2020) |
| `record.go` | gravação em MP4 |
| `window_windows.go` | janela WebView2, tela cheia e barra de título |
| `ui/` | interface |
| `brand/` | logo e cores |
| `third_party/` | bibliotecas Go incluídas no repositório |

O vídeo vem por RTSP (porta 554) e o go2rtc o entrega à janela.

## Privacidade e segurança

- O programa conversa com a câmera pela sua rede local; a interface só atende no próprio PC.
- O cadastro de câmeras (inclusive usuário e senha) é **cifrado com a sua conta do Windows (DPAPI)** em `TapoWin-dados/cameras.json` (no instalado, `%LOCALAPPDATA%\TapoWin\dados`). Só abre no mesmo usuário e PC: ao levar o portátil para outro computador, cadastre as câmeras de novo.
- Os releases assinados dizem isso nas notas (ver a política de assinatura abaixo). Compilações próprias ou versões antigas sem assinatura podem ser bloqueadas pelo SmartScreen ou pelo Smart App Control do Windows.

## Limites

Muitas câmeras ao mesmo tempo exigem mais da rede e do PC; na grade o programa usa o vídeo leve (SD) e só abre o HD quando uma câmera é ampliada. Alterar o endereço ou a senha de uma câmera, ou adicionar e remover câmeras, reinicia o vídeo de todas por alguns segundos.


Sem áudio bidirecional, modo privacidade ou controle de visão noturna. Pensado para a C210; outros modelos não foram testados.

## Política de assinatura de código

Os arquivos `.exe` dos [Releases](https://github.com/psychookov/tapowin/releases) assinados passam a ser assinados gratuitamente pela [SignPath.io](https://signpath.io), com certificado da [SignPath Foundation](https://signpath.org).

- Só são assinados binários compilados automaticamente pelo workflow [release.yml](.github/workflows/release.yml) a partir deste repositório. O go2rtc incluído já é distribuído pelos seus autores e não é assinado por este projeto.
- **Autor, revisor e aprovador:** [psychookov](https://github.com/psychookov). Cada assinatura é aprovada manualmente por ele, com autenticação em dois fatores no GitHub e no SignPath.

**Privacidade:** o TapoWin não coleta nem envia dados. Ele só se comunica com as câmeras da sua rede local e com o motor de vídeo local (go2rtc), que roda no próprio computador. Usuário e senha das câmeras ficam cifrados no seu PC.

---

Licença: [MIT](LICENSE).

Projeto independente, sem vínculo com a TP-Link. "Tapo" é marca da TP-Link e "Windows" é marca da Microsoft. Licenças de terceiros em [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
