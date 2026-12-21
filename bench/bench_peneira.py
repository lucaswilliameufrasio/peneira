"""peneira (MCP stdio) vs servidores oficiais, mesmos cenários. Lê saídas dos oficiais já gravadas."""
import os
BENCH_DIR = os.environ.get("BENCH_DIR", "/tmp/opencode/ghbench")
PENEIRA_BIN = os.environ.get("PENEIRA_BIN", "/tmp/opencode/peneira")
import os, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from mcpclient import MCP, tok, tools_cost

OUT = os.path.join(BENCH_DIR, "out")
env = {"PENEIRA_GITEA_URL": "http://localhost:3300", "PENEIRA_GITEA_TOKEN_FILE": BENCH_DIR + "/gitea_token"}
m = MCP([PENEIRA_BIN, "mcp"], env)
n, t, _ = tools_cost(m.tools())
print(f"custo fixo peneira: {n} tools, {t} tokens\n")

targets = [("cururu-demo", "lucaswilliameufrasio/cururu-demo#48", "lucaswilliameufrasio/cururu-demo"),
           ("github-mcp-server", "github/github-mcp-server#4152", "github/github-mcp-server"),
           ("gitea", "localhost:3300/bench/demo#1", "localhost:3300/bench/demo")]
plan = [("pendencias_merge", "pr_status", lambda pr, repo: {"pr": pr}),
        ("comentarios", "pr_comments", lambda pr, repo: {"pr": pr, "resolved": True, "full": True}),
        ("comentarios (padrão)", "pr_comments", lambda pr, repo: {"pr": pr}),
        ("listar_prs_abertos", "pr_list", lambda pr, repo: {"repo": repo})]
for name, pr, repo in targets:
    for sc, tool, args in plan:
        text, err = m.call(tool, args(pr, repo))
        base = sc.split(" ")[0]
        off = f"{OUT}/{name}-{base}-A.txt"
        a = tok(open(off).read()) if os.path.exists(off) else None
        open(f"{OUT}/{name}-{sc.replace(' ', '_')}-peneira.txt", "w").write(text)
        ratio = f"{a / max(tok(text), 1):5.1f}x menor" if a else ""
        print(f"{name:18s} {sc:22s} oficial={a if a else '-':>6} peneira={tok(text):6d} {ratio} {'ERRO ' + text if err else ''}")
# polling: 10 chamadas iguais seguidas
import subprocess
before = subprocess.check_output(["gh", "api", "rate_limit", "--jq", ".resources.graphql.used"], text=True).strip()
for _ in range(10):
    m.call("pr_status", {"pr": "lucaswilliameufrasio/cururu-demo#48"})
after = subprocess.check_output(["gh", "api", "rate_limit", "--jq", ".resources.graphql.used"], text=True).strip()
print(f"\n10 pr_status repetidos: graphql used {before} -> {after}")
m.close()
