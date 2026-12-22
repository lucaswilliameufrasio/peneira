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

## Por que existe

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

### OpenCode

```json
{
  "mcp": {
    "peneira": {
      "type": "local",
      "command": ["peneira", "mcp"],
      "environment": { "PENEIRA_GITEA_URL": "https://gitea.example.com", "PENEIRA_GITEA_TOKEN_FILE": "~/.config/peneira/gitea-token" }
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

### Limites conhecidos

- **Gitea**: sem GraphQL, uma consulta faz várias chamadas REST internas (em paralelo, até 8). Os checks
  obrigatórios (inclusive com curinga) e o número de aprovações vêm das regras efetivas do branch, sem
  exigir admin. O Gitea não diz se um PR não mesclável tem conflito ou ainda está sendo verificado, e a
  saída avisa isso. Regras que a API do branch não expõe (aprovação obsoleta, arquivos protegidos) não
  entram no veredito. As threads são agrupadas por arquivo e linha.
- **Veredito**: `PRONTO` só sai quando tudo foi verificado. Se a plataforma ainda calcula a
  mergeabilidade, se as regras não puderam ser lidas ou se havia mais itens do que os lidos, sai
  `INDEFINIDO` com o motivo; enquanto ela calcula, a resposta não vai para o cache.
- **GitHub**: carrega até 100 threads, 50 comentários por thread e os últimos 100 comentários e reviews.
  Passou disso, a saída avisa.
- **Logs**: GitHub Actions e Gitea Actions (testado no Gitea 28.5, que tem a API de jobs). Checks de
  outros CIs aparecem com o link e a nota de que o log não está disponível pela API.
- **Gitea** guarda o "resolvido" por comentário; a peneira considera a thread resolvida quando
  qualquer comentário dela está resolvido, que é como a interface do Gitea mostra.
