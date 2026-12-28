"""Run isolated Pi sessions only on byte-for-byte reviewed synthetic packets."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile

PUBLIC = {
    "factconfirm": "94dad1cdb560e472eba0167e73cc4b9a43170a3385e4f1b438e8965852de7e4c",
    "sectionholdout": "a39c7958d254da6577da898122ea419d8236f383f9555c86a4d057b8b7e34d31",
    "factholdout": "9ce1e2bb7955f0710ca5ad1c52a411d30c313af69cf9a8526db3fc686db48a89",
}
PROMPTS = Path(__file__).resolve().parents[1] / "docs/fact-check"


def replay(directory, suite, send=False):
    raw = (directory / (suite + ".packets")).read_bytes()
    if hashlib.sha256(raw).hexdigest() != PUBLIC[suite]:
        raise SystemExit("Refusing unrecognized packets. No model calls made.")
    packets = json.loads(raw)
    prompts = {k: (PROMPTS / (k + ".txt")).read_text() for k in ("control", "verify")}
    jobs = [(i, mode) for i in range(len(packets)) for mode in prompts]
    random.Random(17).shuffle(jobs)
    if not send:
        print(f"Verified {len(packets)} synthetic packets. No model calls made.")
        return
    if list(directory.glob(f"{suite}-*-*.txt")):
        raise SystemExit("Use a fresh output directory for each run.")

    def run(job):
        i, mode = job
        cmd = ["pi", "--provider", "minimax-cn", "--model", "DeepSeek-Flash",
               "--thinking", "high", "--no-session", "-ne", "--no-mcp", "-ns", "-nc",
               "--no-tools", "--system-prompt", prompts[mode], "-p"]
        with tempfile.TemporaryDirectory() as cwd:
            response = subprocess.run(cmd, cwd=cwd, text=True, timeout=180, check=True,
                                      input=json.dumps(packets[i], ensure_ascii=False),
                                      capture_output=True)
        with (directory / f"{suite}-{i}-{mode}.txt").open("x") as output:
            output.write(response.stdout.strip())

    with ThreadPoolExecutor(max_workers=4) as workers:
        list(workers.map(run, jobs))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("suite", choices=PUBLIC)
    parser.add_argument("--send-to-pi", action="store_true",
                        help="Send 48 synthetic requests through the configured MiniMax-CN provider.")
    args = parser.parse_args()
    replay(args.directory, args.suite, args.send_to_pi)
