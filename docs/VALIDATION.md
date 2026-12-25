# Validation

On 29 November 2026 the Windows host executed the real Go runtime and retained [failure-study.json](validation/failure-study.json). **Ten process/transport/HTTP checks** captured 11 stages, ending with 99 logical receipts on three replicas and 121 controller attempts. Commands/faults are fictional fixtures, not production traffic.

| Experiment | Checked outcome |
| --- | --- |
| Initial write | Three distinct PIDs expose the same committed register. |
| Malformed HTTP | Duplicate/null/missing commands, trailing JSON and wrong Host/Origin fail before audit creation. |
| Twelve concurrent CAS requests | One write and eleven immutable version conflicts. |
| Twelve exact retries | One original read receipt and shared original index. |
| Lost reply | Connection closes after commit; exact retry resolves the saved result once. |
| Minority isolation | Four directed links close; majority elects/writes; minority request has no receipt. |
| Partition heal | Logical receipts converge without applying the minority proposal. |
| Leader kill/restart | Majority progresses; restarted node rejoins existing files with a new PID. |
| Snapshot catch-up | Leader compacts beyond stopped follower; restarted follower installs a snapshot and exact state. |
| Full restart | Controller kill closes child pipes/listeners; three new PIDs recover receipts and retries. |

Audit records contain fault start/finish times and observed durations. Stage observations are sampled, not synchronized packet captures. Timing depends on this host; no performance threshold, physical multi-host availability or power-loss claim follows.

## Independent verification

[verify.py](../scripts/verify.py) imports no Go implementation. It requires exact stage/source inventories and prescribed command identities/payloads, sequential CAS/read results, receipt hashes, register projections, three-replica agreement, response/receipt equality and completed-before-started ordering. Unknown operations may have committed. [Result](validation/independent-oracle.json).

Ten Python tests include the valid study and mutations for missing stages/source inventory, forged registers, omitted receipts, false retry responses, a misclassified lost reply, absent snapshot installation, fake partitions and unchanged process IDs. Eight Go tests cover CAS/read identities, snapshot ownership/replay, malformed JSON, capacity, concurrent views/snapshots and real TCP cutting. Ten Node tests comprise four frontend async/retry tests and six retained Paxos tests, including 500 adversarial simulated schedules. The original Python static-server test remains under `legacy/`.

## A recorded session

[browser-study.json](validation/browser-study.json) is a report saved from the page after a real session: one program was packed into a summary, another was cut off and later shut down and restarted, and one answer was lost on purpose and asked for again. It holds 16 changes and 24 attempts, and all three programs agree at the end. [verify_browser.py](../scripts/verify_browser.py) checks the file's hash, replays all three copies and matches every answer to its record. [Result](validation/browser-oracle.json).

## Reproduce

Use the README commands. CI targets Ubuntu 24.04 and Windows 2025 with Go 1.27.4, Python 3.13 and Node 22. It verifies modules, runs tests, builds and executes the actual disposable process/TCP study; Linux also runs Go's race detector. Remote CI status is determined by the published workflow, not inferred from local execution.

No machine is power-cycled, disks damaged or production services contacted. The oracle is tailored to this history, not a general model checker or formal consensus proof. Hash chains detect changes in a trusted-file workflow; they do not authenticate an adversarially replaced study.
