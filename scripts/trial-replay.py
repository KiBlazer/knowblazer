"""Replay frozen dev queries through isolated MCP processes. Print aggregates only."""
import argparse
import json
import math
import os
from pathlib import Path
import re
import subprocess
import time

parser = argparse.ArgumentParser(description=__doc__)
for key in ("binary", "repo", "cases", "profile"):
    parser.add_argument("--" + key, required=True, type=Path)
args = parser.parse_args()
requests = []
for line in args.cases.read_text().splitlines():
    row = json.loads(line)
    if row["split"] == "dev":
        params = {"task": row["query"], "project": row["project"]}
        requests.append(json.dumps(dict(jsonrpc="2.0", id=len(requests),
                                        method="knowblazer_context", params=params)))
if not requests:
    raise SystemExit("No dev cases")
profile = args.profile.read_text().strip()
if not profile:
    raise SystemExit("Empty profile")


def replay(trial):
    env = dict(os.environ, XDG_CONFIG_HOME="/nonexistent")
    key = "KNOWBLAZER_RECALL_TRIAL_JSON"
    env.pop(key, None)
    if trial:
        env[key] = profile
    start = time.monotonic()
    proc = subprocess.run([args.binary.resolve(), "mcp", "--repo", args.repo.resolve(),
                           "--tools", "knowblazer_context"], cwd="/", env=env,
                          input="\n".join(requests) + "\n", capture_output=True,
                          text=True, timeout=180)
    elapsed = round((time.monotonic() - start) * 1000)
    output = []
    for i, line in enumerate(proc.stdout.splitlines()):
        msg = json.loads(line)
        if msg.get("id") != i or not isinstance(msg.get("result"), str):
            raise SystemExit("Unexpected MCP response")
        output.append(re.sub(r"^Generated at: [^\n]+$", "", msg["result"],
                             count=1, flags=re.M))
    logs = proc.stderr.splitlines()
    if proc.returncode or len(output) != len(requests) or len(logs) != (len(output) if trial else 0):
        raise SystemExit("Replay failed or unexpected log count")
    stats = dict(batch_ms=elapsed, pack_bytes=sum(len(x.encode()) for x in output))
    if trial:
        measurements = []
        for line in logs:
            match = re.fullmatch(r"recall_trial algorithm=\S+ selected=(\d+) corrected=(\d+) clipped=(true|false) elapsed_us=(\d+)", line)
            if not match:
                raise SystemExit("Unexpected telemetry")
            measurements.append(match.groups())
        times = sorted(int(x[3]) for x in measurements)
        stats.update(empty=sum(x[0] == "0" for x in measurements),
                     corrected=sum(int(x[1]) for x in measurements),
                     clipped=sum(x[2] == "true" for x in measurements),
                     p95_us=times[math.ceil(.95 * len(times)) - 1])
    return output, stats


original, base = replay(False)
candidate, trial = replay(True)
restored, rollback = replay(False)
if restored != original:
    raise SystemExit("Rollback mismatch")
print(json.dumps(dict(n=len(original), changed=sum(a != b for a, b in zip(original, candidate)),
                      baseline=base, trial=trial, rollback=rollback, restored=True)))
