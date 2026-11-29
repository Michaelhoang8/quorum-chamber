# Local runbook

Build and start an empty workspace using the README commands. It owns `cluster.json`, `controller.db`, diagnostic logs and n1/n2/n3 Raft directories. Keep the terminal open. Another controller on the same workspace fails on the exclusive Bolt lock. If a retained port belongs to another service, choose a new workspace rather than stopping that service.

## Resolve a lost reply

1. Open **Propose command** and select the observed leader.
2. Enter a register's expected version/new value and check **Drop the reply after commit**.
3. Submit. The connection closes after commitment; the UI shows an unknown outcome.
4. Keep the session, request ID and payload. Retarget the observed leader if necessary and select **Retry exact command**.
5. The response returns the original index with `duplicate: true`; the logical receipt exists once.

The retry does not drop its own reply. A new request ID is a new operation and should not be used to resolve an unknown earlier request.

## Isolate and recover

Select the current leader and **Isolate replica**. Its four replication routes close while HTTP inspection remains available. The other two replicas can elect a leader. An isolated node can briefly still report leader; a request then can end unknown as leadership is lost. Submit a command to the majority leader, inspect Transport/Attempt journal, and **Heal all links**. Check final receipts/register versions instead of treating one sampled role badge as a cluster-wide fact.

**Kill process** terminates only a child launched by this controller. **Restart process** reuses its files with a new PID; duplicate starts are refused. For the reproducible snapshot drill, run `python scripts/validate.py --output .runtime/fresh-study.json`: it stops a follower, commits 80 checkpoint revisions, forces compaction past that follower and checks its installed snapshot plus recovered state.

## Export and stop

Export study downloads actual independently sampled node states, physical log tails, snapshots, counters and attempts. Wait for receipt agreement before using it as a convergence observation. The retained-study oracle requires its prescribed commands/stages; it is not a universal checker for arbitrary UI exports.

Ctrl+C stops the controller and owned children. The automated forced-parent-kill drill checks all child HTTP/Raft listeners close before restart. Preserve the whole workspace to continue. Never manually delete a single node store or edit its membership. Process termination evidence does not establish power-loss, disk-full or corrupted-storage behavior.
