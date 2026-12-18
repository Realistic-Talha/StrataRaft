# StrataRaft

*A cross-domain consensus lab: a full reproduction of CD-Raft against its baselines, and LeaseRaft, our lease-based extension.*

PDC semester project (Air University): a reproduction of
**CD-Raft: Reducing the Latency of Distributed Consensus in Cross-Domain Sites**
(Wang, Cheng, Dong, Xu, arXiv:2603.10555, 2026), compared against all of the
paper's baselines (**Raft, PigPaxos, Mencius, GeoLM** and the FR ablation),
plus our own improvement, **LeaseRaft**.

Results and analysis: [REPORT.md](REPORT.md). All tables and charts are generated in
[results/TABLES.md](results/TABLES.md).

## What is implemented

One Go code base runs seven protocols as real, separate server processes that
talk over TCP (9 servers, 3 per city):

| Protocol | What it is |
|---|---|
| `raft`   | Classic Raft: all 9 servers form one group; leader fixed in Beijing, as in the paper. |
| `pigpaxos` | PigPaxos: Raft where the leader reaches each other city through one randomly chosen relay that aggregates the replies (`pigpaxos.go`). |
| `mencius` | Mencius: every server leads its own round-robin log slots; idle servers skip, dead servers are revoked with Paxos; linearizable quorum reads (`mencius.go`). |
| `geolm`  | GeoLM: Raft whose leader is placed in the latency-optimal city by a Raft latency model. |
| `fr`     | CD-Raft with **Fast Return** only (Global Leader fixed where Raft's leader is), the paper's ablation. |
| `cdraft` | Full CD-Raft: Domain Leaders + Global Leader, Fast Return, **Optimal Global Leader Position** from the paper's latency model (Eqs. 1-4). |
| `praft`  | **LeaseRaft (ours).** CD-Raft + linearizable **lease-based local reads** at Domain Leaders + **write intents** + a joint placement model that picks the GL domain *and* the set of lease domains. |

LeaseRaft was called P-Raft in earlier drafts; its command-line id is still `praft` (for example `-protocols praft`), and its results are in folders named `*_praft`.

Everything the paper describes is there: in-domain Raft (election, replication,
check-quorum), the global layer (Global Leader election needing N-1 Domain
Leaders, the "majority of the GL domain + majority of one other domain"
commit rule), Fast Return answered by the client's own Domain Leader, and the
GL read path, plus the paper's **periodic Global Leader placement** (Section
III-E): the GL measures the inter-domain RTTs (pings between Domain Leaders)
and each domain's read/write rate, re-evaluates the latency model every
Tp = 100 x cross-domain RTT, and migrates leadership (Raft-style leadership
transfer) when another position is more than 10% better.

**Durability.** Every server keeps a write-ahead log (CRC-checked records) and
its terms/votes on disk, and fsyncs them before it acknowledges anything
(group commit: one fsync per batch of messages). A killed server restarts from
its disk and catches up. Data goes to `%TEMP%\cdraft-data` (put it on an SSD;
`-data none` keeps everything in memory, which is unsafe on a full crash, and
the `crash` experiment shows that).

Wide-area delays are emulated in the transport (`internal/transport`): a message
from site *s* to site *d* is held for RTT(s,d)/2 before it is written to the
socket (FIFO per link, half-normal jitter σ = 0.5 ms). The Windows timer
resolution is raised to 1 ms and sleep overshoot is compensated.

The load generator (`internal/client`) follows YCSB: scrambled Zipfian keys
(θ = 0.99, YCSB's exact generator), 16-byte keys, 1 KB values, workloads
Load / A / B / C, one client process per domain.

## Build and run (Windows, Go ≥ 1.22)

```powershell
go build -o bin/cdraft.exe ./cmd/cdraft
```

Print the placement decisions of the latency models:

```powershell
./bin/cdraft.exe model
```

Run every experiment (about 2.5 hours for all 7 protocols on a quiet, plugged-in machine; 3 repetitions per point, the median is reported):

```powershell
./bin/cdraft.exe bench -exp overall,dist,topo,domains,readratio,adaptive -dur 10s -reps 3 -out results
```

```powershell
./bin/cdraft.exe bench -exp fault,crash,lincheck -dur 10s -reps 1 -out results
```

The same full-cluster crash with persistence switched off (to show what it protects against):

```powershell
./bin/cdraft.exe bench -exp crash -dur 10s -reps 1 -data none -out results_nodurable
```

Build the tables and SVG charts (`results/TABLES.md`, `results/charts/`):

```powershell
./bin/cdraft.exe report -dir results
```

Experiments: `overall` (paper Fig. 8), `dist` (Fig. 9), `topo` (Fig. 10),
`domains` (Fig. 11), `adaptive` (paper III-E: clients move from Beijing to
Guangzhou mid-run), `readratio` (ours), `fault` (single failures; the killed
servers restart from disk 2 s later), `crash` (all 9 servers killed at once,
restarted 1 s later), `lincheck` (100 hot keys, every history checked).
Useful flags: `-protocols raft,cdraft`, `-threads 8`, `-dur 10s`, `-reps 3`,
`-data <dir>|none`.

Tests (WAL recovery incl. a torn final record; the linearizability checker):

```powershell
go test ./...
```

Each run directory under `results/` keeps the generated `cluster.json`, every
server's log and every client's raw latency samples.

## Layout

```
cmd/cdraft/            CLI: node | client | bench | model | report | lincheck
internal/node/         the replicas: node.go (Raft, GeoLM, FR, CD-Raft, LeaseRaft), pigpaxos.go,
                       mencius.go, adaptive.go (online placement)
internal/storage/      write-ahead log + hard state, crash recovery
internal/transport/    TCP + emulated WAN delays
internal/placement/    latency models (paper Eqs. 1-4, and the LeaseRaft extension)
internal/client/       YCSB-style closed-loop load generator
internal/bench/        orchestrator: processes, faults, aggregation, experiment definitions
internal/config/       cluster description shared by all processes
```
