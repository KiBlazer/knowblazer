"""Compare off, B28 and candidate JSON for one 24-case independent gate suite."""
import argparse
import json
from pathlib import Path

parser = argparse.ArgumentParser(description=__doc__)
for arg in ("off", "b28", "candidate"):
    parser.add_argument(arg, type=Path)
args = parser.parse_args()


def require(valid, message):
    if not valid:
        parser.error(message)


off, base, candidate = (json.loads(path.read_text()) for path in vars(args).values())
for field in ("Snapshot", "Cases", "Schema", "Scoring", "AsOf", "Split", "TopK",
              "MinScore", "PackBytes", "SectionBytes", "Redaction"):
    require(off[field] == base[field] == candidate[field], "mismatch in " + field)
require(len({r["Algorithm"] for r in (off, base, candidate)}) == 3, "expected distinct policies")
require("-off-" in off["Algorithm"] and
        off["Algorithm"].replace("-off-", "-F1-B28-v1-") == base["Algorithm"] and
        candidate["Algorithm"].startswith(base["Algorithm"].split("-F1-B28-")[0] + "-"),
        "check policy order and matching configuration")
require(all(len(r["Rows"]) == 24 for r in (off, base, candidate)), "expected 24 cases")
require(len({r["ID"] for r in off["Rows"]}) == 24, "duplicate IDs")
section = "-section-" in candidate["Algorithm"]
if section:
    require(any(off["Algorithm"].replace("-off-", f"-section-{mode}-v1-") == candidate["Algorithm"]
                for mode in ("strict", "hybrid", "guarded")), "mismatched section policy")
demotions = evidence_losses = new_clips = removed = 0
hits = kept = rejected = negatives = losses = false_accepts = exposures = 0
for o, b, c in zip(off["Rows"], base["Rows"], candidate["Rows"]):
    for key in ("ID", "Answered", "Scenario", "Split"):
        require(o[key] == b[key] == c[key], "case mismatch")
    require(o["Split"] == "holdout", "expected holdout cases")
    if section:
        old, new = o["Ranked"] or [], c["Ranked"] or []
        require([ref for ref in old if ref in new] == new and c["Candidates"] == o["Candidates"],
                "candidate changed rank order, scores or membership")
        require((c["Display"] or []) == new[::2] + new[1::2][::-1], "bad delivery order")
        require(c["Rejected"] == (not new) and 0 <= c["Rank"] <= len(new), "invalid result")
        if not o["Rank"]:
            require(not c["Rank"], "filter invented a hit")
        else:
            original = old[o["Rank"] - 1]
            if original in new:
                require(c["Rank"] == new.index(original) + 1, "incorrect retained rank")
        removed += len(old) - len(new)
        demotions += bool(b["Rank"] and c["Rank"] > b["Rank"])
        evidence_losses += b["Retained"] and not c["Retained"]
        new_clips += c["PackClipped"] and not o["PackClipped"]
    for row in ((b,) if section else (b, c)):
        require(row == o or (row["Rejected"] and not row["Ranked"] and not row["Rank"]),
                "changed ranking or delivery on a retained case")
    hits += bool(o["Rank"])
    kept += bool(c["Rank"])
    losses += bool(b["Rank"] and not c["Rank"])
    exposures += c["Exposed"] and not b["Exposed"]
    if not c["Answered"]:
        negatives += 1
        rejected += c["Rejected"]
        false_accepts += b["Rejected"] and not c["Rejected"]
require(negatives == 8 and hits > 0, "invalid denominator")
passed = kept * 5 >= hits * 4 and rejected >= 6 and losses == 0
if section:
    passed = passed and not (demotions or evidence_losses or new_clips)
print(json.dumps(dict(passed=passed, removed_sections=removed, demotions=demotions,
                      evidence_losses=evidence_losses, new_clips=new_clips, ungated_hits=hits, retained_hits=kept,
                      rejected=rejected, original_hits_lost=losses,
                      new_false_accepts=false_accepts, new_exposures=exposures)))
raise SystemExit(0 if passed else 1)
