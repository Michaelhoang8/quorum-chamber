"""Verify the exact native browser download and its prescribed review receipts."""

import hashlib
import json
from pathlib import Path

from verify import replay, require

ROOT = Path(__file__).resolve().parents[1]
DOWNLOAD_SHA256 = "52f6cde906db257f950a2a22b430dba90e73200ee78ac4c5bb3ad4d410f6cedb"


def main():
    path = ROOT / "docs/validation/browser-study.json"
    fingerprint = hashlib.sha256(path.read_bytes()).hexdigest()
    require(
        fingerprint == DOWNLOAD_SHA256,
        "bytes differ from the actual root browser download",
    )
    export = json.loads(path.read_text(encoding="utf-8"))
    require(export["format"] == "quorum-observation-v1", "unexpected export format")
    require(
        [n["id"] for n in export["nodes"]] == ["n1", "n2", "n3"],
        "replica inventory differs",
    )
    require(all(n["running"] for n in export["nodes"]), "replica unavailable")
    states = [n["view"]["state"] for n in export["nodes"]]
    identities = replay(states[0])
    for state in states[1:]:
        replay(state)
        require(
            state["receipts"] == states[0]["receipts"]
            and state["registers"] == states[0]["registers"],
            "replica logical states differ",
        )
    require(
        len(identities) == 16 and len(export["history"]) == 24,
        "browser workload inventory differs",
    )
    require(
        all(not link["blocked"] for link in export["links"]),
        "final transport not healed",
    )
    session = "browser-cf25ed1c-04f4-42dc-83d3-df824ebf3dad"
    lost = identities[(session, "lost-reply-1")]
    read = identities[(session, "read-after-heal-1")]
    release = identities[("browser-review", "release-1")]
    require(
        lost["result"]
        == {
            "code": "written",
            "value": "one committed value",
            "version": 1,
            "index": 19,
            "duplicate": False,
        },
        "lost-reply receipt differs",
    )
    require(
        read["result"]
        == {
            "code": "read",
            "value": "one committed value",
            "version": 1,
            "index": 21,
            "duplicate": False,
        },
        "logged read differs",
    )
    require(
        release["result"]["value"] == "browser-reviewed-release"
        and release["result"]["version"] == 5
        and release["result"]["index"] == 18,
        "majority write differs",
    )
    for attempt in export["history"]:
        if attempt["kind"] != "command" or attempt["outcome"] != "committed":
            continue
        command = attempt["command"]
        receipt = identities[(command["session"], command["id"])]
        require(receipt["command"] == command, "response command not bound to receipt")
        require(
            {**attempt["reply"]["result"], "duplicate": False} == receipt["result"],
            "successful response differs from recovered receipt",
        )
    history = {h["sequence"]: h for h in export["history"]}
    require(
        history[17]["outcome"] == "rejected" and history[17]["node"] == "n1",
        "minority rejection missing",
    )
    require(
        history[18]["command"] == history[17]["command"]
        and history[18]["node"] == "n3",
        "exact command not retargeted to majority",
    )
    require(
        history[19]["outcome"] == "unknown"
        and history[20]["reply"]["result"]["duplicate"],
        "unknown-to-exact-retry sequence missing",
    )
    require(
        [history[i]["action"] for i in (15, 16, 21, 22, 23)]
        == ["snapshot", "isolate", "heal", "kill", "start"],
        "browser fault actions differ",
    )
    n1 = export["nodes"][0]["view"]
    require(
        n1["pid"] == 23784 and n1["stats"]["applied_index"] == "21",
        "restarted follower observation differs",
    )
    result = {
        "passed": True,
        "download_sha256": fingerprint,
        "logical_receipts": 16,
        "attempts": 24,
        "replicas_replayed": 3,
        "majority_write_index": 18,
        "lost_reply_original_index": 19,
        "logged_read_index": 21,
        "node_1_restarted_pid": n1["pid"],
        "all_six_routes_open": True,
        "method": "Python standard-library sequential receipt replay, exact hash/projection reconciliation, successful response binding and prescribed browser workflow checks. No Go implementation imported; no live mutation or new browser download.",
        "verifier_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
    }
    (ROOT / "docs/validation/browser-oracle.json").write_text(
        json.dumps(result, indent=2) + "\n", encoding="utf-8", newline="\n"
    )
    print(json.dumps(result))


if __name__ == "__main__":
    main()
