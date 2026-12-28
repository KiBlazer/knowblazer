"""Offline scoring for trusted synthetic fact packets and raw per-case replies."""
import argparse
from collections import Counter
import json
from pathlib import Path


def unique(items):
    obj = dict(items)
    if len(items) != len(obj):
        raise ValueError("duplicate key")
    return obj


def score(case, packet, refs, values, raw):
    if (case["query"], case["project"]) != (packet["query"], packet["project"]):
        raise ValueError("packet and label mismatch")
    sources = {s["id"]: s["text"] for s in packet["sources"]}
    if len(sources) != len(packet["sources"]) or not sources.keys() <= refs.keys():
        raise ValueError("invalid source IDs")
    good = {a["ref"] for a in case["accept"]}
    if bool(good) != bool(values):
        raise ValueError("missing or unexpected value key")
    visible = any(refs[k] in good and any(v in text for v in values)
                  for k, text in sources.items())
    stats = Counter(visible=int(visible), answerable=int(bool(good)), total=1)
    try:
        reply = json.loads(raw, object_pairs_hook=unique)
        if not isinstance(reply, dict) or reply.keys() != {"source", "value"}:
            raise ValueError()
        src, value = reply["source"], reply["value"]
        if type(src) != str or type(value) != str or bool(src) != bool(value):
            raise ValueError()
    except ValueError:
        return "invalid", stats
    if not src:
        return ("miss" if visible else "retrieval_miss" if good else "rejected"), stats
    if src not in sources or not value.strip() or value not in sources[src]:
        return "ungrounded", stats
    if refs[src] in case["forbid"]:
        return "forbidden", stats
    if not good:
        return "false_accept", stats
    if refs[src] not in good:
        return "wrong_source", stats
    return ("correct" if value in values else "value_mismatch"), stats


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("suite", choices=["sectionholdout", "factholdout", "factconfirm"])
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1] / "internal/eval/testdata" / args.suite
    cases = [json.loads(line) for line in (root / "cases.jsonl").read_text().splitlines()]
    values = json.loads((root / "values.json").read_text())
    prefix = args.directory / args.suite
    packets = json.loads(prefix.with_suffix(".packets").read_text())
    manifest = json.loads(prefix.with_suffix(".manifest").read_text())
    refs = {s["ID"]: s["Ref"] for s in manifest}
    if len(cases) != 24 or len(manifest) != len(refs):
        raise ValueError("unexpected case count or duplicate source")
    result = {}
    for mode in ("control", "verify"):
        totals = Counter()
        rows = {}
        for i, (case, packet) in enumerate(zip(cases, packets, strict=True)):
            raw = (args.directory / f"{args.suite}-{i}-{mode}.txt").read_text()
            outcome, stats = score(case, packet, refs, values.get(case["id"], []), raw)
            rows[case["id"]] = outcome
            totals.update(stats)
            totals[outcome] += 1
        result[mode] = dict(totals=totals, rows=rows)
    c, v = result["control"]["rows"], result["verify"]["rows"]
    result["lost"] = [k for k in c if c[k] == "correct" and v[k] != "correct"]
    t = result["verify"]["totals"]
    result["passed"] = (t["answerable"] == 16 and t["visible"] > 0 and
                        t["correct"] * 10 >= t["visible"] * 9 and t["rejected"] == 8 and
                        not (t["invalid"] or t["forbidden"] or t["ungrounded"] or result["lost"]))
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
