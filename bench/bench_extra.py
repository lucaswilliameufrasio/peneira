"""Variantes justas: D sem truncar (lossless) e A com `fields` na listagem."""
import os
BENCH_DIR = os.environ.get("BENCH_DIR", "/tmp/opencode/ghbench")
PENEIRA_BIN = os.environ.get("PENEIRA_BIN", "/tmp/opencode/peneira")
import json, subprocess, sys, re
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from mcpclient import MCP, tok

OUT = os.path.join(BENCH_DIR, "out")
Q = """query($o:String!,$r:String!,$n:Int!){repository(owner:$o,name:$r){pullRequest(number:$n){
 comments(last:50){nodes{author{login} body}}
 reviews(last:50){nodes{author{login} state body}}
 reviewThreads(first:100){nodes{isResolved isOutdated path line comments(first:20){nodes{author{login} body}}}}}}}"""


def clean(s):
    s = re.sub(r"<!--.*?-->", "", s or "", flags=re.S)  # marcadores HTML invisíveis
    return re.sub(r"\n{3,}", "\n\n", s).strip()


def d_full(o, r, n):
    out = subprocess.check_output(["gh", "api", "graphql", "-f", f"query={Q}", "-F", f"o={o}", "-F", f"r={r}", "-F", f"n={n}"], text=True)
    pr = json.loads(out)["data"]["repository"]["pullRequest"]
    L = [f"[conv] {c['author']['login']}: {clean(c['body'])}" for c in pr["comments"]["nodes"]]
    L += [f"[review {v['state']}] {v['author']['login']}: {clean(v['body'])}" for v in pr["reviews"]["nodes"] if v["body"]]
    for t in pr["reviewThreads"]["nodes"]:
        L.append(f"[thread {'resolvida' if t['isResolved'] else 'ABERTA'}] {t['path']}:{t['line']}")
        L += [f"  {c['author']['login']}: {clean(c['body'])}" for c in t["comments"]["nodes"]]
    return "\n".join(L)


token = subprocess.check_output(["gh", "auth", "token"], text=True).strip()
m = MCP(["docker", "run", "-i", "--rm", "-e", "GITHUB_PERSONAL_ACCESS_TOKEN", "ghcr.io/github/github-mcp-server:latest",
         "stdio", "--toolsets", "pull_requests"], {"GITHUB_PERSONAL_ACCESS_TOKEN": token})
for o, r, n in [("lucaswilliameufrasio", "cururu-demo", 48), ("github", "github-mcp-server", 4152)]:
    t = d_full(o, r, n)
    open(f"{OUT}/{r}-comentarios-Dfull.txt", "w").write(t)
    print(f"{r}: D-full comentarios tokens={tok(t)}")
    a, _ = m.call("list_pull_requests", dict(owner=o, repo=r, state="open", perPage=30,
                                             fields=["number", "title", "user", "draft", "updated_at"]))
    open(f"{OUT}/{r}-listar-Afields.txt", "w").write(a)
    print(f"{r}: A+fields listar tokens={tok(a)}  amostra={a[:300]!r}")
m.close()
