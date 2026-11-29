# Architecture

## Processes and transport

The controller serves the UI/API, owns three executable child handles, locks its workspace Bolt database and runs six directional TCP proxies. Every node has its own Raft transport listener, HTTP listener, Bolt log/stable store, file snapshot store and deterministic state machine. The durable configuration binds addresses and a random cluster identity.

HashiCorp `NetworkTransport` uses a custom `StreamLayer`: n1 dialing n2 connects to the n1→n2 proxy, which forwards bytes to n2's real Raft listener. Blocking closes both sides of existing connections and refuses new ones. It does not modify RPCs or substitute a simulated queue. Isolating a node blocks four routes. HTTP inspection remains reachable, separating the control plane from the replication fault.

Only n1 bootstraps the original fixed three-voter configuration when its store has no Raft state. Normal restart reloads logs/snapshots. Replacing a lost voter with an empty store is unsupported. Never remove one node's files and restart it into an existing experiment; use a new whole workspace.

## Commands and acknowledgement

All six fields are required: `session`, `id`, `op`, `key`, `expected`, `value`. JSON duplicate/unknown members, nulls, fractional/overflow versions, trailing documents and invalid identifiers are rejected. Values are at most 128 printable ASCII characters; keys are at most 32 characters.

The node admits eight outstanding operations and requires the target to report leader before enqueueing. It calls `Raft.Apply`; `outcome: committed` is sent only after the future succeeds and the FSM returns its result. The result can still be a version conflict, reused-ID conflict or capacity refusal. Committing an operation is not the same as accepting its requested write.

The FSM binds `(session, id)` to the full command and first logical result. An exact retry returns that original value/version/index, including after later writes or restart. A different command with the same identity returns `id_conflict`. A stale CAS records its conflict without changing the register. SHA-256 links connect first logical receipts; they detect changes in a trusted-file workflow, not an adversary capable of replacing the complete chain.

A new logged read is replicated and observes the value at that committed position. Retrying its identity returns its original observation. Inspection GETs are separately sampled and can be stale; neither the status panel nor export is a linearizable multi-node snapshot.

Lost replies, Apply deadline errors and leadership loss are classified conservatively as **unknown**: an enqueued command may take effect. The dialog retains the exact command for retry. The local fault header `X-Lab-Drop-Reply` closes a real HTTP connection after Apply succeeds to exercise that boundary. No exactly-once delivery claim is made.

## Durable state and snapshots

`raft-boltdb/v2` persists each node's Raft log and stable metadata. The FSM reconstructs from a validated file snapshot and later committed commands. Snapshot creation copies maps/receipts under a read lock into an owned byte buffer. Restore decodes temporary state and independently replays every receipt before replacing live state. Values, hashes, order, nonzero terms and the projection must agree.

Automatic snapshots are eligible after 64 entries on a 30-second check interval; the operator can request one. Three snapshots and eight trailing physical log entries are retained. A follower behind the leader's compacted prefix receives an actual InstallSnapshot stream. It may retain old physical log entries below its installed snapshot; the UI labels snapshot coverage separately.

The controller writes an attempt before contacting a node and records the observed reply afterward. On restart, unfinished attempts become unknown. This audit is diagnostic; node receipts determine effects. The controller database binds its configuration hash and its file lock prevents simultaneous ownership.

## Lifecycle and limits

Every child has a dedicated stdin pipe held by its parent. Parent exit closes the pipe, causing node HTTP/Raft/store shutdown. Normal controller shutdown first closes those pipes, then kills only still-running owned handles after a bound. Proxy shutdown closes owned sockets and joins forwarding goroutines. No external PID search/service termination is used.

Port reservations are released before children bind. A racing binder can cause startup failure; it is not commandeered. Node HTTP waits up to two seconds for a result, but an admission slot remains held until its future actually resolves. The controller client is bounded to 3.5 seconds. RPC timeout is 500 ms; heartbeat/election/leader-lease settings are 400/700/200 ms. These are lab settings, not measured latency promises.

Limits include 2,048 receipts, 128 registers, 4,096 controller attempts, 8 KiB command requests and 4 MiB snapshot parsing. The UI shows the latest 80 attempts/six receipts; exports keep the full bounded inventories. Diagnostic stderr files may grow while faults remain active. This is not a total process-memory, OS-cache or disk cap.

## Trust

HTTP checks exact loopback Host, same-origin requests and an internal cluster identity. That identity avoids accidental cross-workspace traffic; it is not secret authentication. Raft transport is plaintext and unauthenticated. Local hostile peers, concurrent filesystem modification, dynamic membership, corruption repair, real multi-host timing, power loss and production availability guarantees are outside scope.
