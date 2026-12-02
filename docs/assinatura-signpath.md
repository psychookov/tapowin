# Assinatura com SignPath (passo a passo do mantenedor)

## 1. Antes de pedir
- Repositório público, licença MIT, README com a seção "Política de assinatura de código" (já feitos).
- Ter pelo menos uma versão publicada na aba Releases e a página do projeto descrevendo o que ele faz.
- Ativar a verificação em duas etapas (2FA) no GitHub.

## 2. Pedir a inscrição
Preencha o formulário em https://signpath.org/apply (SignPath Foundation).
Informe: URL do repositório, licença (MIT), descrição, que o build é no GitHub Actions e que o mantenedor é o único autor, revisor e aprovador.
Cite que o go2rtc vem embutido como binário de terceiros, sem modificação, e que só o `TapoWin.exe` e o instalador seriam assinados.

## 3. Depois da aprovação, no painel signpath.io
1. Crie o projeto com o slug `tapowin` e conecte o repositório do GitHub (Trusted Build System: GitHub.com).
2. Crie a política de assinatura com o slug `release-signing` (certificado da Foundation, aprovação manual exigida).
3. Crie as duas configurações de artefato abaixo (slugs `exe` e `instalador`).
4. Crie um token de API de usuário para o CI e anote o Organization ID.

### Configuração `exe`
```xml
<artifact-configuration xmlns="http://signpath.io/artifact-configuration/v1">
  <zip-file>
    <pe-file path="TapoWin.exe">
      <authenticode-sign/>
    </pe-file>
  </zip-file>
</artifact-configuration>
```

### Configuração `instalador`
```xml
<artifact-configuration xmlns="http://signpath.io/artifact-configuration/v1">
  <zip-file>
    <pe-file path="TapoWin-Setup-*.exe">
      <authenticode-sign/>
    </pe-file>
  </zip-file>
</artifact-configuration>
```

Se o SignPath pedir restrição de metadados, use `productName` = `TapoWin` (o executável e o instalador já trazem esse valor).

## 4. No GitHub (Settings > Secrets and variables > Actions)
- Secret `SIGNPATH_API_TOKEN`: o token do passo 3.4.
- Variable `SIGNPATH_ORGANIZATION_ID`: o Organization ID.

Enquanto o secret não existir, o workflow publica sem assinatura (comportamento atual). Com o secret, ele pausa em "Assinar o executável" e "Assinar o instalador" até você aprovar cada pedido no painel do SignPath (e-mail ou painel).
