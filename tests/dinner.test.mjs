import assert from "node:assert/strict";
import test from "node:test";
import { RULES, moves, run, start, torn, decided } from "../dinner/model.js";

const LENGTH = { ask: 12, most: 8, promise: 12, notebook: 13, rounds: 9 };

test("with every rule kept, no evening ends with two dinners", () => {
  const all = run(new Set());
  assert.equal(all.torn, false);
  assert.equal(all.longest, 24);
});

for (const rule of Object.keys(RULES))
  test(`breaking “${RULES[rule]}” gives a real evening with two dinners`, () => {
    const broken = new Set([rule]),
      found = run(broken);
    assert.equal(found.torn, true);
    assert.equal(found.path.length, LENGTH[rule]);
    // Walk it again one move at a time: every move has to be allowed, and only the last one splits the group.
    let s = start();
    for (const [i, move] of found.path.entries()) {
      assert.equal(torn(s, broken), false);
      const next = moves(s, broken).find(({ to, ...m }) => JSON.stringify(m) === JSON.stringify(move));
      assert.ok(next, `step ${i + 1} is allowed`);
      s = next.to;
    }
    assert.deepEqual(new Set(decided(s, broken).map((d) => d.dish)), new Set(["pizza", "tacos"]));
  });
