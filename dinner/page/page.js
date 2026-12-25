import { FRIENDS, RULES, caller, decided, explore, key, moves, read, start, torn } from "../model.js";
const $ = (id) => document.getElementById(id),
  html = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]),
  calm = matchMedia("(prefers-reduced-motion: reduce)").matches,
  num = (n) => n.toLocaleString("en-CA"),
  cap = (s) => s[0].toUpperCase() + s.slice(1),
  and = (l) => (l.length > 1 ? `${l.slice(0, -1).join(", ")} and ${l.at(-1)}` : l[0]);
let broken = new Set(["ask"]);

/* ---------- the cast ---------- */
const LOOK = {
  Pat: { hair: "#e23c1b", skin: "#ffd9b5", top: "#1f4bff", cut: "M46 62Q40 22 80 20T116 60Q108 40 80 44 58 42 46 62Z" },
  Quinn: { hair: "#15121a", skin: "#a96a3e", top: "#8a3ffc", cut: "M42 78Q32 18 80 18T118 78Q116 44 80 42 46 46 42 78Z" },
  Ana: { hair: "#6b3515", skin: "#f1bd8d", top: "#ff5c93", cut: "M40 104Q30 16 80 17T120 104L108 104Q112 46 80 42 50 46 52 104Z" },
  Ben: { hair: "#f2b21a", skin: "#ffd9b5", top: "#25a35a", cut: "M48 52Q50 18 82 20T114 54L104 42 92 48 80 38 68 48 56 42Z" },
  Cleo: { hair: "#15121a", skin: "#6f4024", top: "#ffdc2e", cut: "M44 58A19 19 0 0 1 52 28 22 22 0 0 1 80 14 22 22 0 0 1 108 28 19 19 0 0 1 116 58Q104 40 80 42 56 40 44 58Z" },
};
function person(name, x, { flip = false, mood = "ok", held = "" } = {}) {
  const p = LOOK[name],
    mouth = { ok: "M69 84Q80 93 91 84", loud: "M68 80Q80 78 92 80 90 100 80 100 70 100 68 80Z", sad: "M69 91Q80 81 91 91" }[mood];
  return `<g transform="translate(${x} 0)${flip ? " translate(160 0) scale(-1 1)" : ""}" stroke="#15121a" stroke-width="4.5" stroke-linejoin="round" stroke-linecap="round"><path d="M18 180Q20 122 58 114H102Q140 122 142 180Z" fill="${p.top}"/><path d="M68 98v18q12 10 24 0V98Z" fill="${p.skin}"/><ellipse cx="80" cy="66" rx="35" ry="41" fill="${p.skin}"/><path d="${p.cut}" fill="${p.hair}"/><circle cx="67" cy="66" r="3" fill="#15121a"/><circle cx="94" cy="66" r="3" fill="#15121a"/><path d="${mouth}" fill="${mood === "loud" ? "#c3202f" : "none"}"/>${held}</g>`;
}
const food = { pizza: `<path d="M0 0 58 -14 40 42Z" fill="#ffd34d"/><path d="M0 0 58 -14 60 -4 5 9Z" fill="#c97b2b"/><circle cx="31" cy="7" r="5" fill="#e23c1b"/><circle cx="43" cy="17" r="5" fill="#e23c1b"/>`, tacos: `<path d="M0 26A31 31 0 0 1 62 26Z" fill="#f2b21a"/><path d="M5 26q5 -12 11 -3 5 -12 11 -2 6 -11 11 0 5 -10 12 1 4 -7 8 4Z" fill="#4fae3a"/>` };
const plate = (dish, x, y, s = 1) => `<g transform="translate(${x} ${y}) scale(${s})" stroke="#15121a" stroke-width="4" stroke-linejoin="round">${food[dish]}</g>`;
const book = (round, dish) => `<g transform="translate(170 36) rotate(5)"><rect width="122" height="112" fill="#fff" stroke="#15121a" stroke-width="5"/><path d="M10 34h102M10 58h102M10 82h102" stroke="#bcd7f2" stroke-width="3"/><text x="61" y="30" text-anchor="middle" font-family="Show" font-size="25" fill="#15121a">ROUND ${round}</text>${plate(dish, 34, 52, 0.95)}</g>`;

/* ---------- telling a story ---------- */
const COLORS = ["var(--sky)", "var(--pink)", "var(--lime)", "#fff3b8", "#c9a7ff"];
/** Turn a list of moves into comic panels. */
function panels(path, rules) {
  let s = start(),
    known = new Set();
  return path.map((m, i) => {
    const before = read(s);
    s = moves(s, rules).find(({ to, ...x }) => JSON.stringify(x) === JSON.stringify(m)).to;
    const who = caller(m.round),
      f = m.friend !== undefined ? FRIENDS[m.friend] : null,
      news = decided(s, rules).filter((d) => !known.has(d.dish));
    news.forEach((d) => known.add(d.dish));
    const p = { cap: "", say: "", art: "", x: 60, boom: news.length ? `${news[0].dish}<br>it is!` : "" };
    if (m.type === "ask") {
      p.cap = i ? "Meanwhile…" : "It’s dinner time.";
      p.say = `Round ${m.round}! Who’s listening?`;
      p.art = person(who, 8, { mood: "loud" });
    } else if (m.type === "reply") {
      const old = before[m.friend];
      p.say = m.had ? `I’m listening, ${who}. I already wrote down ${m.had.dish} in round ${m.had.round}.` : `I’m listening, ${who}.${old.promised ? "" : " My notebook’s empty."}`;
      p.cap = old.promised ? `${f} promises to ignore round ${old.promised} from now on.` : "";
      p.art = person(f, 8);
    } else if (m.type === "tell") {
      const heard = and(m.heard.map((h) => FRIENDS[h])),
        name = m.thief ? "Quinn" : who;
      p.say = m.stuck ? `Someone already wrote down ${m.dish}. Fine, round ${m.round} is ${m.dish} too.` : `${cap(heard)} ${m.heard.length > 1 ? "are" : "is"} listening. Round ${m.round}: let’s get ${m.dish}!`;
      p.cap = m.thief ? "Quinn thinks round 1 is hers too." : rules.has("ask") && path.slice(0, i).some((x) => x.type === "reply" && x.round === m.round && x.had && x.had.dish !== m.dish && m.heard.includes(x.friend)) ? `${name} doesn’t mention what they wrote.` : rules.has("most") ? "One answer seems like plenty." : "";
      p.art = person(name, 8, { mood: "loud" }) + plate(m.dish, 188, 82, 1.45);
    } else if (m.type === "write") {
      const old = before[m.friend];
      p.cap = m.round < old.promised ? `${f} promised ${caller(old.promised)} to ignore this. ${f} does it anyway.` : `${f} writes down ${m.dish}.`;
      p.say = m.round < old.promised ? `Oh, ${m.dish}! Sure.` : `${cap(m.dish)}. Got it!`;
      p.art = person(f, 8) + (p.boom ? "" : book(m.round, m.dish));
    } else {
      p.cap = `${f}’s phone dies, and the notebook goes with it.`;
      p.say = "Uh, what did I promise again?";
      p.art = person(f, 8, { mood: "sad" }) + `<g transform="translate(196 56) rotate(9)" stroke="#15121a" stroke-width="5"><rect width="64" height="108" rx="10" fill="#4a4550"/><path d="M18 40 46 68M46 40 18 68" stroke="#ff5c93" stroke-width="7"/></g>`;
    }
    if (p.boom && known.size > 1) p.cap = `Now two of them have written down ${m.dish}.`;
    return p;
  });
}
function strip(path, rules) {
  $("strip").innerHTML = panels(path, rules).map((p, i) => `<li style="--c:${COLORS[(i * 3) % 5]}">${p.cap ? `<div class="cap">${html(p.cap)}</div>` : ""}<div class="say">${html(p.say)}</div><svg viewBox="0 0 300 178" preserveAspectRatio="xMinYMax meet" aria-hidden="true">${p.art}</svg>${p.boom ? `<div class="boom">${p.boom}</div>` : ""}</li>`).join("");
}
/** A close call: pizza is settled, then Quinn has to give up on tacos. */
function closeCall() {
  const seen = new Map([[key(start()), null]]);
  let level = [start()];
  while (level.length) {
    const next = [];
    for (const s of level)
      for (const { to, ...move } of moves(s)) {
        if (seen.has(key(to))) continue;
        seen.set(key(to), { from: key(s), move });
        const done = decided(to);
        if (done.some((d) => d.round === 1) && done.some((d) => d.round === 2)) {
          const path = [];
          for (let k = key(to); seen.get(k); k = seen.get(k).from) path.unshift(seen.get(k).move);
          return path;
        }
        next.push(to);
      }
    level = next;
  }
}

/* ---------- trying every evening ---------- */
function rules() {
  $("rules").innerHTML = Object.entries(RULES).map(([k, text]) => `<button data-k="${k}" aria-pressed="${!broken.has(k)}"><span>${text}</span><i>${broken.has(k) ? "Broken" : "On"}</i></button>`).join("");
}
$("rules").onclick = (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  const k = b.dataset.k;
  broken.has(k) ? broken.delete(k) : broken.add(k);
  rules();
  $("count").textContent = "";
  $("result").hidden = true;
  begin();
  $("rules").querySelector(`[data-k="${k}"]`).focus({ preventScroll: true });
};
let job = 0;
$("go").onclick = () => {
  const mine = ++job,
    used = new Set(broken),
    work = explore(used);
  $("result").hidden = true;
  const turn = () => {
    if (mine !== job) return;
    const r = work.next();
    $("count").textContent = `${num(r.value.seen)} moments tried${r.done ? "." : "…"}`;
    if (r.done) finish(r.value, used);
    else setTimeout(turn);
  };
  turn();
};
function finish(r, used) {
  $("result").hidden = false;
  if (r.torn) {
    $("head").textContent = "Two dinners!";
    $("sub").textContent = `This is the quickest way it goes wrong, in ${r.path.length} steps.`;
    strip(r.path, used);
    $("end").style.setProperty("--c", "var(--pink)");
    $("end").innerHTML = `<b>Half the group is at the wrong table.</b>${WHY([...used], r.path)}`;
  } else {
    $("head").textContent = "They always agree";
    $("sub").textContent = `I tried all ${num(r.seen)} moments the evening could reach, up to ${r.longest} steps long. The group never settles on two dinners. Here’s the closest call.`;
    strip(closeCall(), used);
    $("end").style.setProperty("--c", "var(--lime)");
    $("end").innerHTML = "<b>One dinner. Phew.</b>Pizza was already settled when Quinn called round 2. Any two friends who answer Quinn must include one who wrote it down, so Quinn finds out and has to say pizza too.";
  }
  $("result").scrollIntoView({ behavior: calm ? "auto" : "smooth" });
}
const WHY = (used, path) => {
  const seen = path.some((m) => m.type === "die")
    ? "notebook"
    : path.some((m) => m.thief)
      ? "rounds"
      : used.length === 1
        ? used[0]
        : null;
  return {
    ask: "Quinn heard that pizza was already written down and asked for tacos anyway.",
    most: "Pat and Quinn each heard from one friend, and it wasn’t the same one. Asking two of the three means there’s always someone who heard both.",
    promise: "A friend promised to ignore the old round, then said yes to it. By then, Quinn had been told the coast was clear.",
    notebook: "Quinn heard from two friends. The one who knew about pizza had just forgotten it.",
    rounds: "Both called it round 1, so nobody could tell which plan was newer.",
  }[seen] || "With more than one rule broken, it takes even less to go wrong.";
};

/* ---------- running it yourself ---------- */
let past = [start()];
function begin() {
  past = [start()];
  hand();
}
const label = (m) =>
  m.type === "ask"
    ? `${caller(m.round)} calls round ${m.round}`
    : m.type === "reply"
      ? `${FRIENDS[m.friend]} answers ${caller(m.round)} in round ${m.round}`
      : m.type === "tell"
        ? `${m.thief ? "Quinn" : caller(m.round)} hears from ${and(m.heard.map((h) => FRIENDS[h]))} and says ${m.dish}`
        : m.type === "write"
          ? `${FRIENDS[m.friend]} writes down ${m.dish} for round ${m.round}`
          : `${FRIENDS[m.friend]}’s phone dies`;
function hand() {
  const s = past.at(-1),
    done = decided(s, broken),
    list = moves(s, broken);
  $("how").textContent = `You decide what happens next, and in what order. ${broken.size ? `With ${broken.size === 1 ? "that rule" : "those rules"} broken, two dinners are possible. Can you find the way?` : "All five rules are on. Go ahead, try to break it."}`;
  $("books").innerHTML = read(s).map((f) => `<div><h3>${f.name}</h3>${f.promised ? `Listening to round ${f.promised}<br>` : "Hasn’t heard from anyone<br>"}${f.dish ? `Wrote down <b>${f.dish}</b> in round ${f.round}` : ""}</div>`).join("");
  $("now").textContent = torn(s, broken) ? "Two dinners! You broke it." : done.length ? `${cap(done[0].dish)} is settled.` : "Nothing’s settled yet.";
  $("next").innerHTML = torn(s, broken) ? "" : list.map((m, i) => `<button data-i="${i}">${label(m)}</button>`).join("") || "<p>Nothing else can happen. The evening’s over.</p>";
  $("undo").disabled = past.length < 2;
}
$("next").onclick = (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  past.push(moves(past.at(-1), broken)[+b.dataset.i].to);
  hand();
  $("next").querySelector("button")?.focus({ preventScroll: true });
};
$("undo").onclick = () => past.length > 1 && (past.pop(), hand());
$("restart").onclick = begin;
rules();
hand();
