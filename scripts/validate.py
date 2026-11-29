"""Actual loopback process/TCP fault experiments. No simulated transport."""

from __future__ import annotations

import argparse
import concurrent.futures
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[1]


def request(url, route, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(
        url + route, data=data, headers={"Content-Type": "application/json"}
    )
    try:
        with urllib.request.urlopen(req, timeout=9) as response:
            return response.status, json.load(response)
    except urllib.error.HTTPError as error:
        return error.code, json.load(error)


def wait_for(fn, description, timeout=15):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        try:
            last = fn()
            if last:
                return last
        except (OSError, ValueError) as error:
            last = repr(error)
        time.sleep(0.08)
    raise AssertionError(f"Timed out: {description}; last={str(last)[:500]}")


class Lab:
    def __init__(self, binary, workspace):
        self.binary = binary
        self.workspace = workspace
        self.process = None
        self.url = None

    def start(self):
        self.process = subprocess.Popen(
            [
                str(self.binary),
                "serve",
                "--workspace",
                str(self.workspace),
                "--port",
                "0",
            ],
            cwd=ROOT,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )
        self.url = self.process.stdout.readline().strip()
        if not self.url.startswith("http://127.0.0.1:"):
            raise AssertionError(
                f"Controller failed: {self.url} {self.process.stderr.read(1000)}"
            )
        return self

    def status(self):
        code, data = request(self.url, "/api/status")
        assert code == 200
        return data

    def leader(self, exclude=()):
        def observe():
            leaders = [
                n["id"]
                for n in self.status()["nodes"]
                if n["id"] not in exclude and n.get("view", {}).get("role") == "Leader"
            ]
            return leaders[0] if len(leaders) == 1 else None

        return wait_for(observe, "one available leader")

    def submit(self, command, node=None, drop=False):
        status, result = request(
            self.url,
            "/api/command",
            {"node": node or self.leader(), "command": command, "drop_reply": drop},
        )
        assert status == 200, result
        return result

    def control(self, action, node, **kwargs):
        code, body = request(
            self.url,
            "/api/control",
            {"action": action, "node": node, "peer": "", "blocked": False, **kwargs},
        )
        assert code == 200, body
        return body

    def converge(self, count=None):
        def check():
            data = self.status()
            if not all(n.get("running") for n in data["nodes"]):
                return None
            states = [n["view"]["state"] for n in data["nodes"]]
            if not all(
                s["receipts"] == states[0]["receipts"]
                and s["registers"] == states[0]["registers"]
                for s in states
            ):
                return None
            if count is not None and len(states[0]["receipts"]) < count:
                return None
            return data

        return wait_for(check, "all three replicas converge", 25)

    def kill_controller(self):
        config = json.loads(
            (self.workspace / "cluster.json").read_text(encoding="utf-8")
        )
        if self.process is not None and self.process.poll() is None:
            self.process.kill()
            self.process.wait(timeout=5)

        def ports_closed():
            for member in config["members"]:
                for field in ("http", "raft"):
                    host, port = member[field].split(":")
                    with socket.socket() as connection:
                        connection.settimeout(0.15)
                        if connection.connect_ex((host, int(port))) == 0:
                            return False
            return True

        wait_for(ports_closed, "owned children exit after parent pipe EOF", 10)

    def close(self):
        if self.process is not None:
            self.kill_controller()


def command(identifier, expected=0, value="", key="release", op="cas"):
    return {
        "session": "failure-study",
        "id": identifier,
        "op": op,
        "key": key,
        "expected": expected,
        "value": value,
    }


def sources():
    paths = [
        *ROOT.glob("cmd/**/*.go"),
        *ROOT.glob("internal/**/*.go"),
        ROOT / "go.mod",
        ROOT / "go.sum",
    ]
    return {
        str(p.relative_to(ROOT)).replace("\\", "/"): hashlib.sha256(
            p.read_bytes()
        ).hexdigest()
        for p in sorted(paths)
    }


def run(binary, workspace):
    lab = Lab(binary, workspace)
    stages = []
    checks = []

    def stage(name, **facts):
        stages.append({"name": name, "facts": facts, "observation": lab.status()})

    try:
        lab.start()
        initial = lab.leader()
        first = command("initial", 0, "v1")
        assert lab.submit(first)["reply"]["result"]["code"] == "written"
        lab.converge(1)
        checks.append(
            "three independently running processes replicate an actual committed CAS"
        )
        stage("initial_commit", leader=initial)

        before_bad = len(lab.status()["history"])
        bad_requests = [
            b'{"node":"n1","node":"n2"}',
            b'{"node":"n1","command":null}',
            b'{"node":"n1","command":{}}',
            b"{} {}",
            b"[]",
        ]
        for body in bad_requests:
            req = urllib.request.Request(
                lab.url + "/api/command",
                data=body,
                headers={"Content-Type": "application/json"},
            )
            try:
                urllib.request.urlopen(req, timeout=5)
                raise AssertionError("Malformed HTTP command was accepted")
            except urllib.error.HTTPError as error:
                assert error.code == 400
        for headers in ({"Origin": "https://other.invalid"}, {"Host": "other.invalid"}):
            req = urllib.request.Request(lab.url + "/api/status", headers=headers)
            try:
                urllib.request.urlopen(req, timeout=5)
                raise AssertionError("Cross-origin/non-loopback Host accepted")
            except urllib.error.HTTPError as error:
                assert error.code == 403
        assert len(lab.status()["history"]) == before_bad
        checks.append(
            "actual HTTP rejects malformed/duplicate/null commands and wrong Host/Origin before creating audit attempts"
        )

        leader = lab.leader()
        with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
            results = list(
                pool.map(
                    lambda i: lab.submit(
                        command(f"race-{i}", 1, f"candidate-{i}"), leader
                    ),
                    range(12),
                )
            )
        assert sum(r["reply"]["result"]["code"] == "written" for r in results) == 1
        assert sum(r["reply"]["result"]["code"] == "conflict" for r in results) == 11
        duplicate = command("concurrent-replay", op="read")
        with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
            replays = list(pool.map(lambda _: lab.submit(duplicate, leader), range(12)))
        assert len({r["reply"]["result"]["index"] for r in replays}) == 1
        assert sum(not r["reply"]["result"]["duplicate"] for r in replays) == 1
        checks += [
            "12 concurrent CAS operations produce one write and 11 conflicts",
            "12 concurrent exact retries share one immutable read receipt",
        ]
        lab.converge(14)
        stage("concurrent_requests")

        lost = command("lost-reply", 2, "v3")
        unknown = lab.submit(lost, drop=True)
        assert unknown["outcome"] == "unknown"
        replay = lab.submit(lost)
        assert (
            replay["outcome"] == "committed" and replay["reply"]["result"]["duplicate"]
        )
        collision = lab.submit({**lost, "value": "wrong"})
        assert collision["reply"]["result"]["code"] == "id_conflict"
        checks.append(
            "real connection closes after commit; exact retry resolves unknown without applying twice"
        )
        lab.converge(15)
        stage(
            "lost_reply_resolved",
            unknown_attempt=unknown["attempt"],
            replay_attempt=replay["attempt"],
        )

        old = lab.leader()
        lab.control("isolate", old)
        minority = lab.submit(command("minority-attempt", 3, "must-not-win"), old)
        assert minority["outcome"] in ("unknown", "rejected"), minority
        stage("minority_isolated", old_leader=old, attempt_outcome=minority["outcome"])
        new = lab.leader(exclude=(old,))
        elected = lab.submit(command("majority-write", 3, "majority-v4"), new)
        assert elected["reply"]["result"]["code"] == "written"
        stage("majority_progress", old_leader=old, new_leader=new)
        lab.control("heal", old)
        converged = lab.converge(16)
        assert all(
            n["view"]["state"]["registers"]["release"]["value"] == "majority-v4"
            for n in converged["nodes"]
        )
        assert not any(
            r["command"]["id"] == "minority-attempt"
            for r in converged["nodes"][0]["view"]["state"]["receipts"]
        )
        checks += [
            "isolated minority cannot commit while a majority elects and writes",
            "healed old leader converges without applying its minority proposal",
        ]
        stage("partition_healed")

        victim = lab.leader()
        before = lab.status()
        old_pid = next(n["view"]["pid"] for n in before["nodes"] if n["id"] == victim)
        lab.control("kill", victim)
        replacement = lab.leader(exclude=(victim,))
        assert (
            lab.submit(command("post-kill", 4, "replacement-v5"), replacement)["reply"][
                "result"
            ]["code"]
            == "written"
        )
        stage(
            "leader_process_killed",
            killed=victim,
            old_pid=old_pid,
            replacement=replacement,
        )
        lab.control("start", victim)
        state = lab.converge(17)
        assert (
            next(n["view"]["pid"] for n in state["nodes"] if n["id"] == victim)
            != old_pid
        )
        checks.append(
            "killed leader is replaced and the restarted process rejoins from its existing disk state"
        )
        stage("leader_restarted")

        current = lab.leader()
        lagger = next(n["id"] for n in state["nodes"] if n["id"] != current)
        old_log = next(
            n["view"]["last_log"] for n in state["nodes"] if n["id"] == lagger
        )
        lab.control("kill", lagger)
        for i in range(80):
            answer = lab.submit(
                command(f"snapshot-{i:03}", i, f"revision-{i + 1}", "checkpoint"),
                current,
            )
            assert answer["reply"]["result"]["code"] == "written"
        lab.control("snapshot", current)
        view = next(n["view"] for n in lab.status()["nodes"] if n["id"] == current)
        assert view["first_log"] > old_log
        stage(
            "leader_snapshot_compacted", lagger=lagger, lagger_previous_last_log=old_log
        )
        lab.control("start", lagger)
        caught = lab.converge(97)
        installed = next(n["view"] for n in caught["nodes"] if n["id"] == lagger)
        assert any(s["index"] > old_log for s in installed["snapshots"]), installed[
            "snapshots"
        ]
        checks.append(
            "lagging follower installs a real transferred snapshot after leader log compaction"
        )
        stage("snapshot_installed", lagger=lagger)

        read = lab.submit(command("before-restart-read", op="read"))
        assert read["reply"]["result"]["value"] == "replacement-v5"
        before = lab.converge(98)
        old_pids = {n["id"]: n["view"]["pid"] for n in before["nodes"]}
        lab.kill_controller()
        lab.start()
        lab.leader()
        after = lab.converge(98)
        assert all(n["view"]["pid"] != old_pids[n["id"]] for n in after["nodes"])
        assert (
            after["nodes"][0]["view"]["state"]["receipts"]
            == before["nodes"][0]["view"]["state"]["receipts"]
        )
        final_retry = lab.submit(lost)
        assert (
            final_retry["reply"]["result"]["duplicate"]
            and final_retry["reply"]["result"]["version"] == 3
        )
        assert (
            lab.submit(command("after-restart-read", op="read"))["reply"]["result"][
                "version"
            ]
            == 5
        )
        checks.append(
            "controller termination closes owned children; all three cold process restarts preserve receipts and retry results"
        )
        lab.converge(99)
        stage("all_processes_restarted", previous_pids=old_pids)
        return {
            "format": "quorum-failure-study-v1",
            "captured_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            "source_hashes": sources(),
            "checks": checks,
            "stages": stages,
            "final": lab.status(),
            "limits": "Actual local TCP and process termination. Not multiple physical hosts, power loss, hostile peers, filesystem corruption, formal verification or performance qualification.",
        }
    finally:
        lab.close()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--binary",
        type=Path,
        default=ROOT / ".runtime" / ("chamber.exe" if os.name == "nt" else "chamber"),
    )
    parser.add_argument(
        "--output", type=Path, default=ROOT / "docs/validation/failure-study.json"
    )
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="quorum-evidence-") as workspace:
        report = run(args.binary.resolve(), Path(workspace))
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(
        json.dumps(report, indent=2) + "\n", encoding="utf-8", newline="\n"
    )
    print(
        f"PASS: {len(report['checks'])} actual process/transport checks; {len(report['stages'])} retained observations"
    )


if __name__ == "__main__":
    main()
