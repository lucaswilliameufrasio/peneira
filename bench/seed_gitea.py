"""Popula o Gitea local com um PR equivalente ao cururu-demo#48 (mesmos paths, linhas e corpos)."""
import os
BENCH_DIR = os.environ.get("BENCH_DIR", "/tmp/opencode/ghbench")
PENEIRA_BIN = os.environ.get("PENEIRA_BIN", "/tmp/opencode/peneira")
import json, subprocess, urllib.request, base64

G = "http://localhost:3300/api/v1"
TOK = open(BENCH_DIR + "/gitea_token").read().strip()
REV = open(BENCH_DIR + "/gitea_token_rev").read().strip()


def api(method, path, body=None, tok=TOK):
    req = urllib.request.Request(G + path, method=method, data=json.dumps(body).encode() if body is not None else None,
                                 headers={"Authorization": f"token {tok}", "Content-Type": "application/json"})
    with urllib.request.urlopen(req) as r:
        raw = r.read()
        return json.loads(raw) if raw else None


Q = """{repository(owner:"lucaswilliameufrasio",name:"cururu-demo"){pullRequest(number:48){
 title body comments(last:20){nodes{body}} reviews(last:20){nodes{body}}
 reviewThreads(first:50){nodes{path line comments(first:5){nodes{body}}}}}}}"""
pr = json.loads(subprocess.check_output(["gh", "api", "graphql", "-f", f"query={Q}"], text=True))["data"]["repository"]["pullRequest"]

api("POST", "/user/repos", {"name": "demo", "auto_init": True, "default_branch": "main"})
api("PUT", "/repos/bench/demo/collaborators/reviewer", {"permission": "write"})
threads = pr["reviewThreads"]["nodes"]
paths = sorted({t["path"] for t in threads})
for p in paths:
    content = "\n".join(f"// linha {i}" for i in range(1, 200)) + "\n"
    api("POST", f"/repos/bench/demo/contents/{p}", {"content": base64.b64encode(content.encode()).decode(),
                                                    "message": f"add {p}", "branch": "main", "new_branch": "feature"} if p == paths[0]
        else {"content": base64.b64encode(content.encode()).decode(), "message": f"add {p}", "branch": "feature"})
new = api("POST", "/repos/bench/demo/pulls", {"title": pr["title"], "body": pr["body"], "head": "feature", "base": "main"})
n, sha = new["number"], new["head"]["sha"]
for c in pr["comments"]["nodes"]:
    api("POST", f"/repos/bench/demo/issues/{n}/comments", {"body": c["body"]}, tok=REV)
for ctx in ("analyzers", "gate", "review", "Cururu review"):
    api("POST", f"/repos/bench/demo/statuses/{sha}", {"state": "success", "context": ctx, "description": "ok"})
# um review por thread, como o Cururu faz no GitHub
for t, rv in zip(threads, pr["reviews"]["nodes"]):
    api("POST", f"/repos/bench/demo/pulls/{n}/reviews", {"event": "COMMENT", "body": rv["body"] or "",
        "comments": [{"path": t["path"], "body": t["comments"]["nodes"][0]["body"], "new_position": t["line"] or 1}]}, tok=REV)
print("PR", n, "threads", len(threads), "files", len(paths))
