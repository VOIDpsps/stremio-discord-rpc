# StremioRPC: Discord Rich Presence para o Stremio 5

[![CI](https://github.com/VOIDpsps/stremio-discord-rpc/actions/workflows/ci.yml/badge.svg)](https://github.com/VOIDpsps/stremio-discord-rpc/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/VOIDpsps/stremio-discord-rpc)](https://github.com/VOIDpsps/stremio-discord-rpc/releases/latest)
[![Licença: GPL-3.0](https://img.shields.io/badge/licen%C3%A7a-GPL--3.0-blue)](LICENSE)

Mostra no Discord o que você está assistindo no **Stremio 5** (Windows, `stremio-shell-ng`):
título, temporada, episódio e nome do episódio, "Ep. 3 de 13", pôster, barra de tempo, pausado
e links clicáveis, com atualização **em tempo real**.

![Card no Discord: assistindo, pausado e no menu](docs/discord-presence.png)

<sub>Assistindo (barra de tempo), pausado (o relógio mostra a posição do vídeo) e navegando no menu (tempo no menu: desde que o Stremio abriu ou desde que você saiu do player).</sub>

**Extras opcionais:** mostrar o que você assiste no [celular ou na TV](#outros-aparelhos) e um [botão de pular abertura](#botão-de-pular) dentro do Stremio.

Reescrita completa do *StremioDiscordRichPresence* 0.0.8 (Loukious, GPL-3.0).

**Idiomas:** português, English, español, français, Deutsch, italiano e 日本語, no card do Discord, na bandeja, nos avisos e no diagnóstico. O idioma segue o do Windows e pode ser trocado pela bandeja. · [Read in English](README.md)

> **Aviso:** projeto independente, sem afiliação com o Stremio nem com o Discord. Os nomes e marcas pertencem aos respectivos donos.

**[⬇ Baixar a versão mais recente](https://github.com/VOIDpsps/stremio-discord-rpc/releases/latest)** · [Histórico de versões](CHANGELOG.md) (em inglês)

## Como funciona

```
Stremio 5 (WebView2) ──DevTools (127.0.0.1:9339)──▶ StremioRPC.exe ──pipe discord-ipc-0──▶ Discord
   └─ hook.js na página: vigia o player 1x/s                │
      e chama __stremioRPC() só quando algo muda             └─ Cinemeta / TMDB (só se faltar dado)
```

## Instalação e atualização

**Pelo Scoop:**
```
scoop bucket add stremio-rpc https://github.com/VOIDpsps/stremio-discord-rpc
scoop install stremio-rpc
StremioRPC --install
```
Para atualizar, `scoop update stremio-rpc`. As configurações ficam em `%APPDATA%\StremioRPC`. Rode `StremioRPC --uninstall` antes de `scoop uninstall stremio-rpc` para restaurar os atalhos do Stremio.

**Pelo winget** (quando o pacote for aceito): `winget install VOIDpsps.StremioRPC` e depois `StremioRPC --install`.

**Manualmente:** Baixe o `.zip` da [última release](https://github.com/VOIDpsps/stremio-discord-rpc/releases/latest), extraia numa pasta fixa (ex.: `C:\StremioRPC`) e siga um dos modos abaixo. Confira o arquivo com o `SHA256SUMS.txt` da release ou com `gh attestation verify StremioRPC.exe --repo VOIDpsps/stremio-discord-rpc`.

- **Primeira vez:** feche o Stremio e rode `install.bat`. Pronto: abra o Stremio como sempre.
  O instalador faz os **atalhos do próprio Stremio** (Área de Trabalho, Menu Iniciar e o fixado na barra de tarefas) abrirem o Stremio com o StremioRPC junto. O ícone e o nome continuam os mesmos, não precisa de administrador e nada fica rodando em segundo plano: o StremioRPC fecha junto com o Stremio.
  Uma cópia de cada atalho original é guardada em `%LOCALAPPDATA%\StremioRPC\shortcuts`, e o `uninstall.bat` devolve os atalhos como eram. Se nenhum atalho do Stremio for encontrado, é criado o atalho **Stremio (Discord)**.
  Se uma atualização do Stremio recriar um atalho original, o StremioRPC volta a assumi-lo na próxima vez que abrir. Se o card parar de aparecer, rode `install.bat` de novo.
  Fica de fora o que não passa por atalho: links `stremio://` e o Stremio iniciando sozinho com o Windows. Para cobrir esses casos, use o modo `auto`.
- **Modo `auto`:** em `config.json` defina `"run_mode": "auto"` e rode `install.bat` (pede permissão de administrador uma vez). O StremioRPC inicia com o Windows, fica em espera leve e ativa sempre que o Stremio abrir, por qualquer caminho.
- **Atualizar uma versão anterior:** extraia o `.zip` novo numa pasta temporária, renomeie o `StremioRPC.exe` de lá para `StremioRPC.new.exe`, copie para a pasta atual e rode `update.bat`.
  Ele encerra a versão antiga, troca o arquivo e inicia a nova. O `config.json` é mantido, e as opções novas são adicionadas sozinhas.
- **Desinstalar:** `uninstall.bat` (também restaura os atalhos originais do Stremio).

No Discord: *Configurações → Privacidade de atividade → Compartilhar sua atividade detectada* precisa estar ligado.

## Linha de comando

```
StremioRPC.exe              roda em segundo plano, com ícone na bandeja
StremioRPC.exe --install    configura o registro + início automático (pede admin)
StremioRPC.exe --uninstall  desfaz tudo
StremioRPC.exe --launch     abre o Stremio com a porta ligada (sem registro) + o StremioRPC
StremioRPC.exe --shortcut   cria o atalho "Stremio (Discord)" (Área de Trabalho e Menu Iniciar)
StremioRPC.exe --diagnose   verifica tudo e mostra o resultado
StremioRPC.exe --stop       encerra a instância em execução
StremioRPC.exe --console    roda com log detalhado no console
```

Arquivos ao lado do `.exe`:
- `config.json`: configurações.
- `stremio-rpc.log`: log, recriado quando passa de 1 MB.
- `status.json`: o que está sendo mostrado agora.

## Configuração (`config.json`)

Edite e use **Recarregar configurações** na bandeja. Não precisa reiniciar, com três exceções:
- `tray_icon`: vale na próxima vez que o Stremio abrir.
- `run_mode`: rode `install.bat` de novo.
- `realtime`: vale na próxima reconexão.

| Chave | Padrão | Descrição |
|---|---|---|
| `language` | `auto` | Idioma do card e da interface: `auto` (o do Windows), `pt-BR`, `en`, `es`, `fr`, `de`, `it` ou `ja`. Também dá para trocar em **Idioma** na bandeja |
| `client_id` | `1587195248851943476` | Application ID do Discord (o nome do app aparece como "Assistindo **Stremio**"). O ID usado antes da 2.3.0, do projeto original, é trocado automaticamente |
| `cdp_port` | `9339` | Porta do DevTools. Se mudar, rode `install.bat` de novo |
| `run_mode` | `launch` | `launch` (os atalhos do Stremio abrem o StremioRPC junto; nada em segundo plano), `auto` (inicia com o Windows e espera o Stremio abrir) ou `always`. Ao mudar, rode `uninstall.bat` e depois `install.bat` |
| `paused_timer` | `text` | Pausado (o Discord não deixa parar o relógio nem congelar a barra no meio): `text` (a posição vai escrita no card e o relógio conta o tempo desde a pausa), `frozen` (também escrita, com a barra parada e cheia, terminando na posição), `clock` (a barra fica perto da posição e volta a cada 8–10 s) ou `none` |
| `realtime` | `true` | Eventos em tempo real (hook na página) |
| `poll_interval` | `5` | Leitura de segurança, em segundos (1–60) |
| `tray_icon` | `true` | Ícone na bandeja |
| `show_in_menu` | `true` | Mostra "Navegando no catálogo" / "Vendo detalhes" |
| `other_devices` | `false` | Mostra também o que você assiste em outros aparelhos (veja [Outros aparelhos](#outros-aparelhos)). Também na bandeja |
| `other_devices_background` | `false` | Com `other_devices`: também com o Stremio fechado no PC. O StremioRPC passa a iniciar com o Windows e fica em segundo plano |
| `skip_button` | `false` | Botão de pular abertura / recapitulação / créditos dentro do Stremio (veja [Botão de pular](#botão-de-pular)). Também na bandeja |
| `show_when_paused` | `true` | `false` esconde enquanto pausado |
| `clear_paused_after_min` | `0` | Some depois de N min pausado (0 = nunca) |
| `clear_menu_after_min` | `0` | Some depois de N min no menu (0 = nunca) |
| `time_display` | `elapsed_total` | `elapsed_total`, `elapsed`, `remaining` ou `none` |
| `show_episode_progress` | `true` | "(3 de 13)" ao lado do episódio |
| `large_image` | `poster` | `poster` ou `episode` (miniatura do episódio) |
| `show_episode_thumbnail` | `false` | Miniatura do episódio como ícone pequeno |
| `activity_name` | `""` | Troca "Stremio" no topo. Ex.: `"{name}"` → "Assistindo Breaking Bad". Se o Discord recusar, o app tenta de novo sem o nome personalizado e, se ainda recusar, sem grupo e links |
| `show_buttons` | `true` | Botões IMDb/anime + Stremio (só **outras pessoas** veem os botões) |
| `link_target` | `web` | `web` (web.stremio.com) ou `app` (`stremio://`) |
| `status_display` | `details` | Linha da lista de membros: `name`, `details` (título) ou `state` (episódio) |
| `privacy.enabled` | `false` | Modo privacidade (também na bandeja) |
| `privacy.blacklist` | `[]` | IDs (`tt0903747`, `kitsu:7442`) ou partes de títulos |
| `privacy.blacklist_mode` | `privacy` | `privacy` (texto genérico) ou `hide` (some) |
| `privacy.hide_types` | `[]` | Ex.: `["movie"]` para nunca mostrar o nome de filmes |
| `tmdb.api_key` | `""` | Chave v3 ou token v4 do TMDB, para títulos traduzidos |
| `tmdb.language` | `""` | Idioma dos títulos do TMDB (ex.: `pt-BR`, `en-US`). Vazio segue o `language` |
| `text.*` | `""` | Modelos com `{name}` `{year}` `{season}` `{episode}` `{episode_name}` `{type}` `{title}` `{site}` `{position}` `{duration}`. Vazio usa o texto do idioma escolhido; preencha só o que quiser personalizar |
| `images.logo` | URL | Logo grande (URL `https://` de até 256 caracteres, como em todas as imagens) |
| `images.playing` / `paused` / `device` / `menu` / `private` | ícones do projeto | Selo pequeno: tocando, pausado, em outro aparelho, na página de um título e no modo privacidade |
| `trusted_hosts` | `stremio.com`, `strem.io`, `127.0.0.1:11470`, `localhost:11470` | Origens cujas páginas podem ser lidas. Só mexa se o diagnóstico disser que a página do Stremio é "não confiável" |
| `strict_discord_pipe` | `false` | Só fala com o pipe do Discord se ele pertencer a um executável conhecido (Discord, PTB, Canary, Development, Vesktop, Legcord) |
| `debug` | `false` | Log detalhado |

**Chave do TMDB (opcional):** crie uma conta em themoviedb.org, vá em *Configurações → API* e copie a chave v3 ou o token de leitura v4.

## Outros aparelhos

Ligue **Mostrar outros aparelhos (celular, TV)** na bandeja para mostrar também o que você assiste no Stremio de qualquer aparelho com a mesma conta, enquanto o Stremio estiver aberto neste PC. Para mostrar também com o Stremio fechado, ligue a opção logo abaixo dela.

- A sessão do Stremio é lida do próprio Stremio e fica só na memória. Apenas a segunda opção a guarda, em `%LOCALAPPDATA%\StremioRPC\session.bin`, criptografada pelo Windows para o seu usuário; desligá-la (ou sair da conta no Stremio do PC) apaga a sessão.
- O PC precisa estar ligado, com o Discord aberto. Com a segunda opção, o StremioRPC inicia com o Windows e fica em segundo plano, em qualquer `run_mode`; sem ela, nada fica rodando quando o Stremio fecha.
- Ele segue a posição que o Stremio sincroniza com a conta: o card costuma aparecer em até meio minuto depois de abrir o Stremio e dar play, e some cerca de 10 segundos depois de você pausar ou sair.
- Limites: o Stremio sincroniza a cada 3 minutos durante a reprodução e quando o vídeo para, mas não quando ele retoma. Por isso o card some durante a pausa e pode levar até 3 minutos para voltar. Quando o vídeo para nos primeiros 90 segundos, provavelmente está carregando: o card fica e some em cerca de 3 minutos se a reprodução não continuou. Começar um segundo título logo depois de outro também pode levar até 3 minutos para aparecer. O player deste PC sempre tem prioridade.

## Botão de pular

Ligue **Botão de pular abertura no Stremio** na bandeja. Durante abertura, recapitulação ou créditos, um botão aparece por 15 segundos no player do Stremio deste PC.

- Os tempos vêm do [TheIntroDB](https://theintrodb.org) (séries) e do [AniSkip](https://api.aniskip.com/api-docs) (animes de catálogos Kitsu ou MyAnimeList), preenchidos pelas comunidades deles: nem todo episódio está lá. Esses serviços recebem o ID do título e o número do episódio.
- Quando o próprio Stremio tem dados para o episódio, o botão dele é usado.
- Precisa de `realtime` ligado.

## Solução de problemas

Comece sempre pelo **Diagnóstico** (bandeja ou `--diagnose`): ele aponta qual etapa falhou.

- **✖ Porta de depuração:** o Stremio não foi totalmente reiniciado depois do `install.bat`, ou o registro não foi gravado.
- **✖ API do Stremio:** o stremio-web mudou por dentro. O título e o pôster continuam vindo do Cinemeta, mas sem a barra de tempo.
- **✖ Eventos em tempo real:** continua funcionando pela leitura periódica, só mais devagar.
- **Último erro do Discord:** o Discord recusou algum campo. O log mostra qual.

## Segurança

A versão 2.1.1 passou por uma auditoria, revista novamente antes da 2.3.0, com testes de ataque automatizados (`attack_test.go` e o teste com Chrome real).

**Modelo de ameaça:**
- programas locais maliciosos;
- sites abertos dentro da aba do Stremio;
- addons com metadados maliciosos (títulos e links);
- servidores falsos se passando pelo Stremio ou pelo Discord;
- escalada de privilégio via UAC.

| Risco | Proteção |
|---|---|
| Programa local ocupa a porta 9339 e redireciona a conexão | Só conecta em `ws://127.0.0.1:<porta>/devtools/...`; qualquer outro endereço é recusado |
| Site estranho aberto na aba do Stremio | A origem da página vem do **navegador** (não da página, que poderia forjá-la). Fora de `trusted_hosts`, nada é lido nem avaliado: o hook injetado detecta a origem e fica inerte, e os eventos dessas páginas são descartados |
| Eventos falsos de iframes/sites | Só eventos do quadro principal com origem confiável são aceitos |
| Inundação de eventos | Leituras limitadas a 1 a cada 400 ms e envios ao Discord a 5 a cada 20 s, sem travar o app |
| Addon com título malicioso | Caracteres de controle, quebras de linha (forja de log), bidi/zero-width (texto disfarçado) removidos; tamanho limitado |
| Addon com link malicioso | IDs validados (`tt` + dígitos, anime numérico); imagens só `https://`; links sempre para IMDb/Kitsu/MAL/AniList/Stremio |
| Injeção de template (`{name}` dentro de um título) | Substituição em passada única |
| Respostas gigantes (memória) | Limites: lista de páginas 1 MB, mensagens 8 MB, Cinemeta 16 MB, TMDB 1 MB, Discord 1 MB |
| Sessão do Stremio (só com `other_devices`) | Só na memória; com `other_devices_background`, criptografada com DPAPI para o seu usuário do Windows, enviada só a `api.strem.io` por HTTPS sem seguir redirecionamentos, nunca gravada em log; apagada ao desligar a opção, ao sair da conta, se o Stremio a recusar e pelo `uninstall.bat` |
| Tempos de pular errados ou maliciosos | Só números são usados, conferidos com a duração do vídeo; o botão só muda a posição da reprodução, e só quando você clica |
| Chave do TMDB em log | Mascarada (`api_key=***`) em qualquer erro |
| Pipe falso do Discord se passando por ele (impersonation) | Pipe aberto com `SECURITY_IDENTIFICATION`; dono do pipe registrado no log; modo estrito opcional |
| Escalada via UAC | O app **nunca** roda como administrador. O passo elevado só grava o registro e sai; um processo elevado não grava nenhum arquivo na pasta. Se você abrir o app como admin, ele se recusa a rodar |
| DLL plantada ao lado do `.exe` (ex.: em Downloads) | Todas as DLLs do Windows são carregadas pelo caminho absoluto do System32 |

**Riscos que continuam e que nenhum app consegue eliminar:**
- **A porta de depuração:** enquanto o Stremio roda com ela, **programas locais** (inclusive de outra conta do mesmo PC) podem controlar a página do Stremio e a sessão logada.
  Ela só escuta em `127.0.0.1` (a rede não alcança), e o Chromium bloqueia conexões vindas de sites no navegador (checagem de Origin e Host).
  Em PC compartilhado, prefira o `--launch` a deixar o registro instalado, e use `uninstall.bat` quando não quiser o RPC.
- **Outro programa se passando pelo Discord:** por padrão, qualquer programa da sua conta que crie o pipe `discord-ipc-0` antes do Discord recebe o que você está assistindo (o dono do pipe fica registrado no log). Com `"strict_discord_pipe": true` o app só conversa com os executáveis conhecidos (Discord, PTB, Canary, Development, Vesktop e Legcord); outros clientes, como o arRPC, deixam de funcionar.
- **Malware já rodando na sua conta:** consegue ler os arquivos do Stremio de qualquer forma, com ou sem este app. Isso inclui a sessão guardada por `other_devices_background`, que o Windows descriptografa para qualquer programa do seu usuário.
- **Executável não assinado:** o Windows SmartScreen pode avisar. Confira o hash no `SHA256SUMS.txt` da release, verifique o atestado de origem (o `.exe` é compilado pelo GitHub Actions a partir deste código) ou compile você mesmo.

## Compilar

Requer Go 1.24.7+ (as releases usam a versão estável mais recente) e nenhuma dependência externa.

```
git clone https://github.com/VOIDpsps/stremio-discord-rpc
cd stremio-discord-rpc
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o StremioRPC.exe .
go test -race ./...   # inclui ponta a ponta com Chrome headless, Discord simulado e hook em Node (Linux/macOS)
```

O ícone e o manifesto ficam embutidos via `rsrc_windows_amd64.syso`, gerado a partir de `assets/icon.ico` e `assets/app.manifest` com `python3 assets/ico2syso.py assets/icon.ico rsrc_windows_amd64.syso assets/app.manifest`.
Os scripts `install.bat`, `uninstall.bat` e `update.bat` ficam em `scripts/` e vão junto no `.zip` da release.

**Traduções** ficam em `i18n.go`: os modelos do card (`cardTexts`) e as mensagens da interface (`messages`). Os testes conferem se todo idioma tem todas as mensagens, os mesmos marcadores e botões dentro do limite de 32 caracteres do Discord. Correções de falantes nativos são bem-vindas.

**Publicar uma versão:** atualize `CHANGELOG.md` e `version` em `main.go` e faça o commit na `main`. No GitHub, em *Releases → Draft a new release*, crie a tag `vX.Y.Z` na `main` e clique em *Publish release*. O GitHub Actions confere se a tag bate com o código e o CHANGELOG, testa, compila e anexa à release o `.zip`, o `.exe`, o `SHA256SUMS.txt` e o atestado de origem, com as notas tiradas do CHANGELOG.

## Assinatura de código e privacidade

Assinatura de código gratuita fornecida pela [SignPath.io](https://about.signpath.io), com certificado da [SignPath Foundation](https://signpath.org) (inscrição em andamento: as versões atuais ainda não são assinadas). Veja a [política de assinatura](CODE_SIGNING.md) e a [política de privacidade](PRIVACY.md), em inglês.

## Contribuir e reportar falhas

- Bugs e ideias: abra uma [issue](https://github.com/VOIDpsps/stremio-discord-rpc/issues). Anexe a saída do `--diagnose` e o trecho relevante do `stremio-rpc.log` (confira antes se não há nada pessoal).
- Vulnerabilidades: **não abra issue pública**; veja [SECURITY.md](SECURITY.md).

## Licença

GPL-3.0 (a mesma do projeto original), veja [LICENSE](LICENSE). Obra derivada do *StremioDiscordRichPresence* de Loukious, reescrita do zero em Go.

Stremio é marca da Smart Code OOD. Discord é marca da Discord Inc. Este projeto não é afiliado, endossado nem patrocinado por nenhuma das duas.
