# Política de segurança

## Versões com suporte

Só a versão mais recente (a última [release](https://github.com/VOIDpsps/stremio-discord-rpc/releases/latest)) recebe correções de segurança.

## Como reportar uma vulnerabilidade

**Não abra uma issue pública.** Use o reporte privado do GitHub:
aba **Security → Report a vulnerability** neste repositório.

Inclua, se possível:
- versão do StremioRPC (`--diagnose` mostra) e do Windows;
- passos para reproduzir ou prova de conceito;
- impacto esperado (o que um atacante consegue fazer e em quais condições).

A resposta inicial deve vir em até 7 dias. Depois da correção publicada, o crédito é dado a quem reportou, se desejar.

## Escopo

O modelo de ameaça e as proteções existentes estão descritos na seção **Segurança** do [README](README.md#segurança).
Estão **fora do escopo**: os riscos residuais listados lá (porta de depuração usada por programas locais, malware já rodando
na conta do usuário) e vulnerabilidades do próprio Stremio, do WebView2 ou do Discord, que devem ser reportadas aos respectivos projetos.
