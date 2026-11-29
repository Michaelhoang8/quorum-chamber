"""Independent standard-library replay of retained real-process observations."""

from __future__ import annotations

import argparse
from datetime import datetime
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
STAGES = (
    "initial_commit",
    "concurrent_requests",
    "lost_reply_resolved",
    "minority_isolated",
    "majority_progress",
    "partition_healed",
    "leader_process_killed",
    "leader_restarted",
    "leader_snapshot_compacted",
    "snapshot_installed",
    "all_processes_restarted",
)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def canonical_receipt(receipt):
    c, r = receipt["command"], receipt["result"]
    ordered = {
        "command": {
            k: c[k] for k in ("session", "id", "op", "key", "expected", "value")
        },
        "result": {k: r[k] for k in ("code", "value", "version", "index", "duplicate")},
        "term": receipt["term"],
        "previous": receipt["previous"],
        "hash": "",
    }
    # Go's encoding/json escapes HTML characters in string values.
    return (
        json.dumps(ordered, separators=(",", ":"), ensure_ascii=False)
        .replace("&", "\\u0026")
        .replace("<", "\\u003c")
        .replace(">", "\\u003e")
        .encode()
    )


def replay(state):
    require(state["format"] == "quorum-state-v1", "wrong state format")
    registers, identities = {}, {}
    previous = ""
    last_index = last_term = 0
    require(len(state["receipts"]) <= 2048, "receipt capacity exceeded")
    for receipt in state["receipts"]:
        c, result = receipt["command"], receipt["result"]
        identity = (c["session"], c["id"])
        require(identity not in identities, "duplicate logical request")
        require(
            last_index < result["index"] <= state["applied"],
            "receipt log order invalid",
        )
        require(
            last_term <= receipt["term"] and receipt["term"] > 0,
            "receipt term regressed",
        )
        require(receipt["previous"] == previous, "chain predecessor mismatch")
        expected_hash = hashlib.sha256(canonical_receipt(receipt)).hexdigest()
        require(receipt["hash"] == expected_hash, "receipt hash mismatch")
        old = registers.get(c["key"], {"value": "", "version": 0})
        expected = {"code": "read", **old, "index": result["index"], "duplicate": False}
        if c["op"] == "cas":
            if c["expected"] != old["version"]:
                expected["code"] = "conflict"
            elif c["key"] not in registers and len(registers) >= 128:
                expected["code"] = "register_capacity"
            else:
                registers[c["key"]] = {
                    "value": c["value"],
                    "version": old["version"] + 1,
                }
                expected.update(code="written", **registers[c["key"]])
        else:
            require(
                c["op"] == "read" and c["expected"] == 0 and c["value"] == "",
                "unsupported command",
            )
        require(
            result == expected,
            "stored result does not follow sequential CAS/read semantics",
        )
        identities[identity] = receipt
        previous, last_index, last_term = (
            expected_hash,
            result["index"],
            receipt["term"],
        )
    require(registers == state["registers"], "register projection differs from replay")
    return identities


def verify(report, check_sources=True):
    require(report["format"] == "quorum-failure-study-v1", "wrong study format")
    require(
        [s["name"] for s in report["stages"]] == list(STAGES),
        "missing or reordered failure stage",
    )
    require(len(report["checks"]) == 10, "incomplete check inventory")
    if check_sources:
        files = [
            *ROOT.glob("cmd/**/*.go"),
            *ROOT.glob("internal/**/*.go"),
            ROOT / "go.mod",
            ROOT / "go.sum",
        ]
        actual = {
            str(p.relative_to(ROOT)).replace("\\", "/"): hashlib.sha256(
                p.read_bytes()
            ).hexdigest()
            for p in sorted(files)
        }
        require(report["source_hashes"] == actual, "source inventory mismatch")
    final = report["final"]
    require(
        [n["id"] for n in final["nodes"]] == ["n1", "n2", "n3"],
        "wrong replica inventory",
    )
    require(all(n["running"] for n in final["nodes"]), "final replica is not running")
    states = [n["view"]["state"] for n in final["nodes"]]
    for state in states:
        replay(state)
        require(
            state["receipts"] == states[0]["receipts"]
            and state["registers"] == states[0]["registers"],
            "replica logical states differ",
        )
    identities = replay(states[0])
    require(len(identities) == 99, "prescribed study must retain 99 unique receipts")

    def prescribed(identifier, expected=0, value="", key="release", op="cas"):
        return {
            "session": "failure-study",
            "id": identifier,
            "op": op,
            "key": key,
            "expected": expected,
            "value": value,
        }

    commands = [
        prescribed("initial", 0, "v1"),
        *[prescribed(f"race-{i}", 1, f"candidate-{i}") for i in range(12)],
        prescribed("concurrent-replay", op="read"),
        prescribed("lost-reply", 2, "v3"),
        prescribed("majority-write", 3, "majority-v4"),
        prescribed("post-kill", 4, "replacement-v5"),
        *[
            prescribed(f"snapshot-{i:03}", i, f"revision-{i + 1}", "checkpoint")
            for i in range(80)
        ],
        prescribed("before-restart-read", op="read"),
        prescribed("after-restart-read", op="read"),
    ]
    require(
        {(c["session"], c["id"]): c for c in commands}
        == {identity: receipt["command"] for identity, receipt in identities.items()},
        "prescribed command inventory differs",
    )
    require(
        states[0]["registers"]["release"] == {"value": "replacement-v5", "version": 5},
        "release final value/version mismatch",
    )
    require(
        states[0]["registers"]["checkpoint"] == {"value": "revision-80", "version": 80},
        "snapshot workload incomplete",
    )
    for i in range(80):
        require(
            identities[("failure-study", f"snapshot-{i:03}")]["result"]["version"]
            == i + 1,
            "snapshot sequence differs",
        )
    require(
        ("failure-study", "minority-attempt") not in identities,
        "minority proposal applied",
    )

    observed = []
    unknown = []
    history = final["history"]
    require(
        [h["sequence"] for h in history] == list(range(1, len(history) + 1)),
        "history sequence missing",
    )
    for attempt in history:
        require(
            attempt["outcome"] != "pending" and attempt["finished"],
            "unfinished retained attempt",
        )
        if attempt["kind"] != "command":
            continue
        command = attempt["command"]
        identity = (command["session"], command["id"])
        bound = identities.get(identity)
        if attempt["outcome"] == "unknown":
            unknown.append(attempt)
            # Unknown transport result is deliberately allowed to have an effect.
            continue
        if attempt["outcome"] == "rejected":
            continue
        require(
            attempt["outcome"] == "committed" and attempt["http_status"] == 200,
            "invalid success classification",
        )
        result = attempt["reply"]["result"]
        require(bound is not None, "successful result missing from recovered state")
        if result["code"] == "id_conflict":
            require(bound["command"] != command, "false request identity conflict")
            continue
        require(bound["command"] == command, "receipt not bound to accepted command")
        require(
            {**result, "duplicate": False} == bound["result"],
            "response differs from immutable receipt",
        )
        if not result["duplicate"]:
            observed.append((attempt, result["index"]))
    for a, index_a in observed:
        for b, index_b in observed:
            if datetime.fromisoformat(a["finished"]) < datetime.fromisoformat(
                b["started"]
            ):
                require(
                    index_a < index_b,
                    "completed-before-started operation order violated",
                )
    require(
        any(h["command"]["id"] == "lost-reply" for h in unknown),
        "actual lost reply not retained as unknown",
    )

    stages = {s["name"]: s for s in report["stages"]}
    for stage in report["stages"]:
        require(
            stage["observation"]["cluster"] == final["cluster"],
            "stage belongs to a different cluster",
        )
        for node in stage["observation"]["nodes"]:
            if node["running"]:
                replay(node["view"]["state"])
    isolated = stages["minority_isolated"]
    old = isolated["facts"]["old_leader"]
    require(
        sum(
            link["blocked"]
            for link in isolated["observation"]["links"]
            if old in (link["from"], link["to"])
        )
        == 4,
        "minority isolation did not cut all directed links",
    )
    require(
        all(
            not link["blocked"]
            for link in stages["partition_healed"]["observation"]["links"]
        ),
        "partition was not healed",
    )
    killed = stages["leader_process_killed"]
    require(
        not next(
            n
            for n in killed["observation"]["nodes"]
            if n["id"] == killed["facts"]["killed"]
        )["running"],
        "leader process was not killed",
    )
    compacted = stages["leader_snapshot_compacted"]
    lagger = compacted["facts"]["lagger"]
    old_log = compacted["facts"]["lagger_previous_last_log"]
    require(
        any(
            n.get("view", {}).get("first_log", 0) > old_log
            for n in compacted["observation"]["nodes"]
        ),
        "leader log was not compacted beyond follower",
    )
    installed = next(
        n
        for n in stages["snapshot_installed"]["observation"]["nodes"]
        if n["id"] == lagger
    )
    require(
        any(s["index"] > old_log for s in installed["view"]["snapshots"]),
        "follower snapshot installation not evidenced",
    )
    pids = stages["all_processes_restarted"]["facts"]["previous_pids"]
    require(
        all(n["view"]["pid"] != pids[n["id"]] for n in final["nodes"]),
        "a final node did not restart",
    )
    require(
        sum(link["bytes"] for link in final["links"]) > 0,
        "no actual TCP traffic counted",
    )
    return {
        "verdict": "passed",
        "replicas": 3,
        "logical_receipts": 99,
        "attempts": len(history),
        "stages": len(STAGES),
        "unknown_outcomes": len(unknown),
        "ordinary_successful_operations": len(observed),
        "real_time_order_pairs": sum(
            datetime.fromisoformat(a["finished"]) < datetime.fromisoformat(b["started"])
            for a, _ in observed
            for b, _ in observed
        ),
        "scope": "Independent Python sequential replay, exact receipt/hash/projection checks, completed-before-started constraints and explicit recorded failure predicates. Not a general linearizability model checker or formal consensus proof.",
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--report", type=Path, default=ROOT / "docs/validation/failure-study.json"
    )
    parser.add_argument(
        "--output", type=Path, default=ROOT / "docs/validation/independent-oracle.json"
    )
    args = parser.parse_args()
    result = verify(json.loads(args.report.read_text(encoding="utf-8")))
    result["report_sha256"] = hashlib.sha256(args.report.read_bytes()).hexdigest()
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(
        json.dumps(result, indent=2) + "\n", encoding="utf-8", newline="\n"
    )
    print(json.dumps(result))


if __name__ == "__main__":
    main()
