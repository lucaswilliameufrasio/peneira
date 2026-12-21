"""Benchmark: tokens de resposta e nº de chamadas por cenário e abordagem."""
import os
BENCH_DIR = os.environ.get("BENCH_DIR", "/tmp/opencode/ghbench")
PENEIRA_BIN = os.environ.get("PENEIRA_BIN", "/tmp/opencode/peneira")
import json, subprocess, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from mcpclient import MCP, tok

TARGETS = [("lucaswilliameufrasio", "cururu-demo", 48), ("github", "github-mcp-server", 4152)]
OUT = os.path.join(BENCH_DIR, "out")
subprocess.run(["mkdir", "-p", OUT])


def sh(cmd):
    r = subprocess.run(cmd, shell=True, capture_output=True, text=True)
    return r.stdout + (r.stderr if r.returncode else "")


token = subprocess.check_output(["gh", "auth", "token"], text=True).strip()
gh_mcp = MCP(["docker", "run", "-i", "--rm", "-e", "GITHUB_PERSONAL_ACCESS_TOKEN",
              "ghcr.io/github/github-mcp-server:latest", "stdio", "--toolsets", "pull_requests,actions"],
             {"GITHUB_PERSONAL_ACCESS_TOKEN": token})

# ---------- D: protótipo sob medida (1 GraphQL, saída em texto compacto) ----------
Q_COMMENTS = """query($o:String!,$r:String!,$n:Int!){repository(owner:$o,name:$r){pullRequest(number:$n){
 comments(last:50){nodes{author{login} body createdAt}}
 reviews(last:50){nodes{author{login} state body submittedAt}}
 reviewThreads(first:100){nodes{isResolved isOutdated path line comments(first:20){nodes{author{login} body}}}}}}}"""

Q_MERGE = """query($o:String!,$r:String!,$n:Int!){repository(owner:$o,name:$r){pullRequest(number:$n){
 state isDraft mergeable mergeStateStatus reviewDecision baseRefName headRefOid
 reviewRequests(first:10){nodes{requestedReviewer{... on User{login} ... on Team{slug}}}}
 commits(last:1){nodes{commit{statusCheckRollup{state contexts(first:100){nodes{
   ... on CheckRun{name conclusion status isRequired(pullRequestNumber:$n)}
   ... on StatusContext{context state isRequired(pullRequestNumber:$n)}}}}}}}
 reviewThreads(first:100){nodes{isResolved path line comments(first:1){nodes{author{login} body}}}}}}}"""

Q_LIST = """query($o:String!,$r:String!){repository(owner:$o,name:$r){pullRequests(states:OPEN,first:30,orderBy:{field:UPDATED_AT,direction:DESC}){
 nodes{number title author{login} isDraft reviewDecision mergeable updatedAt
 commits(last:1){nodes{commit{statusCheckRollup{state}}}}}}}}"""


def gql(q, **v):
    args = " ".join(f"-F {k}={val}" for k, val in v.items())
    return json.loads(sh(f"gh api graphql -f query='{q}' {args}"))["data"]["repository"]


def one(s, n=160):
    s = " ".join((s or "").split())
    return s if len(s) <= n else s[:n] + "…"


def d_comments(o, r, n):
    pr = gql(Q_COMMENTS, o=o, r=r, n=n)["pullRequest"]
    L = []
    for c in pr["comments"]["nodes"]:
        L.append(f"[conv] {c['author']['login']}: {one(c['body'], 400)}")
    for rv in pr["reviews"]["nodes"]:
        if rv["body"] or rv["state"] != "COMMENTED":
            L.append(f"[review {rv['state']}] {rv['author']['login']}: {one(rv['body'], 400)}")
    for t in pr["reviewThreads"]["nodes"]:
        st = "resolvida" if t["isResolved"] else ("desatualizada" if t["isOutdated"] else "ABERTA")
        L.append(f"[thread {st}] {t['path']}:{t['line']}")
        for c in t["comments"]["nodes"]:
            L.append(f"  {c['author']['login']}: {one(c['body'], 400)}")
    return "\n".join(L), 1


def d_merge(o, r, n):
    pr = gql(Q_MERGE, o=o, r=r, n=n)["pullRequest"]
    roll = (pr["commits"]["nodes"][0]["commit"]["statusCheckRollup"] or {})
    ctx = (roll.get("contexts") or {}).get("nodes", [])
    bad = [c for c in ctx if (c.get("conclusion") or c.get("state")) not in ("SUCCESS", "NEUTRAL", "SKIPPED")]
    open_t = [t for t in pr["reviewThreads"]["nodes"] if not t["isResolved"]]
    reqs = [x["requestedReviewer"].get("login") or x["requestedReviewer"].get("slug") for x in pr["reviewRequests"]["nodes"]]
    L = [f"{pr['state']} draft={pr['isDraft']} mergeable={pr['mergeable']} merge_state={pr['mergeStateStatus']} review={pr['reviewDecision']} head={pr['headRefOid'][:8]}",
         f"checks: {roll.get('state')} ({len(ctx)} total, {len(bad)} pendentes/falhando)"]
    for c in bad:
        L.append(f"  - {c.get('name') or c.get('context')}: {c.get('conclusion') or c.get('status') or c.get('state')}{' [obrigatório]' if c.get('isRequired') else ''}")
    if reqs:
        L.append("revisão pedida a: " + ", ".join(reqs))
    L.append(f"threads abertas: {len(open_t)}")
    for t in open_t:
        c = t["comments"]["nodes"][0]
        L.append(f"  - {t['path']}:{t['line']} {c['author']['login']}: {one(c['body'], 100)}")
    return "\n".join(L), 1


def d_list(o, r, n):
    prs = gql(Q_LIST, o=o, r=r)["pullRequests"]["nodes"]
    L = []
    for p in prs:
        ck = ((p["commits"]["nodes"][0]["commit"]["statusCheckRollup"] or {}).get("state")) if p["commits"]["nodes"] else None
        L.append(f"#{p['number']} {one(p['title'], 70)} | {p['author']['login']} | draft={p['isDraft']} review={p['reviewDecision']} merge={p['mergeable']} checks={ck}")
    return "\n".join(L), 1


# ---------- A: MCP oficial ----------
def a_calls(calls):
    outs, errs = [], 0
    for name, args in calls:
        t, e = gh_mcp.call(name, args)
        errs += e
        outs.append(f"### {name} {args.get('method', '')}\n{t}")
    return "\n".join(outs), len(calls)


def a_comments(o, r, n):
    b = dict(owner=o, repo=r, pullNumber=n)
    return a_calls([("pull_request_read", {**b, "method": m}) for m in ("get_comments", "get_reviews", "get_review_comments")])


def a_merge(o, r, n):
    b = dict(owner=o, repo=r, pullNumber=n)
    return a_calls([("pull_request_read", {**b, "method": m}) for m in ("get", "get_status", "get_check_runs", "get_reviews", "get_review_comments")])


def a_list(o, r, n):
    return a_calls([("list_pull_requests", dict(owner=o, repo=r, state="open", perPage=30))])


# ---------- B: gh como agentes costumam usar ----------
def b_run(cmds):
    return "\n".join(f"$ {c}\n{sh(c)}" for c in cmds), len(cmds)


def b_comments(o, r, n):
    R = f"-R {o}/{r}"
    return b_run([f"gh pr view {n} {R} --comments", f"gh api repos/{o}/{r}/pulls/{n}/comments"])


def b_merge(o, r, n):
    R = f"-R {o}/{r}"
    return b_run([f"gh pr view {n} {R} --json mergeable,mergeStateStatus,reviewDecision,isDraft,statusCheckRollup,reviewRequests",
                  f"gh pr checks {n} {R}", f"gh api repos/{o}/{r}/pulls/{n}/comments"])


def b_list(o, r, n):
    return b_run([f"gh pr list -R {o}/{r} --json number,title,author,isDraft,reviewDecision,mergeable,statusCheckRollup,updatedAt"])


# ---------- C: gh enxuto com --jq ----------
def c_comments(o, r, n):
    R = f"-R {o}/{r}"
    return b_run([f"gh pr view {n} {R} --json comments,reviews --jq '(.comments[]|\"[conv] \\(.author.login): \\(.body)\"),(.reviews[]|select(.body!=\"\")|\"[review \\(.state)] \\(.author.login): \\(.body)\")'",
                  f"gh api repos/{o}/{r}/pulls/{n}/comments --jq '.[]|\"\\(.path):\\(.line) \\(.user.login): \\(.body)\"'"])


def c_merge(o, r, n):
    R = f"-R {o}/{r}"
    return b_run([f"gh pr view {n} {R} --json mergeable,mergeStateStatus,reviewDecision,isDraft --jq '[.mergeable,.mergeStateStatus,.reviewDecision,.isDraft]|@tsv'",
                  f"gh pr checks {n} {R}"])


def c_list(o, r, n):
    return b_run([f"gh pr list -R {o}/{r}"])


SCEN = {
    "comentarios": {"A": a_comments, "B": b_comments, "C": c_comments, "D": d_comments},
    "pendencias_merge": {"A": a_merge, "B": b_merge, "C": c_merge, "D": d_merge},
    "listar_prs_abertos": {"A": a_list, "B": b_list, "C": c_list, "D": d_list},
}

rows = []
for o, r, n in TARGETS:
    for sc, fns in SCEN.items():
        for ap, fn in fns.items():
            text, calls = fn(o, r, n)
            open(f"{OUT}/{r}-{sc}-{ap}.txt", "w").write(text)
            rows.append({"pr": f"{r}#{n}", "cenario": sc, "abordagem": ap, "chamadas": calls, "tokens": tok(text), "bytes": len(text)})
gh_mcp.close()
json.dump(rows, open(f"{OUT}/results.json", "w"), indent=1)
for x in rows:
    print(f"{x['pr']:26s} {x['cenario']:20s} {x['abordagem']} calls={x['chamadas']} tokens={x['tokens']:6d}")
