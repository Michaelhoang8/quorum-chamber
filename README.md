# Quorum Chamber

A three-process replication lab with real TCP transport, durable Raft logs, compare-and-swap registers, exact request retries, snapshots, and controlled process/network faults.

HashiCorp Raft implements consensus. This project implements the state machine, command identities, process ownership, directed TCP fault proxies, inspection UI and independent failure-history verification. It does not reimplement Raft or claim production distributed-database readiness.

![Actual three-process replica inspection with aligned committed log positions](docs/screenshots/replicas.jpg)

## Run

Go 1.27.4 and Python 3.10+ are required; Node 22+ runs the frontend and retained-model tests. No cloud service, Docker or credentials are needed.

```sh
go mod download
go build -o .runtime/chamber ./cmd/chamber
./.runtime/chamber serve --workspace .runtime/demo --port 8905
```

On Windows, build `.runtime/chamber.exe` and invoke that path. Open **http://127.0.0.1:8905**. The controller starts three owned children and six directed TCP proxies on separately allocated loopback ports. Their addresses are saved in `cluster.json`; an occupied port causes startup failure rather than changing another service.

In another terminal, populate an **empty** lab with fictional configuration values:

```sh
python scripts/seed_demo.py --url http://127.0.0.1:8905
```

This sends actual requests, including concurrent conflicts and a reply deliberately closed after commit. It does not fabricate log entries, timing or outcomes.

## Inspect and operate

- **Replica logs:** aligned log positions, terms, applied indices and snapshot coverage. Select a cell to inspect its actual command.
- **Registers:** compare observed values/versions. These independently sampled inspection reads can be stale.
- **Transport:** inspect actual bytes/connections on each directed TCP route; block a route or heal all six.
- **Attempt journal:** distinguish a committed result, an admission rejection and an unknown outcome. Attempts are recorded before contacting a node.
- **Propose command:** compare-and-swap a register or issue a logged read. An expected version prevents stale edits. Lost replies retain the exact session/request identity for retry on a new leader.
- **Replica controls:** terminate an owned process, restart its existing files, isolate a replica or force a snapshot.
- **Export study:** download actual node observations, routes, receipts and attempts. Nodes are sampled independently; this is not one atomic cluster snapshot.

The dark interface uses bundled **Spline Sans** and **Fragment Mono**, licensed under the SIL Open Font License. Animation only highlights newly observed applied positions; reduced-motion preferences disable it.

![A real partition leaves n1's register observation behind the majority](docs/screenshots/lagging-registers.jpg)

![Exact retry resolves the original committed result after the reply connection was closed](docs/screenshots/exact-retry.jpg)

More actual browser evidence: [snapshot](docs/screenshots/snapshot.jpg), [blocked routes](docs/screenshots/partition.jpg), [minority rejection](docs/screenshots/minority-rejected.jpg), [unknown outcome](docs/screenshots/unknown-outcome.jpg), [converged registers](docs/screenshots/converged-registers.jpg), [logged read](docs/screenshots/logged-read.jpg), [attempt journal](docs/screenshots/attempt-journal.jpg), [mobile](docs/screenshots/mobile.jpg). These are running-app captures using fictional lab commands, not static previews. [Exact image inventory](docs/validation/screenshots.json).

## Actual failure evidence

The retained study executes **10 process/transport/HTTP checks**, capturing 11 stages and 99 logical receipts across three replicas. It exercises concurrent CAS, exact retries, a committed command with a lost reply, minority isolation, majority election, leader kill/rejoin, real snapshot transfer after compaction and cold process restart with existing files.

An independent Python oracle replays every prescribed command, checks receipt hashes/registers, reconciles successful replies and checks completed-before-started ordering. Unknown requests may have committed. This is targeted invariant verification, not a general linearizability checker or formal Raft proof.

```sh
go test ./...
go vet ./...
npm test
npm run check
python -m unittest discover -s tests -v
python scripts/verify.py
python scripts/validate.py --output .runtime/fresh-study.json
python scripts/verify.py --report .runtime/fresh-study.json --output .runtime/fresh-oracle.json
```

The final two commands start and stop their own disposable cluster. The default binary is `.runtime/chamber.exe` on Windows and `.runtime/chamber` elsewhere; `--binary` selects another path.

## Job grounding

The reference is Cockroach Labs' [Member of Technical Staff (Storage)](https://www.cockroachlabs.com/careers/job/?gh_jid=8328236), verified through its official ATS on 29 November 2026. The body describes a **Staff** role requiring **8+ years**, with Toronto among the listed locations. It is a stretch reference for storage durability, replication, concurrency and failure diagnosis, not an early-career eligibility claim. The API was updated on 10 November; that is not asserted as its original publication date. [Source record](docs/job-source.json).

This project does not implement CockroachDB, Pebble, Plenum, MVCC or cloud storage, and has no employer affiliation.

## Boundaries and retained work

This trusted-local-user lab has fixed three-voter membership. Transport is unauthenticated and unencrypted; every listener binds to `127.0.0.1`. There are no Byzantine peers, membership changes, multiple physical failure domains, rolling upgrades or disk-loss recovery. Process termination is tested; power loss and hardware fsync behavior are not.

Limits: 2,048 logical receipts, 128 registers, eight in-flight commands per node and 4,096 controller attempts per workspace. Idempotency records are not evicted. Diagnostic logs may grow; these bounds do not cap all memory/disk usage.

The original [single-decree Paxos model](legacy/README.md) remains with its six tests and historical screenshot. Its messages and crashes are simulated; the new runtime's TCP/process evidence is separate.

[Architecture](docs/ARCHITECTURE.md) · [Runbook](docs/RUNBOOK.md) · [Validation](docs/VALIDATION.md) · [Interview guide](docs/INTERVIEW.md) · [Provenance](docs/PROVENANCE.md)
