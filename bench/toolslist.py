import os
BENCH_DIR = os.environ.get("BENCH_DIR", "/tmp/opencode/ghbench")
PENEIRA_BIN = os.environ.get("PENEIRA_BIN", "/tmp/opencode/peneira")
import json, subprocess, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from mcpclient import MCP, tools_cost

token = subprocess.check_output(["gh", "auth", "token"], text=True).strip()
GH = ["docker", "run", "-i", "--rm", "-e", "GITHUB_PERSONAL_ACCESS_TOKEN"]
IMG = "ghcr.io/github/github-mcp-server:latest"
variants = {
    "github oficial (default)": GH + [IMG, "stdio"],
    "github oficial --read-only": GH + [IMG, "stdio", "--read-only"],
    "github oficial toolsets=pull_requests,actions": GH + [IMG, "stdio", "--toolsets", "pull_requests,actions"],
    "github oficial --toolsets all": GH + [IMG, "stdio", "--toolsets", "all"],
}
res = {}
for name, cmd in variants.items():
    m = MCP(cmd, {"GITHUB_PERSONAL_ACCESS_TOKEN": token})
    t = m.tools()
    res[name] = tools_cost(t)
    if name.endswith("(default)"):
        json.dump(t, open(BENCH_DIR + "/github_default_tools.json", "w"), indent=1)
    if name.endswith("all"):
        json.dump(t, open(BENCH_DIR + "/github_all_tools.json", "w"), indent=1)
    m.close()

# gitea oficial: tools/list não precisa de instância ativa
m = MCP(["docker", "run", "-i", "--rm", "-e", "GITEA_HOST=https://gitea.example.invalid", "-e", "GITEA_ACCESS_TOKEN=x",
         "docker.gitea.com/gitea-mcp-server:latest"])
t = m.tools(); res["gitea oficial"] = tools_cost(t)
json.dump(t, open(BENCH_DIR + "/gitea_tools.json", "w"), indent=1)
m.close()

for k, (n, tk, b) in res.items():
    print(f"{k:50s} tools={n:4d} tokens={tk:7d} bytes={b}")
