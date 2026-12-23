# peneira

Estado e comentários de pull request no **GitHub** e no **Gitea**, em texto curto para agentes.

A peneira responde às perguntas que um agente faz o tempo todo, "posso mesclar?", "o que falta
resolver?", "quais PRs estão abertos?", com **uma chamada** e só o que muda a decisão. A saída é a mesma
nas duas plataformas.

```
$ peneira status lucaswilliameufrasio/cururu-demo#48
lucaswilliameufrasio/cururu-demo#48 feat: admin login, CSV export… [eval/critical-mix → main] head 21de5119
veredito: a plataforma deixa mesclar, mas há 12 thread(s) aberta(s)
plataforma: mergeable=mergeable · estado=CLEAN · review=—
checks: 4 ok, 3 ignorado(s)
threads abertas (12):
  - src/login.rs:39 #5000578192 github-actions: **HIGH**: Senha de administrador padrão "changeme" quando a…
  …
```

Repare no veredito: o GitHub diz `CLEAN`, mas há 12 achados abertos. Um `gh pr view --json mergeStateStatus`
diria "pode mesclar".

## Para que serve

- **Antes de mesclar:** saber se falta algo, mesmo quando a plataforma libera o botão.
- **Ao responder uma revisão:** ler só os comentários abertos, com arquivo e linha, e responder ou resolver cada um.
- **Quando o CI falha:** ver o trecho do log com o erro, sem baixar o log inteiro.
- **Ao começar o dia:** listar os PRs abertos de um repositório, um por linha.

## O que resolve

Um agente que consulta PRs pelos servidores MCP oficiais faz várias chamadas e recebe muito texto que não
muda a decisão. Isso gasta tokens e limite de API, e ainda pode esconder o que falta. A peneira junta tudo
em uma resposta curta.

Medido contra os servidores MCP oficiais (`github-mcp-server` v2.4.1 e `gitea-mcp-server`), nos mesmos PRs
(detalhes em [docs/benchmark.md](docs/benchmark.md)):

| | oficial | peneira |
|---|---|---|
| custo fixo (definição das tools) | 13.8k tokens (GitHub) · 10.6k (Gitea) | **551** (4 tools) · 841 com escrita |
| pendências para merge | 5 a 15 chamadas · 6.9k–8.9k tokens | **1 chamada · 158–654** |
| comentários (padrão: abertas, resumidas) | 3 a 14 chamadas · 7.6k–9.7k | **1 chamada · 0.9k–1.4k** |
| comentários completos, sem perda | 7.6k–9.7k | 4.5k–5.4k |
| listar PRs abertos | 12k–45k | ~1k |
| por que o check falhou? | 2 chamadas · 4.1k (com `tail_lines=40`; 29.8k no padrão), sem o erro | **1 chamada · 1.7k, com o erro** |
| mesma consulta repetida 10× em 20s | 10× a API | **1×** (cache de 30s) |

## Por que "Peneira"?

Peneira é o utensílio que separa o que interessa do resto. No Pará, a de fibra vegetal se chama urupema.
Aqui ela faz isso com o pull request: o que não muda a decisão fica de fora, o que falta resolver passa.

## Tools (MCP) e comandos (CLI)

| MCP | CLI | o que faz |
|---|---|---|
| `pr_status {pr}` | `peneira status <pr>` | veredito de merge: conflito, review, checks falhando/pendentes (com obrigatórios), threads abertas |
| `pr_comments {pr, resolved?, full?}` | `peneira comments [-resolved] [-full] <pr>` | conversa, reviews e threads com `arquivo:linha` e `#id`; padrão: só abertas, 300 caracteres |
| `pr_list {repo, limit?}` | `peneira list [-limit N] <repo>` | PRs abertos, um por linha, só com as flags que fogem do padrão |
| `pr_check_logs {pr, check?, lines?}` | `peneira logs [-check nome] [-lines N] <pr>` | log dos checks que falharam (até 3), cortado no erro |
| `pr_reply {pr, body, in_reply_to?}` ✎ | `peneira reply [-to ID] <pr> <texto\|->` | publica na thread do comentário `ID` ou na conversa do PR |
| `pr_resolve {pr, comment_id, reopen?}` ✎ | `peneira resolve\|unresolve <pr> <ID>` | resolve ou reabre a thread que contém o comentário |

✎ escrita: no MCP, só aparecem com `peneira mcp -write` (ou `PENEIRA_WRITE=1`). Sem isso o servidor é
só leitura. Na CLI os comandos estão sempre disponíveis, porque quem digita já decidiu escrever.
Depois de uma escrita, o cache daquele PR é descartado.

`pr` aceita `owner/repo#48`, `host/owner/repo#48` ou a URL do PR. Sem host, vale `github.com`.

Escolhas que economizam tokens:

- resposta só em texto, sem `structuredContent` (muitos harnesses mandariam os dois ao modelo);
- marcadores HTML de bots (`<!-- … -->`) somem sempre; tags HTML somem no modo resumido;
- checks ok e flags no valor padrão não são listados, só contados;
- threads resolvidas viram contagem, a menos que se peça `resolved`;
- no log, o recorte termina no último marcador de falha (`##[error]` no GitHub, `❌ Failure` no Gitea),
  e a limpeza pós-job fica de fora; linhas de erro de antes do recorte (até 10) vêm junto. O log inteiro
  é lido em stream, mas só o último 1 MiB fica em memória.

## Configuração

| variável | uso |
|---|---|
| `GITHUB_TOKEN` ou `GH_TOKEN` | token do github.com; sem ela, a peneira usa `gh auth token` |
| `PENEIRA_GITHUB_HOSTS` | hosts de GitHub Enterprise Server, separados por vírgula (token via `gh auth token --hostname`) |
| `PENEIRA_GITEA_URL` | raiz do Gitea, ex.: `https://gitea.example.com` |
| `PENEIRA_GITEA_TOKEN_FILE` | arquivo com o token do Gitea (preferido) |
| `PENEIRA_GITEA_TOKEN` | token do Gitea direto no ambiente |

`peneira hosts` lista o que ficou configurado. Nenhum token aparece em log ou saída. No GitHub, o log de
job redireciona para um armazenamento externo, e o token não é repassado nesse salto.

### Token do Gitea

Crie em *Configurações → Aplicações*, com as permissões mínimas (conferidas no Gitea 28.5):

| uso | permissões |
|---|---|
| só leitura | `read:repository` e `read:issue` |
| com `reply` e `resolve` | `write:repository` e `write:issue` |

Sem a permissão de issue, `status`, `list` e `logs` funcionam, mas `comments` responde 403. Para gravar o
token sem mostrá-lo na tela nem deixá-lo no histórico:

```sh
bash -c 'umask 077; mkdir -p ~/.config/peneira; read -rsp "Token: " t; printf %s "$t" > ~/.config/peneira/gitea-token'
```

Use o caminho absoluto em `PENEIRA_GITEA_TOKEN_FILE`: a peneira não expande `~`. Ela também não lê o
login da CLI oficial do Gitea (`tea`).

### OpenCode

```json
{
  "mcp": {
    "peneira": {
      "type": "local",
      "command": ["peneira", "mcp"],
      "environment": { "PENEIRA_GITEA_URL": "https://gitea.example.com", "PENEIRA_GITEA_TOKEN_FILE": "/home/voce/.config/peneira/gitea-token" }
    }
  }
}
```

## Desenvolvimento

```sh
mise install      # Go e golangci-lint nas versões do mise.toml
make check        # fmt-check, vet, lint e testes com -race
make build        # bin/peneira
```

## Limites conhecidos

**Veredito**

- `PRONTO` só sai quando tudo o que a peneira consulta foi lido. Se a plataforma ainda calcula a
  mergeabilidade, se as regras não puderam ser lidas ou se havia mais itens do que os lidos, sai
  `INDEFINIDO` com o motivo. Enquanto ela calcula, a resposta não vai para o cache.
- As demais respostas ficam 30s em cache: uma mudança feita fora da peneira pode demorar isso para aparecer.

**Gitea**

- Testado em instância local (28.5: leitura, escrita e logs) e no gitea.com (29.0-dev: só leitura, sem
  token). Versões sem os endpoints de
  resposta, de resolução de thread ou de jobs do Actions não terão essas funções.
- Uma instância de Gitea por vez.
- A API não diz se um PR não mesclável tem conflito ou ainda está sendo verificado; a saída avisa. Todo
  rascunho aparece com `mergeable=unknown`.
- Não entram no veredito as regras que a API do branch não expõe, como aprovação obsoleta e arquivos
  protegidos. Nesses casos pode sair `PRONTO` e o Gitea recusar o merge.
- As threads são agrupadas por arquivo e linha: duas conversas na mesma linha aparecem como uma. Ela conta
  como resolvida quando qualquer comentário dela está resolvido.
- Sem GraphQL, uma consulta faz várias chamadas REST internas, incluindo uma por review (até 8 em paralelo).

**Volume**

- Checks: até 2.000 no GitHub e 1.000 no Gitea.
- GitHub: até 100 threads e os últimos 100 comentários e 100 reviews. Gitea: até 500 comentários e 500
  reviews. Passou disso, a saída avisa.
- `list`: 30 PRs por padrão, no máximo 100 no GitHub e 50 no Gitea, sem avisar que há mais. No Gitea, a
  lista não traz checks nem review.

**Logs**

- No gitea.com, ler log exige token mesmo em repositório público; o resto da leitura pública não exige.
- Só GitHub Actions e Gitea Actions. Checks de outros CIs aparecem com o link e uma nota.
- Até 3 logs por chamada, lidos do último 1 MiB de cada um.
