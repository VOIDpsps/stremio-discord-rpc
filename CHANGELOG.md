# Changelog

Todas as mudanças relevantes deste projeto ficam registradas aqui.
O formato segue o [Keep a Changelog](https://keepachangelog.com/pt-BR/1.1.0/) e as versões seguem o [SemVer](https://semver.org/lang/pt-BR/).

## [Não lançado]

## [2.5.1] - 2026-12-28

### Corrigido
- **Relógio do menu depois de assistir algo:** ao voltar para o catálogo, o card mostrava o tempo desde que o Stremio abriu, incluindo o filme inteiro (ex.: "No menu · 1:01:57" logo depois de um filme). Agora ele conta a partir de quando você saiu do player. Logo depois de abrir o Stremio, continua contando desde a abertura.

## [2.5.0] - 2026-12-28

### Novo
- **O modo atalho (`launch`) é o padrão e assume os atalhos do próprio Stremio.** O `install.bat` faz os atalhos do Stremio (Área de Trabalho, Menu Iniciar e barra de tarefas) abrirem o Stremio com o StremioRPC junto, mantendo ícone e nome. Não precisa de administrador e nada fica em segundo plano.
  - Cada atalho original é copiado antes; o `uninstall.bat` os restaura, mesmo que a pasta do StremioRPC tenha sido movida (e rodar o `install.bat` na pasta nova aponta os atalhos para ela). Um atalho apagado por você continua apagado, e um atalho fixado depois da instalação volta a abrir o Stremio.
  - Instalar ou desinstalar como administrador não mexe nos atalhos e avisa para rodar o `.bat` normalmente.
  - Atalhos que não podem ser alterados (por exemplo, os de todos os usuários, sem administrador) não são tentados de novo a cada abertura, só ao rodar o `install.bat`.
  - Se uma atualização do Stremio recriar um atalho, ele é assumido de novo na próxima abertura.
  - Só são assumidos atalhos sem argumentos e que apontam para o Stremio que o StremioRPC abre; sem nenhum, é criado o atalho "Stremio (Discord)" como antes.
  - Quem já tem `run_mode` no `config.json` continua no modo escolhido.

## [2.4.0] - 2026-12-28

### Novo
- **7 idiomas:** português, inglês, espanhol, francês, alemão, italiano e japonês no card do Discord, na bandeja, nos avisos de instalação e no diagnóstico.
  - O idioma segue o do Windows (`"language": "auto"`) e pode ser trocado pelo submenu **Idioma** da bandeja, sem reiniciar.
  - Os títulos do TMDB seguem o idioma escolhido, a menos que `tmdb.language` esteja preenchido.
  - Os textos do card (`text.*`) ficam vazios no `config.json` e usam o padrão do idioma; preencha só o que quiser personalizar. Os padrões em português gravados pelas versões anteriores são limpos automaticamente.
  - O log continua em português, para facilitar o suporte.
- README em inglês (`README.en.md`).

## [2.3.0] - 2026-12-28

Primeira versão publicada no GitHub, depois de uma revisão completa e de uma auditoria pré-release.

### Publicação
- Código no GitHub com CI: `gofmt`, `go vet` (Linux e Windows), testes com detector de corridas (incluindo Chrome e Node) e `govulncheck`.
- O `.exe` das releases é compilado pelo GitHub Actions com a versão estável mais recente do Go, com o `SHA256SUMS.txt` e um atestado de origem verificável (`gh attestation verify`).
- `SECURITY.md` com reporte privado de vulnerabilidades e modelos de issue.

- App próprio no Discord ("Stremio", ID `1587195248851943476`). Antes o padrão era o app do projeto original: se ele fosse apagado, a presença pararia de funcionar. Quem tem o ID antigo no `config.json` é migrado automaticamente; um ID personalizado é mantido.

### Corrigido na auditoria pré-release
- **Relógio do menu:** agora vem da hora em que o processo do Stremio abriu, informada pelo Windows. Antes vinha da página, que podia ser recarregada e zerar o relógio.
- **Modo privacidade pausado:** o relógio continua mostrando o tempo no Stremio. Antes o Discord passava a contar desde a pausa.
- **Atalho "Stremio (Discord)":** o RPC sempre fecha junto com o Stremio, mesmo com `run_mode` em `auto`. Editar o `config.json` durante o uso não troca mais o modo no meio da execução.
- **Log:** mensagens de erro vindas da página passam pela mesma limpeza dos outros textos (sem quebras de linha forjadas).
- **`update.bat`:** o limite de tentativas agora é respeitado.

### Revisão completa

Correções de problemas vistos no uso real e apontados por uma revisão automatizada (código, falhas silenciosas, testes e documentação):

- **Discord reiniciado não some mais com a presença:** antes, se o Discord reiniciasse com o mesmo vídeo tocando, o card sumia até algo mudar. Agora o app percebe o pipe fechado, reconecta e reenvia.
- **Reconexões explicadas no log:** desconexões do Discord aparecem com o motivo (antes só no modo debug). As respostas do Discord são conferidas pelo identificador do pedido, então mensagens fora de hora não confundem mais a conversa.
- **Limite oficial do Discord (5 atualizações a cada 20 s):** o que passar disso é enviado assim que a janela libera, sem travar o app e sem perder o estado final.
- **Barra com duração total mesmo quando o Stremio não informa:** usa a maior duração já vista para aquele vídeo; se não houver nenhuma, usa a duração cadastrada ("121 min") como estimativa.
- **Pausa:** o relógio é reancorado no momento exato da pausa (antes podia ficar alguns segundos à frente).
- **Avanços no vídeo detectados na hora também no Stremio real:** antes isso só funcionava num modo alternativo de detecção.
- **Um erro isolado não derruba mais a sessão:** uma recarga da página ou um atraso faziam o card piscar e o relógio recomeçar. Agora o app só desiste depois de 3 falhas seguidas.
- **Metadados em segundo plano:** buscas no Cinemeta/TMDB não congelam mais o app, a bandeja e o "Sair" (antes podiam travar até ~20 s).
- **Modo atalho:**
  - Reabrir o Stremio logo depois de fechar não fica mais sem presença.
  - `install.bat` no modo `launch` agora **remove a porta de depuração** deixada por uma instalação anterior no modo `auto`.
- **Falhas que antes passavam em silêncio agora aparecem:**
  - Pasta sem permissão de gravação: o log vai para `%LOCALAPPDATA%\StremioRPC`.
  - Falha ao salvar uma opção da bandeja: a opção é desfeita e você é avisado (antes o modo privacidade podia "desligar sozinho").
  - Também passam a aparecer: `config.json` inválido, chave do TMDB recusada, erro do hook na página, desinstalação incompleta e "Abrir log" sem programa associado.
- **Bandeja:** tenta de novo se o Windows ainda não estiver pronto logo após o login, e não acumula ícones na memória a cada sessão.
- **Modo privacidade:** o ícone de pausa não mostra mais `{position}` literal.
- **68,7% do código coberto por testes** (antes 63%). Os testes novos cobrem a reconexão do Discord, mensagens fora de hora, o limite de envios, a duração reserva, os metadados assíncronos, recarregar a configuração, a reversão das opções da bandeja, a tolerância a erros e o hook em JavaScript (Node).

## [2.2.0]

- **Só ativo junto com o Stremio** (`run_mode`):
  - `auto` (padrão): fica em espera, sem ícone, sem conexões e sem rede, só olhando a lista de processos a cada 3 s.
    Quando o Stremio abre, ativa ícone, eventos e Discord. Quando fecha, desliga tudo e libera a memória.
  - `launch`: **nenhum processo em segundo plano**. O atalho "Stremio (Discord)" abre o Stremio e o RPC juntos,
    e o RPC se encerra quando o Stremio fecha. Também não precisa de administrador.
  - `always`: comportamento antigo (sempre ativo).
- **Pausa mostra a posição do vídeo:** o Discord sempre exibe um relógio andando, mesmo sem timestamps.
  Antes, ele contava o tempo desde a pausa. Agora mostra a posição do vídeo (ex.: 24:55) e é reajustado a cada ~10 s.
  O ícone de pausa mostra "Pausado em 24:55 de 47:00".

## [2.1.1]

Auditoria de segurança com testes de ataque automatizados (veja a seção Segurança do README): só conecta ao DevTools em `127.0.0.1`, ignora páginas fora de `trusted_hosts`, limpa títulos e links de addons, limita o tamanho das respostas, mascara a chave do TMDB, abre o pipe do Discord com `SECURITY_IDENTIFICATION`, nunca roda como administrador e carrega as DLLs do Windows pelo caminho do System32.

## [2.1.0]

- **Tempo real:** pausar, retomar, avançar, trocar de episódio e voltar ao menu aparecem no Discord em cerca de 1 a 3 s.
  Antes, o app perguntava ao Stremio a cada 5 s. Agora um script dentro da página avisa o app só quando algo muda,
  e continua funcionando depois de recarregar a página ou atualizar o Stremio.
- **Ícone na bandeja:** mostra o status. Pelo menu dá para pausar por 1 h, ligar o modo privacidade,
  escolher se aparece no menu, abrir e recarregar as configurações, abrir o log, rodar o diagnóstico e sair.
- **Diagnóstico** (`--diagnose` ou pela bandeja): confere cada etapa. São elas: registro, porta, página do Stremio,
  API, eventos em tempo real, leitura do player, Discord, instância rodando e última atividade enviada.
- **Privacidade:** modo privacidade ("Assistindo algo no Stremio"), lista de bloqueio (por ID ou parte do título)
  e tipos ocultos (filmes, séries...).
- **Tempo:** decorrido + total (barra), só decorrido, só restante ou nada.
- **Visual:**
  - "Ep. 5 de 12" (campo de grupo do Discord).
  - Título, episódio e pôster clicáveis.
  - Animes do Kitsu/MAL/AniList com botão "Ver no Kitsu" e "Ep. 5 · Nome".
  - Pôster ou miniatura do episódio como imagem grande.
  - Nome personalizado no topo ("Assistindo Breaking Bad").
- **Títulos em pt-BR** via TMDB (opcional, precisa de chave gratuita).
- **Limpeza automática:** some depois de N minutos pausado ou parado no menu (opcional).
- **Mais robusto:**
  - Se o Discord recusar algum campo novo, o app reenvia sem ele, em vez de sumir.
  - Respeita o limite oficial do Discord (5 atualizações a cada 20 s), sem travar o app.
  - Grava o `status.json` de forma atômica.
- **Sem admin, se preferir:** `--launch` abre o Stremio com a porta ligada pela variável de ambiente, sem mexer no registro.
- Ícone próprio no `.exe` e suporte a DPI alto.

## [2.0.0]

Reescrita completa em Go do StremioDiscordRichPresence 0.0.8 (C++/DLL), agora para o Stremio 5.

[Não lançado]: https://github.com/VOIDpsps/stremio-discord-rpc/compare/v2.5.1...HEAD
[2.5.1]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.5.1
[2.5.0]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.5.0
[2.4.0]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.4.0
[2.3.0]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.3.0
