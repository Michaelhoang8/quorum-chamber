// Three friends pick a dinner by text message. This is the Paxos rules for agreeing, written as a small machine that can
// be put through every possible evening. Messages can be late, lost, repeated or out of order: once a message is sent it
// stays available, and any friend may read it at any later moment, or never.
//
// Each friend keeps a notebook: the highest round they promised to listen to, and the last plan they wrote down.
// A round belongs to one caller. Round 1 and 3 are Pat's (pizza), round 2 is Quinn's (tacos).

export const FRIENDS = ["Ana", "Ben", "Cleo"];
export const RULES = {
  ask: "Ask what people already wrote down, and stick with it",
  most: "Wait for two of the three to answer",
  promise: "Once you promise a newer round, ignore older ones",
  notebook: "Keep your notebook, even if your phone dies",
  rounds: "Never use the same round number twice",
};
const ROUNDS = 3,
  WANTS = [null, "pizza", "tacos", "pizza"];

/** Who runs a round. With shared round numbers, Quinn grabs round 1 as well. */
export const caller = (round) => (round === 2 ? "Quinn" : "Pat");

/* A state is one array of small numbers:
   friends:  promised, wroteRound, wroteDish   (three each)
   asked:    one bit per round
   replies:  per friend and round, 0 for none, otherwise 1 + round*3 + dish of what they had written
   told:     per round, a bit for pizza and a bit for tacos
   votes:    per round and dish, a bit per friend who wrote it down
   deaths:   how many phones have died */
const F = 3,
  AT = { asked: 9, replies: 10, told: 10 + F * (ROUNDS + 1), votes: 10 + F * (ROUNDS + 1) + ROUNDS + 1, deaths: 10 + F * (ROUNDS + 1) + (ROUNDS + 1) * 3 },
  SIZE = AT.deaths + 1;
export const start = () => new Uint8Array(SIZE);
const DISH = [null, "pizza", "tacos"],
  dishOf = (name) => DISH.indexOf(name),
  bits = (n) => (n & 1) + ((n >> 1) & 1) + ((n >> 2) & 1);
export const key = (s) => String.fromCharCode(...s);
const reply = (s, f, r) => s[AT.replies + f * (ROUNDS + 1) + r],
  need = (broken) => (broken.has("most") ? 1 : 2);

/** Every dish the group has settled on, with the round and who wrote it down. */
export function decided(s, broken = new Set()) {
  const out = [];
  for (let r = 1; r <= ROUNDS; r++) for (const d of [1, 2]) if (bits(s[AT.votes + r * 2 + d - 1]) >= need(broken)) out.push({ round: r, dish: DISH[d], friends: [0, 1, 2].filter((f) => s[AT.votes + r * 2 + d - 1] & (1 << f)) });
  return out;
}
export const torn = (s, broken) => new Set(decided(s, broken).map((d) => d.dish)).size > 1;

export function read(s) {
  return FRIENDS.map((name, f) => ({ name, promised: s[f * 3], round: s[f * 3 + 1], dish: DISH[s[f * 3 + 2]] }));
}

/** Everything that could happen next. Each move says who does what, and `to` is the evening after it. */
export function moves(s, broken = new Set()) {
  const out = [],
    go = (move, edit) => {
      const to = s.slice();
      edit(to);
      out.push({ ...move, to });
    };
  for (let r = 1; r <= ROUNDS; r++) {
    if (!(s[AT.asked] & (1 << r))) go({ type: "ask", round: r }, (t) => (t[AT.asked] |= 1 << r));
    for (let f = 0; f < F; f++) {
      if (s[AT.asked] & (1 << r) && !reply(s, f, r) && r > s[f * 3])
        go({ type: "reply", friend: f, round: r, had: s[f * 3 + 1] ? { round: s[f * 3 + 1], dish: DISH[s[f * 3 + 2]] } : null }, (t) => {
          t[f * 3] = r;
          t[AT.replies + f * (ROUNDS + 1) + r] = 1 + s[f * 3 + 1] * 3 + s[f * 3 + 2];
        });
      for (const d of [1, 2])
        if (s[AT.told + r] & d && !(s[AT.votes + r * 2 + d - 1] & (1 << f)) && (r >= s[f * 3] || broken.has("promise")) && !(s[f * 3 + 1] === r && s[f * 3 + 2] !== d && !broken.has("rounds")))
          go({ type: "write", friend: f, round: r, dish: DISH[d] }, (t) => {
            t[f * 3] = Math.max(r, s[f * 3]);
            t[f * 3 + 1] = r;
            t[f * 3 + 2] = d;
            t[AT.votes + r * 2 + d - 1] |= 1 << f;
          });
    }
    // The caller has heard from some of the friends. Any big enough group will do.
    for (let group = 1; group < 8; group++) {
      if (bits(group) !== need(broken)) continue;
      const heard = [0, 1, 2].filter((f) => group & (1 << f));
      if (heard.some((f) => !reply(s, f, r))) continue;
      let best = 0,
        dish = 0;
      for (const f of heard) {
        const had = reply(s, f, r) - 1,
          round = Math.floor(had / 3);
        if (round > best) ((best = round), (dish = had % 3));
      }
      const own = dishOf(WANTS[r]);
      if (!dish || broken.has("ask")) dish = own;
      // One round, one plan. With shared round numbers, Quinn may also announce tacos in Pat's round 1.
      const told = s[AT.told + r];
      if (!told) go({ type: "tell", round: r, dish: DISH[dish], heard, stuck: dish !== own }, (t) => (t[AT.told + r] |= dish));
      if (broken.has("rounds") && r === 1 && !(told & 2) && !best) go({ type: "tell", round: r, dish: "tacos", heard, thief: true }, (t) => (t[AT.told + r] |= 2));
    }
  }
  if (broken.has("notebook") && s[AT.deaths] < 1)
    for (let f = 0; f < F; f++)
      if (s[f * 3])
        go({ type: "die", friend: f }, (t) => {
          t[f * 3] = t[f * 3 + 1] = t[f * 3 + 2] = 0;
          t[AT.deaths]++;
          // A fresh phone can answer again.
          for (let r = 1; r <= ROUNDS; r++) t[AT.replies + f * (ROUNDS + 1) + r] ||= 0;
        });
  return out;
}

/** Go through every possible evening, shortest first. Yields now and then so a page can show progress. */
export function* explore(broken = new Set()) {
  const first = start(),
    seen = new Map([[key(first), null]]);
  let level = [first],
    steps = 0,
    endings = { pizza: 0, tacos: 0, none: 0 },
    since = 0;
  while (level.length) {
    const next = [];
    for (const s of level) {
      const list = moves(s, broken);
      for (const m of list) {
        const k = key(m.to);
        if (seen.has(k)) continue;
        const { to, ...move } = m;
        seen.set(k, { from: key(s), move });
        if (torn(to, broken)) {
          const path = [];
          for (let at = k; seen.get(at); at = seen.get(at).from) path.unshift(seen.get(at).move);
          return { torn: true, seen: seen.size, path };
        }
        next.push(to);
      }
      if (++since % 2000 === 0) yield { seen: seen.size, steps };
    }
    level = next;
    steps++;
  }
  return { torn: false, seen: seen.size, longest: steps - 1 };
}
export function run(broken) {
  const it = explore(broken);
  let r = it.next();
  while (!r.done) r = it.next();
  return r.value;
}
/** Play a list of moves from the start. */
export function replay(path, broken) {
  let s = start();
  const states = [s];
  for (const move of path) {
    const m = moves(s, broken).find(({ to, ...x }) => JSON.stringify(x) === JSON.stringify(move));
    if (!m) throw Error("That move isn’t possible here.");
    states.push((s = m.to));
  }
  return states;
}
