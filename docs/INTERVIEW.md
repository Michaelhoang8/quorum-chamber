# Interview guide

## A 45–60 second explanation

“Quorum Chamber is a local lab for understanding what a reliable replicated service needs around consensus. I used HashiCorp Raft rather than claiming to write a production consensus algorithm. Three separate Go processes keep durable logs and communicate through real TCP proxies that I can cut. On top, I built versioned registers and durable session/request identities, so concurrent edits conflict safely and retries after lost replies don't apply a write twice. The difficult boundary was treating a timeout as unknown: the command may already be committed. I tested that ambiguity, minority isolation, leader termination and snapshot catch-up, then independently replayed the recovered history in Python. The UI exposes actual logs, replica state and attempts.”

## Follow-up questions

**What did you build versus reuse?** HashiCorp provides election, replication and snapshot transport; Bolt provides local storage. My implementation owns CAS/read semantics, immutable receipts, snapshot validation, process ownership, TCP fault proxies, API/UI and experiments. The original Paxos simulator remains a separate teaching tool.

**Why isn't a timeout a failure?** A node can commit before its reply arrives. The drill closes the connection after Apply succeeds. The controller records unknown; an exact retry resolves the original index/result. A different payload under the same identity conflicts. Effects are idempotent; message delivery is not exactly once.

**How do concurrent edits behave?** Each command supplies an expected version. Raft supplies committed order; the first matching CAS advances the version and contenders record conflicts. The retained twelve-request race produces one write and eleven conflicts, all replayable.

**What are the read guarantees?** A new logged read observes its committed position and costs a log entry. Reusing that identity returns the earlier saved observation. Ordinary UI inspection is separately sampled and can be stale; it is not one atomic cluster read.

**What happens to the old leader?** The connected majority elects and writes during isolation. The minority proposal gains no applied receipt. Healing lets the old leader reconcile and converge. The library implements Raft's conflict handling; the experiment checks real transport/state rather than assuming badges prove safety.

**How is snapshot recovery verified?** A follower is stopped while the majority commits 80 revisions and compacts past it. Restart triggers real snapshot transfer. Restore independently replays receipts into temporary state before activation; mutations check that altered snapshots/reports are rejected.

**What does the independent oracle establish?** It imports no Go code. It reconstructs all 99 prescribed receipts, validates hashes/projections across replicas, reconciles successful replies and checks completed-before-started order. Unknown requests may have effects. This is targeted invariant checking, not a general linearizability checker or formal proof.

**How does this relate to the job?** The [Cockroach Labs storage role](https://www.cockroachlabs.com/careers/job/?gh_jid=8328236) emphasizes durability, replication, concurrency and debugging with Go/Rust. Its body specifies Staff and 8+ years: a stretch reference. The project demonstrates a bounded part of that work; it is not employment experience or CockroachDB/Pebble implementation.

## Show concrete evidence

- [FSM and snapshot restore](../internal/cluster/state.go)
- [Apply acknowledgement boundary](../internal/cluster/node.go)
- [Owned processes and durable attempts](../internal/cluster/controller.go)
- [Real TCP proxy](../internal/cluster/proxy.go)
- [Failure experiments](../scripts/validate.py)
- [Independent oracle](../scripts/verify.py) and [retained result](validation/independent-oracle.json)

Run `go test ./...`, `npm test` and `python scripts/verify.py`. After building, `python scripts/validate.py --output .runtime/fresh-study.json` executes a disposable cluster. Explain that commands/faults are fictional local fixtures; no real customer traffic, physical multi-host deployment, power-loss guarantee or employer affiliation is claimed.
