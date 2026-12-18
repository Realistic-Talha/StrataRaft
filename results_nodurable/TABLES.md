# Generated result tables

All latencies in ms; every number is the median of the repetitions. Δ columns are relative changes (negative = lower latency).

## Linearizability check

| Run | reads | writes | stale | future | phantom |
|---|---|---|---|---|---|
| crash_all_cdraft (persistence OFF) | 6542 | 6563 | 902 | 0 | 0 |
| crash_all_fr (persistence OFF) | 6268 | 6219 | 829 | 0 | 0 |
| crash_all_praft (persistence OFF) | 7681 | 7698 | 949 | 0 | 0 |
| crash_all_raft (persistence OFF) | 5577 | 5550 | 806 | 0 | 0 |
| crash_all_cdraft (persistence OFF) | 6542 | 6563 | 902 | 0 | 0 |
| crash_all_fr (persistence OFF) | 6268 | 6219 | 829 | 0 | 0 |
| crash_all_praft (persistence OFF) | 7681 | 7698 | 949 | 0 | 0 |
| crash_all_raft (persistence OFF) | 5577 | 5550 | 806 | 0 | 0 |

## Full-cluster crash: all 9 servers killed, restarted 1 s later from disk

| Protocol | WAL replay per server (ms) | catch-up after restart (ms) | outage (s) |
|---|---|---|---|
| Raft | - | - | 0.9 |
| FR | - | - | 0.9 |
| CD-Raft | - | - | 0.9 |
| LeaseRaft (ours) | - | - | 0.9 |

