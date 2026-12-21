# Benchmark: peneira × servidores MCP oficiais × gh

Executado em 2026-12-21. Os números absolutos dependem do tokenizer; as proporções entre as abordagens
é que contam.

## Método

- **Tokens**: `tiktoken` com o encoding `o200k_base`. Não é o tokenizer do Claude; serve como proxy.
- **Custo fixo**: JSON com `name`, `description` e `input_schema` de cada tool, o que um harness injeta no
  contexto quando carrega todas as tools logo de saída. Harnesses com carga sob demanda (Code Mode do
  OpenCode, tool search do Claude Code) pagam bem menos que isso.
- **Custo por operação**: texto devolvido ao modelo, somado em todas as chamadas necessárias para
  responder ao cenário.
- **Alvos**:
  - `lucaswilliameufrasio/cururu-demo#48` (12 reviews, 12 threads abertas, 7 checks);
  - `github/github-mcp-server#4152` (público; 8 threads, 1 aberta, 14 checks, bloqueado por review);
  - Gitea 28.5 local (Docker) com um PR equivalente ao #48: mesmos arquivos, linhas e corpos
    (`bench/seed_gitea.py`).
- **Servidores**: `ghcr.io/github/github-mcp-server` v2.4.1 e `docker.gitea.com/gitea-mcp-server`.

Abordagens:

| | descrição |
|---|---|
| A | MCP oficial com o uso natural das tools (`pull_request_read` por método; `list_pull_requests`) |
| A+fields | `list_pull_requests` com `fields` (melhor caso do oficial) |
| B | `gh` como agentes costumam usar (`gh pr view --comments`, `gh api …/comments`, `--json` amplo) |
| C | `gh` enxuto com `--jq` |
| D/peneira | uma consulta (GraphQL no GitHub, REST paralelo no Gitea) renderizada em texto compacto |

## Custo fixo

| servidor | tools | tokens |
|---|---|---|
| GitHub oficial, padrão | 47 | 13 822 |
| GitHub oficial `--read-only` | 27 | 7 765 |
| GitHub oficial `--toolsets pull_requests,actions` | 14 | 5 450 |
| GitHub oficial `--toolsets all` | 96 | 29 907 |
| Gitea oficial | 48 | 10 621 |
| **peneira** (só leitura) | 4 | **551** |
| **peneira** `-write` | 6 | 841 |

## Por operação (tokens; chamadas entre parênteses)

### cururu-demo#48

| cenário | A | B | C | peneira |
|---|---|---|---|---|
| pendências para merge | 6 923 (5) | 17 917 (3) ⚠️ | 348 (2) ❌ | **654 (1)** |
| comentários, completo | 9 711 (3) | 20 421 (2) ⚠️ | 5 663 (2) ⚠️ | 5 433 (1) |
| comentários, padrão | | | | **1 350 (1)** |
| listar PRs abertos | 12 323 (1) · A+fields 2 965 | 22 719 (1) | 1 541 (1) | **1 009 (1)** |

### github-mcp-server#4152

| cenário | A | B | C | peneira |
|---|---|---|---|---|
| pendências para merge | 8 939 (5) | 14 173 (3) ⚠️ | 542 (2) ❌ | **158 (1)** |
| comentários, completo | 7 556 (3) | 15 903 (2) ⚠️ | 4 264 (2) ⚠️ | 4 462 (1) |
| comentários, padrão | | | | **869 (1)** |
| listar PRs abertos | 45 310 (1) · A+fields 2 598 | 33 132 (1) | 1 287 (1) | **894 (1)** |

### Gitea (PR equivalente ao #48)

| cenário | oficial | peneira |
|---|---|---|
| pendências para merge | 6 908 (15) | **596 (1)**, 15 REST internas |
| comentários, completo | 8 589 (14) | 5 372 (1), 14 REST internas |
| comentários, padrão | | **1 289 (1)** |

No Gitea oficial, `get_review_comments` exige `review_id`: ler as threads custa uma chamada por review
(N+1). `pull_request_read` também aceita `wait_seconds`, uma espera embutida na tool.

⚠️ não mostra se cada thread está resolvida. ❌ responde "MERGEABLE CLEAN" sem nenhuma das 12 threads
abertas, incluindo achados HIGH: barato por estar incompleto.

### Por que o check falhou? (github-mcp-server#4008, job "Analyze (go)")

| abordagem | chamadas | tokens | contém o erro? |
|---|---|---|---|
| oficial: `get_check_runs` + `get_job_logs` padrão (500 linhas) | 2 | 2 218 + 27 587 | sim, no meio |
| oficial: `get_check_runs` + `get_job_logs tail_lines=40` | 2 | 2 218 + 1 860 | **não**: as 40 linhas finais são limpeza pós-job |
| peneira `pr_check_logs check=go` (40 linhas) | 1 | 1 723 | sim, na última linha |

## Cota da API

Dez `pr_status` iguais em sequência consumiram **0** pontos de GraphQL além do primeiro (cache de 30s).
Motivação real: o `gh-spy` registrou, em 24h, uma sessão com 1 512 chamadas GraphQL em polling (~1/s) e
outra com `pr view` 47× e `run list`/`run view` 16× cada.

## Reproduzir

```sh
python3 -m venv /tmp/opencode/ghbench/venv && /tmp/opencode/ghbench/venv/bin/pip install tiktoken
make build && export PENEIRA_BIN=$PWD/bin/peneira BENCH_DIR=/tmp/opencode/ghbench
# Gitea local: suba docker.gitea.com/gitea em 127.0.0.1:3300, crie os usuários bench e reviewer,
# grave os tokens em $BENCH_DIR/gitea_token e gitea_token_rev e rode bench/seed_gitea.py
python -I bench/toolslist.py && python -I bench/bench.py && python -I bench/bench_extra.py
python -I bench/bench_gitea.py && python -I bench/bench_peneira.py
```

Uma rodada completa gasta cerca de 40 chamadas da cota do GitHub.
