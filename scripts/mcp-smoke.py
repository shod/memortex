"""Check the MCP server of an installed memortex: the server name and the tool list.

Usage: python3 mcp-smoke.py <path to the memortex binary>
The daemon must run, because the tools need the database.
"""
import json
import subprocess
import sys

REQUIRED_TOOLS = {"search", "get_card", "get_decisions", "record_note"}

proc = subprocess.Popen([sys.argv[1], "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)


def send(message):
    proc.stdin.write(json.dumps(message) + "\n")
    proc.stdin.flush()


try:
    send({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {
        "protocolVersion": "2024-11-05", "capabilities": {}, "clientInfo": {"name": "smoke", "version": "1"}}})
    server = json.loads(proc.stdout.readline())["result"]["serverInfo"]
    send({"jsonrpc": "2.0", "method": "notifications/initialized"})
    send({"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
    tools = {tool["name"] for tool in json.loads(proc.stdout.readline())["result"]["tools"]}
finally:
    proc.kill()

print("server:", server)
print("tools:", ", ".join(sorted(tools)))
if server.get("name") != "memortex":
    sys.exit("unexpected MCP server name: %r" % server.get("name"))
if not REQUIRED_TOOLS <= tools:
    sys.exit("missing tools: %s" % ", ".join(sorted(REQUIRED_TOOLS - tools)))
