"""Cliente MCP stdio mínimo para medir tamanho de tools/list e de respostas."""
import os
BENCH_DIR = os.environ.get("BENCH_DIR", "/tmp/opencode/ghbench")
PENEIRA_BIN = os.environ.get("PENEIRA_BIN", "/tmp/opencode/peneira")
import json, subprocess, sys, os

import tiktoken

ENC = tiktoken.get_encoding("o200k_base")


def tok(s: str) -> int:
    return len(ENC.encode(s))


class MCP:
    def __init__(self, cmd, env=None):
        self.p = subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  stderr=open(BENCH_DIR + "/stderr.log","a"), env={**os.environ, **(env or {})}, text=True)
        self.i = 0
        self.req("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                "clientInfo": {"name": "bench", "version": "0"}})
        self.note("notifications/initialized")

    def note(self, method):
        self.p.stdin.write(json.dumps({"jsonrpc": "2.0", "method": method}) + "\n")
        self.p.stdin.flush()

    def req(self, method, params):
        self.i += 1
        self.p.stdin.write(json.dumps({"jsonrpc": "2.0", "id": self.i, "method": method, "params": params}) + "\n")
        self.p.stdin.flush()
        while True:
            line = self.p.stdout.readline()
            if not line:
                raise RuntimeError("server closed")
            m = json.loads(line)
            if m.get("id") == self.i:
                if "error" in m:
                    raise RuntimeError(m["error"])
                return m["result"]

    def tools(self):
        out, cursor = [], None
        while True:
            r = self.req("tools/list", {"cursor": cursor} if cursor else {})
            out += r["tools"]
            cursor = r.get("nextCursor")
            if not cursor:
                return out

    def call(self, name, args):
        r = self.req("tools/call", {"name": name, "arguments": args})
        text = "\n".join(c.get("text", "") for c in r.get("content", []) if c.get("type") == "text")
        return text, r.get("isError", False)

    def close(self):
        self.p.kill()


def tools_cost(tools):
    # o que o harness injeta no contexto: nome + descrição + inputSchema de cada tool
    s = json.dumps([{"name": t["name"], "description": t.get("description", ""),
                     "input_schema": t.get("inputSchema", {})} for t in tools], ensure_ascii=False)
    return len(tools), tok(s), len(s)
