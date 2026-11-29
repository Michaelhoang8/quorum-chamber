const $ = (selector) => document.querySelector(selector);
const escape = (value) =>
  String(value ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
let observation = null;
let selected = "n1";
let activeView = "logs";
let paused = false;
let busy = false;
let pending = null;
let generation = 0;
let selectedEntry = null;
let lastApplied = new Map();
let session = localStorage.getItem("quorum-session");
if (!session || !/^[A-Za-z0-9_-]{1,64}$/.test(session)) {
  session = `browser-${crypto.randomUUID()}`;
  localStorage.setItem("quorum-session", session);
}

const form = $("#command-form");
const field = (name) => form.elements.namedItem(name);
const findNode = (id) => observation?.nodes.find((node) => node.id === id);
const leader = () =>
  observation?.nodes.find((node) => node.view?.role === "Leader")?.id;
const fmt = (value) => Number(value).toLocaleString("en-CA");

async function fetchJSON(path, body) {
  const response = await fetch(
    path,
    body === undefined
      ? { cache: "no-store" }
      : {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        },
  );
  const value = await response.json();
  if (!response.ok)
    throw new Error(
      value.error || value.detail?.error || `HTTP ${response.status}`,
    );
  return value;
}

function notify(message) {
  $("#notice").textContent = message;
  $("#notice").hidden = !message;
}

function renderLogs() {
  const scrolls = new Map(
    [...document.querySelectorAll(".log-scroll")].map((el) => [
      el.dataset.node,
      el.scrollLeft,
    ]),
  );
  const highest = Math.max(
    0,
    ...observation.nodes.map((n) => Number(n.view?.stats.last_log_index || 0)),
  );
  const first = Math.max(1, highest - 11);
  const indices = Array.from(
    { length: Math.max(1, highest - first + 1) },
    (_, i) => first + i,
  );
  $("#replica-lanes").innerHTML = observation.nodes
    .map((node) => {
      const v = node.view;
      const applied = Number(v?.stats.applied_index || 0);
      const snapshot = Math.max(0, ...(v?.snapshots || []).map((s) => s.index));
      const role = v?.role || "Stopped";
      const cells = indices
        .map((index) => {
          const log = v?.logs.find((row) => row.index === index);
          const prefix = index <= snapshot;
          const exists = Boolean(log) || prefix;
          const state = prefix
            ? "snapshot"
            : applied >= index
              ? "applied"
              : "unapplied";
          const changed =
            exists &&
            index <= applied &&
            index > (lastApplied.get(node.id) ?? applied);
          return `<button class="log-cell ${exists ? state : "absent"} ${changed ? "changed" : ""} ${selectedEntry?.node === node.id && selectedEntry.index === index ? "active" : ""}" data-log="${index}" data-node="${node.id}" data-focus="${node.id}-${index}" ${exists ? "" : "disabled"} aria-label="${node.id}, index ${index}, ${prefix ? "snapshot-covered" : log ? `term ${log.term}, ${state}` : "not present"}"><span>${index}</span><small>${prefix ? "snap" : log ? `t${log.term}` : "—"}</small></button>`;
        })
        .join("");
      return `<article class="replica-lane ${selected === node.id ? "selected" : ""}"><button class="node-label" data-select="${node.id}" data-focus="select-${node.id}" aria-label="Inspect node ${node.id}"><strong>${node.id}</strong><span class="${role === "Leader" ? "role-leader" : !v ? "role-offline" : ""}">${escape(role)}</span></button><div class="lane-content">${v ? `<div class="lane-meta"><span>term <b>${escape(v.stats.term)}</b></span><span>commit <b>${escape(v.stats.commit_index)}</b></span><span>applied <b>${escape(v.stats.applied_index)}</b></span></div><div class="log-scroll" data-node="${node.id}"><div class="log-strip">${cells}</div></div>` : `<div class="offline-lane">Process unavailable. Durable files remain in its workspace.</div>`}</div></article>`;
    })
    .join("");
  for (const el of document.querySelectorAll(".log-strip"))
    el.style.setProperty("--columns", indices.length);
  for (const el of document.querySelectorAll(".log-scroll"))
    el.scrollLeft = scrolls.get(el.dataset.node) ?? el.scrollWidth;
  for (const node of observation.nodes)
    lastApplied.set(node.id, Number(node.view?.stats.applied_index || 0));
}

function renderNode() {
  const n = findNode(selected);
  const v = n?.view;
  const member = observation.config.members.find((m) => m.id === selected);
  const snapshots = v?.snapshots || [];
  const values = [
    ["Role", v?.role || "Unavailable"],
    ["Process", v ? `PID ${v.pid}` : "Stopped"],
    ["Observed leader", v?.leader || "None"],
    ["Current term", v?.stats.term ?? "—"],
    ["Applied index", v?.stats.applied_index ?? "—"],
    ["Logical receipts", v?.state.receipts.length ?? "—"],
    [
      "Newest snapshot",
      snapshots.length
        ? `index ${Math.max(...snapshots.map((s) => s.index))}`
        : "None",
    ],
    ["Raft port", member.raft.split(":")[1]],
    ["HTTP port", member.http.split(":")[1]],
  ];
  $("#node-detail").innerHTML =
    `<dl class="node-readout">${values.map(([k, value]) => `<div><dt>${escape(k)}</dt><dd>${escape(value)}</dd></div>`).join("")}</dl>`;
  for (const button of document.querySelectorAll("[data-action]"))
    button.disabled =
      busy || (button.dataset.action === "start" ? Boolean(v) : !v);
}

function renderRegisters() {
  const keys = [
    ...new Set(
      observation.nodes.flatMap((n) =>
        Object.keys(n.view?.state.registers || {}),
      ),
    ),
  ].sort();
  $("#register-table").innerHTML = keys.length
    ? `<table><thead><tr><th>Register</th>${observation.nodes.map((n) => `<th>${n.id}</th>`).join("")}</tr></thead><tbody>${keys
        .map(
          (key) =>
            `<tr><td><code>${escape(key)}</code></td>${observation.nodes
              .map((n) => {
                const item = n.view?.state.registers[key];
                return `<td>${item ? `<code>${escape(item.value)}</code><small>version ${item.version}</small>` : "—"}</td>`;
              })
              .join("")}</tr>`,
        )
        .join("")}</tbody></table>`
    : `<p class="empty">No register writes have committed.</p>`;
}

function renderTransport() {
  $("#transport-table").innerHTML =
    `<table><thead><tr><th>Route</th><th>State</th><th>Transferred</th><th>Accepted</th><th>Control</th></tr></thead><tbody>${observation.links.map((link) => `<tr><td><code>${link.from} / ${link.to}</code><small>port ${escape(link.address.split(":")[1])}</small></td><td class="${link.blocked ? "link-blocked" : "link-open"}">${link.blocked ? "Blocked" : "Open"}<small>${link.connections} active streams</small></td><td><code>${fmt(link.bytes)} B</code></td><td><code>${link.accepted}</code><small>${link.dropped} rejected</small></td><td><button class="table-action" data-link="${link.from}>${link.to}" data-block="${!link.blocked}" data-focus="link-${link.from}-${link.to}" ${busy ? "disabled" : ""}>${link.blocked ? "Open" : "Block"}</button></td></tr>`).join("")}</tbody></table>`;
}

function renderHistory() {
  const rows = observation.history.slice(-80).reverse();
  $("#history-count").textContent =
    `${rows.length} shown / ${observation.history.length} total`;
  $("#history-table").innerHTML = rows.length
    ? `<table><thead><tr><th>Attempt</th><th>Operation</th><th>Observed result</th><th>Elapsed</th><th>Target</th></tr></thead><tbody>${rows.map((row) => `<tr><td><code>${row.sequence}</code><small>${escape(new Date(row.started).toLocaleTimeString("en-CA", { hour12: false }))}</small></td><td>${row.kind === "command" ? `${escape(row.command.op)} · <code>${escape(row.command.key)}</code><small>${escape(row.command.id)}</small>` : escape(row.action)}</td><td><span class="outcome ${escape(row.outcome)}">${escape(row.outcome)}</span><small>${escape(row.reply?.result?.code || (row.outcome === "unknown" ? "Retry the same identity" : row.reply?.error || ""))}</small></td><td><code>${row.duration_ms.toFixed(1)} ms</code></td><td>${row.node}</td></tr>`).join("")}</tbody></table>`
    : `<p class="empty">No controller attempts recorded.</p>`;
}

function renderReceipts() {
  const source = findNode(selected)?.view?.state;
  const rows = source?.receipts.slice(-6).reverse() || [];
  $("#receipt-count").textContent =
    `${source?.receipts.length || 0} on ${selected}`;
  $("#receipt-list").innerHTML = rows.length
    ? rows
        .map(
          (row) =>
            `<div class="receipt"><span class="receipt-index">i${row.result.index}</span><div class="receipt-main"><strong>${escape(row.command.key)} · ${escape(row.result.value || "(empty)")}</strong><small>v${row.result.version} · ${escape(row.command.id)}</small></div><span class="outcome ${row.result.code === "conflict" ? "conflict" : ""}">${escape(row.result.code)}</span></div>`,
        )
        .join("")
    : `<p class="empty">${source ? "No logical receipts yet." : "Replica is unavailable."}</p>`;
}

function render() {
  if (!observation) return;
  const focus = document.activeElement?.dataset.focus;
  $("#cluster-id").textContent = observation.cluster.slice(0, 8);
  const available = observation.nodes.filter((n) => n.running);
  const equal =
    available.length === 3 &&
    available.every(
      (n) =>
        JSON.stringify(n.view.state.receipts) ===
        JSON.stringify(available[0].view.state.receipts),
    );
  $("#summary").textContent =
    `${available.length}/3 processes available · ${leader() ? `${leader()} reports leader` : "No leader observed"} · ${equal ? "Logical receipts agree" : "Replica observations differ"}`;
  $("#sample-time").textContent =
    `${paused ? "View paused" : "Sampled"} ${new Date(observation.observed_at).toLocaleTimeString("en-CA", { hour12: false })}`;
  $("#connection-indicator").classList.add("connected");
  renderLogs();
  renderNode();
  renderRegisters();
  renderTransport();
  renderHistory();
  renderReceipts();
  if (focus)
    document
      .querySelector(`[data-focus="${CSS.escape(focus)}"]`)
      ?.focus({ preventScroll: true });
}

async function refresh() {
  const mine = ++generation;
  try {
    const data = await fetchJSON("/api/status");
    if (mine !== generation) return;
    observation = data;
    render();
  } catch (error) {
    if (mine !== generation) return;
    $("#connection-indicator").classList.remove("connected");
    $("#summary").textContent = `Observation unavailable: ${error.message}`;
  }
}

async function poll() {
  if (!paused) await refresh();
  setTimeout(poll, 1000);
}

function selectNode(id) {
  selected = id;
  $("#selected-node").value = id;
  render();
}

async function control(action, node = selected, extra = {}) {
  if (busy) return;
  busy = true;
  render();
  notify("");
  try {
    await fetchJSON("/api/control", {
      action,
      node,
      peer: "",
      blocked: false,
      ...extra,
    });
    notify(
      `${node}: ${action === "kill" ? "process terminated; durable files retained" : action === "start" ? "restart requested; inspect readiness below" : action === "isolate" ? "four directed links blocked" : action === "heal" ? "all six links opened" : action === "snapshot" ? "snapshot persisted" : "directed link updated"}.`,
    );
  } catch (error) {
    notify(`Control result: ${error.message}`);
  } finally {
    busy = false;
    await refresh();
  }
}

function setFormPending(locked) {
  for (const name of [
    "session",
    "id",
    "op",
    "key",
    "expected",
    "value",
    "drop",
  ])
    field(name).disabled = locked;
  $("#submit-command").textContent = locked
    ? "Retry exact command"
    : "Submit command";
}

function freshCommand() {
  pending = null;
  setFormPending(false);
  field("session").value = session;
  field("id").value = crypto.randomUUID();
  field("node").value = leader() || selected;
  field("expected").value =
    findNode(field("node").value)?.view?.state.registers[field("key").value]
      ?.version || 0;
  field("drop").checked = false;
  $("#command-result").hidden = true;
}

async function submitCommand(event) {
  event.preventDefault();
  if (busy) return;
  const wasPending = Boolean(pending);
  const candidate = pending || {
    session: field("session").value,
    id: field("id").value,
    op: field("op").value,
    key: field("key").value,
    expected:
      field("op").value === "read" ? 0 : Number(field("expected").value),
    value: field("op").value === "read" ? "" : field("value").value,
  };
  if (
    !Number.isSafeInteger(candidate.expected) ||
    candidate.expected < 0 ||
    candidate.expected > 2048
  )
    return;
  pending = structuredClone(candidate);
  const drop = !wasPending && field("drop").checked;
  setFormPending(true);
  busy = true;
  $("#submit-command").disabled = true;
  const output = $("#command-result");
  output.hidden = false;
  output.textContent = "Waiting for the target replica's result…";
  try {
    const answer = await fetchJSON("/api/command", {
      node: field("node").value,
      command: pending,
      drop_reply: drop,
    });
    if (answer.outcome === "committed") {
      const result = answer.reply.result;
      output.textContent = `Committed result: ${result.code}. Version ${result.version}, original index ${result.index}${result.duplicate ? "; exact retry resolved the saved receipt" : ""}.`;
      pending = null;
      // Keep the submitted identity visible; a new proposal is explicit.
      $("#submit-command").textContent = "Submitted";
    } else {
      output.textContent = `${answer.outcome === "unknown" ? "Unknown outcome: this command may have committed." : "The target rejected this attempt."} Select the observed leader and retry the exact request. ${answer.reply.error || ""}`;
    }
  } catch (error) {
    output.textContent = `The outcome is unknown. Keep this identity and retry the exact command. ${error.message}`;
  } finally {
    busy = false;
    $("#submit-command").disabled = !pending;
    await refresh();
  }
}

document.addEventListener("click", (event) => {
  const button = event.target.closest("button");
  if (!button) return;
  if (button.dataset.select) selectNode(button.dataset.select);
  if (button.dataset.action) control(button.dataset.action);
  if (button.dataset.link) {
    const [node, peer] = button.dataset.link.split(">");
    control("link", node, { peer, blocked: button.dataset.block === "true" });
  }
  if (button.dataset.view) {
    activeView = button.dataset.view;
    for (const tab of document.querySelectorAll("[data-view]")) {
      if (tab.dataset.view === activeView)
        tab.setAttribute("aria-current", "page");
      else tab.removeAttribute("aria-current");
    }
    for (const view of document.querySelectorAll(".view"))
      view.hidden = view.id !== `${activeView}-view`;
    notify("");
  }
  if (button.dataset.log) {
    const id = button.dataset.node,
      index = Number(button.dataset.log);
    const log = findNode(id)?.view?.logs.find((r) => r.index === index);
    selectedEntry = { node: id, index };
    const c = log?.command;
    $("#entry-detail").innerHTML =
      `<div class="entry-title"><strong>${id} / index ${index}</strong><span>${escape(log?.type || "Snapshot-covered state")}</span></div>${
        c
          ? `<dl class="entry-values">${[
              ["Operation", c.op],
              ["Register", c.key],
              ["Expected", c.expected],
              ["Value", c.value],
              ["Session", c.session],
              ["Request ID", c.id],
            ]
              .map(
                ([k, value]) =>
                  `<div><dt>${escape(k)}</dt><dd>${escape(value)}</dd></div>`,
              )
              .join("")}</dl>`
          : `<p>${log ? "Consensus metadata; no user command at this position." : "This position is represented by the replica's snapshot. Its logical receipts are retained separately."}</p>`
      }`;
    renderLogs();
  }
});
$("#selected-node").addEventListener("change", (event) =>
  selectNode(event.target.value),
);
$("#heal-all").addEventListener("click", () => control("heal"));
$("#pause").addEventListener("click", () => {
  paused = !paused;
  generation++;
  $("#pause").textContent = paused ? "Resume view" : "Pause view";
  if (!paused) refresh();
  else render();
});
$("#open-command").addEventListener("click", () => {
  if (!pending) freshCommand();
  $("#submit-command").disabled = busy;
  $("#command-dialog").showModal();
});
$("#close-command").addEventListener("click", () =>
  $("#command-dialog").close(),
);
$("#fresh-command").addEventListener("click", () => {
  if (!busy) {
    freshCommand();
    $("#submit-command").disabled = false;
  }
});
form.addEventListener("submit", submitCommand);
poll();
