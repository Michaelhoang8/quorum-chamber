"""The dinner page's rules, written a second time in Python and compared state for state."""

import itertools
import json
import shutil
import subprocess
import unittest
from pathlib import Path

from dinner.build import page

ROOT = Path(__file__).resolve().parents[1]
WANTS = {1: "pizza", 2: "tacos", 3: "pizza"}
ROUNDS = (1, 2, 3)


def evenings():
    """Yield every reachable evening as (notebooks, asked, replies, told, wrote)."""
    first = (((0, 0, None),) * 3, frozenset(), frozenset(), frozenset(), frozenset())
    seen, queue = {first}, [first]
    while queue:
        books, asked, replies, told, wrote = state = queue.pop()
        yield state
        after = []
        for r in ROUNDS:
            if r not in asked:
                after.append((books, asked | {r}, replies, told, wrote))
            answered = {f: (at, dish) for f, q, at, dish in replies if q == r}
            for f, (promised, at, dish) in enumerate(books):
                if r in asked and f not in answered and r > promised:
                    book = books[:f] + ((r, at, dish),) + books[f + 1 :]
                    after.append((book, asked, replies | {(f, r, at, dish)}, told, wrote))
                for q, plan in told:
                    if q == r and r >= promised and (f, r) not in wrote:
                        book = books[:f] + ((r, r, plan),) + books[f + 1 :]
                        after.append((book, asked, replies, told, wrote | {(f, r)}))
            if not any(q == r for q, _ in told):
                for pair in itertools.combinations(sorted(answered), 2):
                    latest = max((answered[f] for f in pair), key=lambda had: had[0])
                    plan = latest[1] or WANTS[r]
                    after.append((books, asked, replies, told | {(r, plan)}, wrote))
        for state in after:
            if state not in seen:
                seen.add(state)
                queue.append(state)


class DinnerTests(unittest.TestCase):
    @unittest.skipUnless(shutil.which("node"), "needs Node")
    def test_same_evenings_and_never_two_dinners(self):
        count = 0
        for _, _, _, told, wrote in evenings():
            count += 1
            settled = {plan for r, plan in told if sum(q == r for _, q in wrote) >= 2}
            self.assertLessEqual(len(settled), 1)
        code = "import { run } from './dinner/model.js'; const r = run(new Set()); console.log(JSON.stringify([r.torn, r.seen]))"
        out = subprocess.run(["node", "--input-type=module", "-e", code], cwd=ROOT, capture_output=True, text=True, check=True)
        self.assertEqual(json.loads(out.stdout), [False, count])
        self.assertEqual(count, 74681)

    def test_page_is_current(self):
        self.assertEqual((ROOT / "dinner/index.html").read_text(encoding="utf-8"), page())


if __name__ == "__main__":
    unittest.main()
