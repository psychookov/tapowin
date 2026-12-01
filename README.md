<picture>
  <source media="(prefers-color-scheme: dark)" srcset="brand/tapowin-logo-dark.svg">
  <img src="brand/tapowin-logo-light.svg" alt="TapoWin" height="64">
</picture>

Programa portátil para **ver e controlar uma câmera Tapo C210 no Windows**, sem instalação.

![Tela do TapoWin com uma imagem ilustrativa](docs/tela.png)

## Recursos

- Vídeo ao vivo em HD ou SD, com som, foto e tela cheia
- Giro e inclinação pelo controle circular ou pelas setas do teclado
- Posições salvas
- Gravação opcional no PC, em trechos, com limite de espaço
- Janela própria (WebView2) e interface que se ajusta ao tamanho da janela

## Preparar a câmera

No app Tapo, no celular:

1. Em **Configurações avançadas → Conta da câmera**, crie um usuário e uma senha (não é o login da TP-Link).
2. Ative a **Compatibilidade com terceiros**, se a opção existir.
3. Anote o IP da câmera.

> **Vídeo não abre (`wrong response on SETUP`)?** Desligue a câmera, retire o cartão SD e ligue de novo.

## Compilar

Requer [Go](https://go.dev/dl/) 1.24 ou mais novo. No PowerShell, dentro da pasta do projeto:

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

No Linux ou macOS: `./build.sh`. O resultado é `dist/TapoWin-portable.zip`. O script baixa o [go2rtc](https://github.com/AlexxIT/go2rtc) 1.10.0 e confere o hash.

## Como funciona

| Parte | Função |
|---|---|
| `main.go` | servidor local (somente `127.0.0.1`) e motor de vídeo |
| `onvif.go` | movimento e posições (ONVIF, porta 2020) |
| `record.go` | gravação em MP4 |
| `window_windows.go` | janela WebView2, tela cheia e barra de título |
| `ui/` | interface |
| `brand/` | logo e cores |
| `third_party/` | bibliotecas Go incluídas no repositório |

O vídeo vem por RTSP (porta 554) e o go2rtc o entrega à janela.

## Privacidade e segurança

- O programa conversa com a câmera pela sua rede local; a interface só atende no próprio PC.
- A senha da Conta da Câmera fica **sem criptografia** em `TapoWin-dados/camera.json`. Não compartilhe essa pasta.
- O executável não tem assinatura digital, então o Windows pode exibir um alerta.

## Limites

Sem áudio bidirecional, modo privacidade ou controle de visão noturna. Pensado para a C210; outros modelos não foram testados.

---

Projeto independente, sem vínculo com a TP-Link. "Tapo" é marca da TP-Link e "Windows" é marca da Microsoft. Licenças de terceiros em [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
