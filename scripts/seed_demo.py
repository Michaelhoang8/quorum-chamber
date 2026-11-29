"""Send labeled fictional configuration commands through an already running lab."""

import argparse
import concurrent.futures

from validate import command, request, wait_for


def seed(url):
    def status():
        return request(url, "/api/status")[1]

    if status()["history"]:
        raise ValueError(
            "Choose an empty workspace; this seeder does not reset a running lab"
        )

    def leader():
        return wait_for(
            lambda: next(
                (
                    n["id"]
                    for n in status()["nodes"]
                    if n.get("view", {}).get("role") == "Leader"
                ),
                None,
            ),
            "leader",
        )

    def submit(identifier, expected=0, value="", key="release", op="cas", drop=False):
        body = {
            "node": leader(),
            "command": {
                **command(identifier, expected, value, key, op),
                "session": "fictional-demo",
            },
            "drop_reply": drop,
        }
        code, answer = request(url, "/api/command", body)
        assert code == 200
        return answer

    submit("release-1", 0, "2026.11-a")
    submit("routing-1", 0, "balanced", "routing.policy")
    submit("retry-1", 0, "3", "retry.limit")
    submit("release-2", 1, "2026.11-b")
    submit("stale-editor", 0, "outdated-release")
    submit("inspect-release", op="read")
    lost = submit("reply-lost", 2, "2026.11-c", drop=True)
    assert lost["outcome"] == "unknown"
    assert submit("reply-lost", 2, "2026.11-c")["reply"]["result"]["duplicate"]
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        results = list(
            pool.map(lambda i: submit(f"editor-{i}", 3, f"2026.11-d{i}"), range(4))
        )
    assert sum(r["reply"]["result"]["code"] == "written" for r in results) == 1
    submit("retry-2", 1, "5", "retry.limit")
    submit("inspect-final", op="read")
    print(
        "Seeded 13 logical fictional receipts, including one lost reply and concurrent CAS conflicts."
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", default="http://127.0.0.1:8905")
    seed(parser.parse_args().url)
