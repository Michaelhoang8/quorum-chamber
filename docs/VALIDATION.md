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

Frontend tests execute actual functions with host-side DOM/request doubles; they are not browser recordings.

## Actual browser review

The root reviewer operated the live app through CUA and inspected all eleven saved JPEGs. Desktop requested viewport was 1280×720; mobile was 390×844 with a 375 px document/client width and no page-level overflow. Local Spline Sans loaded; no console errors or warnings were observed. [Image hashes, dimensions and workflows](validation/screenshots.json).

The review persisted n3's snapshot at index 16, isolated n1, observed n3's term-3 majority leadership and retried a command rejected by n1 onto n3. A separate `qa.retry` command lost its reply after commit; an exact retry returned version 1/original index 19. The register view showed the isolated node lagging, then convergence after all six routes healed. The reviewer killed n1 (PID 1832), restarted it with existing files (PID 23784), and issued a logged read at index 21. The final export contains 16 receipts and 24 attempts, with all replicas agreeing.

The native [browser download](validation/browser-study.json) is retained byte-for-byte. [verify_browser.py](../scripts/verify_browser.py) independently replays all three states, checks the exact downloaded hash, binds successful responses to immutable receipts and checks these prescribed browser actions. [Oracle result](validation/browser-oracle.json) · [Source-bound review metadata](validation/browser-review.json). This browser workflow is separate from the larger automated 99-receipt failure study.

## Reproduce

Use the README commands. CI targets Ubuntu 24.04 and Windows 2025 with Go 1.27.4, Python 3.13 and Node 22. It verifies modules, runs tests, builds and executes the actual disposable process/TCP study; Linux also runs Go's race detector. Remote CI status is determined by the published workflow, not inferred from local execution.

No machine is power-cycled, disks damaged or production services contacted. The oracle is tailored to this history, not a general model checker or formal consensus proof. Hash chains detect changes in a trusted-file workflow; they do not authenticate an adversarially replaced study.
