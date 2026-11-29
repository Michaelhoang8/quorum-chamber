import copy
import json
from pathlib import Path
import unittest

from scripts.verify import verify

ROOT = Path(__file__).resolve().parents[1]


class IndependentOracleTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.report = json.loads(
            (ROOT / "docs/validation/failure-study.json").read_text(encoding="utf-8")
        )

    def test_actual_retained_study(self):
        self.assertEqual(verify(self.report)["logical_receipts"], 99)

    def reject(self, mutation):
        report = copy.deepcopy(self.report)
        mutation(report)
        with self.assertRaises((ValueError, KeyError, IndexError)):
            verify(report)

    def test_missing_stage(self):
        self.reject(lambda r: r["stages"].pop())

    def test_missing_source_inventory(self):
        self.reject(lambda r: r.update(source_hashes={}))

    def test_forged_register(self):
        self.reject(
            lambda r: r["final"]["nodes"][0]["view"]["state"]["registers"][
                "release"
            ].update(value="forged")
        )

    def test_omitted_receipt(self):
        self.reject(lambda r: r["final"]["nodes"][0]["view"]["state"]["receipts"].pop())

    def test_false_duplicate_response(self):
        self.reject(
            lambda r: next(
                h
                for h in r["final"]["history"]
                if h.get("reply", {}).get("result", {}).get("duplicate")
            )["reply"]["result"].update(version=999)
        )

    def test_lost_reply_mislabeled_as_rejection(self):
        self.reject(
            lambda r: next(
                h
                for h in r["final"]["history"]
                if h["outcome"] == "unknown" and h["command"]["id"] == "lost-reply"
            ).update(outcome="rejected")
        )

    def test_snapshot_install_omitted(self):
        def mutate(report):
            stage = next(
                s for s in report["stages"] if s["name"] == "snapshot_installed"
            )
            next(
                n
                for n in stage["observation"]["nodes"]
                if n["id"] == stage["facts"]["lagger"]
            )["view"]["snapshots"] = []

        self.reject(mutate)

    def test_fake_partition(self):
        def mutate(report):
            stage = next(
                s for s in report["stages"] if s["name"] == "minority_isolated"
            )
            for link in stage["observation"]["links"]:
                link["blocked"] = False

        self.reject(mutate)

    def test_unchanged_pid_on_restart(self):
        self.reject(
            lambda r: r["final"]["nodes"][0]["view"].update(
                pid=r["stages"][-1]["facts"]["previous_pids"]["n1"]
            )
        )


if __name__ == "__main__":
    unittest.main()
