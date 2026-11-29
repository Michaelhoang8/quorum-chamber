import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const source = readFileSync(new URL("../web/app.js", import.meta.url), "utf8");
function section(start, end) {
  return source.slice(
    source.indexOf(start),
    source.indexOf(end, source.indexOf(start)),
  );
}
const submit = section(
  "async function submitCommand",
  "document.addEventListener",
);

function formHarness(replies) {
  const fields = Object.fromEntries(
    Object.entries({
      session: "session-a",
      id: "request-a",
      op: "cas",
      key: "release",
      expected: "2",
      value: "v3",
      node: "n1",
      drop: "",
    }).map(([k, value]) => [
      k,
      { value, checked: k === "drop", disabled: false },
    ]),
  );
  const output = { hidden: true, textContent: "" };
  const button = { disabled: false, textContent: "" };
  const calls = [];
  const context = vm.createContext({
    fields,
    output,
    button,
    calls,
    structuredClone,
    field: (name) => fields[name],
    $: (selector) => (selector === "#command-result" ? output : button),
    setFormPending: () => {},
    refresh: async () => {},
    fetchJSON: async (_, body) => {
      calls.push(structuredClone(body));
      const result = replies.shift();
      if (result instanceof Error) throw result;
      return result;
    },
  });
  vm.runInContext(`let pending = null; let busy = false; ${submit}`, context);
  return { context, fields, calls, output, button };
}

test("unknown reply retains exact command while retry targets the new leader", async () => {
  const h = formHarness([
    { outcome: "unknown", reply: { error: "reply closed" } },
    {
      outcome: "committed",
      reply: {
        result: { code: "written", version: 3, index: 9, duplicate: true },
      },
    },
  ]);
  await vm.runInContext("submitCommand({preventDefault(){}})", h.context);
  h.fields.node.value = "n2";
  h.fields.value.value = "must not replace captured payload";
  await vm.runInContext("submitCommand({preventDefault(){}})", h.context);
  assert.deepEqual(h.calls[0].command, h.calls[1].command);
  assert.equal(h.calls[0].node, "n1");
  assert.equal(h.calls[1].node, "n2");
  assert.equal(h.calls[0].drop_reply, true);
  assert.equal(h.calls[1].drop_reply, false);
  assert.match(h.output.textContent, /exact retry resolved/);
  assert.equal(h.button.disabled, true);
});

test("network failure is unknown and retains the same session/request identity", async () => {
  const h = formHarness([new Error("connection closed")]);
  await vm.runInContext("submitCommand({preventDefault(){}})", h.context);
  assert.match(h.output.textContent, /outcome is unknown/);
  assert.equal(vm.runInContext("pending.id", h.context), "request-a");
  assert.equal(h.button.disabled, false);
});

test("logged read sends no write-only arguments", async () => {
  const h = formHarness([{ outcome: "rejected", reply: {} }]);
  h.fields.op.value = "read";
  await vm.runInContext("submitCommand({preventDefault(){}})", h.context);
  assert.equal(h.calls[0].command.expected, 0);
  assert.equal(h.calls[0].command.value, "");
});

test("later observation fences a delayed older fetch", async () => {
  const waits = [];
  const context = vm.createContext({
    fetchJSON: () => new Promise((resolve) => waits.push(resolve)),
    render: () => {},
    $: () => ({ classList: { remove() {} } }),
  });
  vm.runInContext(
    `let generation = 0; let observation = null; ${section("async function refresh", "async function poll")}`,
    context,
  );
  const old = vm.runInContext("refresh()", context);
  const current = vm.runInContext("refresh()", context);
  waits[1]({ cluster: "new" });
  await current;
  waits[0]({ cluster: "old" });
  await old;
  assert.equal(vm.runInContext("observation.cluster", context), "new");
});
