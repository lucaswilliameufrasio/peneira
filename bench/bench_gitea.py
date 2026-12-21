"""Benchmark Gitea: MCP oficial (A) vs protótipo compacto (D) no PR equivalente ao cururu-demo#48."""
import os
BENCH_DIR = os.environ.get("BENCH_DIR", "/tmp/opencode/ghbench")
PENEIRA_BIN = os.environ.get("PENEIRA_BIN", "/tmp/opencode/peneira")
import json, sys, urllib.request, re
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from mcpclient import MCP, tok, tools_cost

TOK = open(BENCH_DIR + "/gitea_token").read().strip()
O, R, N = "bench", "demo", 1
OUT = os.path.join(BENCH_DIR, "out")
m = MCP(["docker", "run", "-i", "--rm", "--network", "host", "-e", "GITEA_HOST=http://localhost:3300",
         "-e", "GITEA_ACCESS_TOKEN", "docker.gitea.com/gitea-mcp-server:latest"], {"GITEA_ACCESS_TOKEN": TOK})
B = dict(owner=O, repo=R, pull_number=N)


def a(name, args, log):
    t, e = m.call(name, args)
    log.append(f"### {name} {args.get('method', '')}\n{t}")
    return t


def reviews_ids(t):
    try:
        data = json.loads(t)
        data = data if isinstance(data, list) else data.get("reviews", data.get("items", []))
        return [r["id"] for r in data]
    except Exception:
        return [int(x) for x in re.findall(r'"id":\s*(\d+)', t)][:50]


calls = {}


def run_a(sc):
    log = []
    if sc == "listar_prs_abertos":
        a("list_pull_requests", dict(owner=O, repo=R, state="open"), log)
    else:
        first = ["get", "get_status"] if sc == "pendencias_merge" else ["get_comments"]
        for meth in first:
            a("pull_request_read", {**B, "method": meth}, log)
        ids = reviews_ids(a("pull_request_read", {**B, "method": "get_reviews"}, log))
        for i in ids:
            a("pull_request_read", {**B, "method": "get_review_comments", "review_id": i}, log)
    calls[("A", sc)] = len(log)
    return "\n".join(log)


# ---- D: o que um MCP sob medida devolveria (REST internamente, texto compacto para o agente)
G = "http://localhost:3300/api/v1"
rest_calls = 0


def get(path):
    global rest_calls
    rest_calls += 1
    req = urllib.request.Request(G + path, headers={"Authorization": f"token {TOK}"})
    return json.loads(urllib.request.urlopen(req).read())


def clean(s):
    return re.sub(r"<!--.*?-->", "", s or "", flags=re.S).strip()


def threads():
    out = []
    for rv in get(f"/repos/{O}/{R}/pulls/{N}/reviews"):
        for c in get(f"/repos/{O}/{R}/pulls/{N}/reviews/{rv['id']}/comments"):
            out.append((rv, c))
    return out


def run_d(sc):
    global rest_calls
    rest_calls = 0
    L = []
    if sc == "comentarios":
        for c in get(f"/repos/{O}/{R}/issues/{N}/comments"):
            L.append(f"[conv] {c['user']['login']}: {clean(c['body'])}")
        for rv, c in threads():
            st = "resolvida" if c.get("resolver") else "ABERTA"
            L.append(f"[thread {st}] {c['path']}:{c.get('position') or c.get('original_position')}\n  {c['user']['login']}: {clean(c['body'])}")
    elif sc == "pendencias_merge":
        pr = get(f"/repos/{O}/{R}/pulls/{N}")
        st = get(f"/repos/{O}/{R}/commits/{pr['head']['sha']}/status")
        bad = [s for s in st["statuses"] if s["status"] != "success"]
        L.append(f"{pr['state']} draft={pr.get('draft')} mergeable={pr['mergeable']} head={pr['head']['sha'][:8]}")
        L.append(f"checks: {st['state']} ({len(st['statuses'])} total, {len(bad)} pendentes/falhando)")
        L += [f"  - {s['context']}: {s['status']}" for s in bad]
        op = [(rv, c) for rv, c in threads() if not c.get("resolver")]
        L.append(f"threads abertas: {len(op)}")
        L += [f"  - {c['path']}:{c.get('position')} {c['user']['login']}: {' '.join(clean(c['body']).split())[:100]}…" for _, c in op]
    else:
        for p in get(f"/repos/{O}/{R}/pulls?state=open"):
            L.append(f"#{p['number']} {p['title'][:70]} | {p['user']['login']} | draft={p.get('draft')} merge={p['mergeable']}")
    calls[("D", sc)] = rest_calls
    return "\n".join(L)


for sc in ("comentarios", "pendencias_merge", "listar_prs_abertos"):
    ta, td = run_a(sc), run_d(sc)
    open(f"{OUT}/gitea-{sc}-A.txt", "w").write(ta)
    open(f"{OUT}/gitea-{sc}-D.txt", "w").write(td)
    print(f"{sc:20s} A: {calls[('A', sc)]:2d} chamadas MCP, {tok(ta):6d} tokens | D: 1 chamada MCP ({calls[('D', sc)]} REST internas), {tok(td):6d} tokens")
m.close()
