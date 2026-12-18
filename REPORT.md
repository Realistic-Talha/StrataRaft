# CD-Raft: reproduction, comparison with the paper's baselines, and LeaseRaft (our improvement)

PDC semester project. Muhammad Talha Rana (231632), Saif Ur-Rehman (231575), Abdullah Khan (231650).
Paper: Y. Wang, Z. Cheng, Y. Dong, Z. Xu, *CD-Raft: Reducing the Latency of Distributed Consensus in
Cross-Domain Sites*, arXiv:2603.10555, 2026.

## Summary

* **A complete implementation, not a simulation.** Every server and client is a separate OS process
  talking over TCP. Every server writes its log to disk (write-ahead log, fsync before acknowledging) and
  recovers from it after a crash. The Global Leader re-evaluates the paper's placement model online and
  migrates leadership when the workload moves (paper III-E). The only emulated part is the wide-area
  delay between cities (Section 2).
* **All of the paper's baselines.** Raft, **PigPaxos**, **Mencius**, **GeoLM** and the FR ablation run
  in the same code base, on the same storage and network as CD-Raft (Section 1.5).
* **Reproduction.** On the balanced workload (YCSB A), CD-Raft's average and P99 latency are lower than
  each baseline's by:

  | CD-Raft vs | Raft | PigPaxos | Mencius | GeoLM | **paper (vs all four)** |
  |---|---|---|---|---|---|
  | in memory | -32% / -41% | -37% / -50% | -36% / -40% | -28% / -46% | **-25-33% / -42-52%** |
  | fsync on every server | -27% / -39% | -29% / -45% | -28% / -34% | -19% / -30% | |

  On write-only (Load), in memory: -34% to -45% average and -39% to -54% P99 against the four
  baselines; the paper reports -34-41% / -42-52%. The paper's other findings also hold:
  * Fast Return alone (FR) gives most of the gain.
  * PigPaxos performs like Raft.
  * Without writes, GeoLM is as fast as CD-Raft.
  * CD-Raft's advantage over Raft grows with the number of domains.

  Writing to disk adds a few ms to every protocol, which narrows the relative gaps (Section 3.1).
* **Online placement (paper III-E).** When 80% of the clients move from Beijing to Guangzhou mid-run:
  * Static CD-Raft's average latency rises from 20 to 32 ms.
  * Adaptive CD-Raft migrates its Global Leader within about 1.5 s (the handover itself takes 88 ms)
    and returns to 20 ms.
* **LeaseRaft (our improvement)** adds linearizable lease-based local reads at Domain Leaders, write intents,
  and a placement model that also chooses which domains get leases. Compared with CD-Raft:
  * Average latency is lower by **17% on YCSB A, 81% on B and 95% on C**.
  * Read-only throughput is **2.3×** higher.
  * On write-only workloads the model grants no leases, so LeaseRaft performs like CD-Raft.
  * **The cost:** on mixed workloads its P99 is about 30% *higher* than CD-Raft's (but 20-30% below Raft's).
    It also pauses briefly when a lease holder or the Global Leader fails.
* **Correctness.** A linearizability checker (stale, future and phantom reads) found **zero violations**
  in all 44 recorded histories with persistence on (**667,993 operations**, all 7 protocols). These cover:
  * contention tests;
  * every single-server and whole-domain failure;
  * a crash of all 9 servers at once.

  With persistence switched off, the same full-cluster crash produces **800-950 stale reads** in every
  protocol. Our tests also found and fixed real bugs, including Raft stale reads after a crash and a Raft
  election livelock (Section 5.4).
* **Failures.** Every protocol keeps serving or recovers within 0.4-1.8 s of a single failure (as clients see it):
  * Losing a follower costs nothing.
    * Losing the leader, or its whole domain, costs 0.6-1.8 s as seen by clients. The election itself
    takes 0.3-0.9 s; the rest is client retry timeouts.
  * In CD-Raft, losing a non-leader domain causes **no outage at all**, as the paper argues.
  * Killed servers restart from disk: replaying the log takes 10-130 ms, catching up 0.03-0.5 s.


## 1. What we built

A replicated key-value store in Go. Every protocol runs as 9 server processes (3 per city) on the same
transport and storage layers:

| | Commit rule | Who answers a write | Reads | Leader position |
|---|---|---|---|---|
| **Raft** | majority of all 9 servers | leader, after commit | leader (ReadIndex) | fixed: Beijing (paper IV-B) |
| **PigPaxos** | as Raft; the leader talks to each other city through one relay | leader, after commit | leader | fixed: Beijing |
| **Mencius** | per slot: majority of all 9; slots execute in order | the server the client contacted (its own city) | any server, per-key quorum read-index | none: every server leads its own slots |
| **GeoLM** | as Raft | leader, after commit | leader | latency-optimal city (Raft latency model) |
| **FR** | majority of GL domain + majority of 1 other domain | Fast Return (DL of client's domain) | Global Leader | fixed like Raft (paper's ablation) |
| **CD-Raft** | same as FR | Fast Return | Global Leader | latency model, Eqs. 1-4, re-evaluated online |
| **LeaseRaft (ours)** | CD-Raft rule **+ every valid lease holder knows the write** | Fast Return | **local Domain Leader if it holds a lease**, else GL | joint model: GL domain **and** lease set, re-evaluated online |

### 1.1 CD-Raft as implemented (paper Section III)
* **Two levels.** Each domain runs Raft internally (election with Pre-Vote, log replication, check-quorum)
  and elects a Domain Leader (DL). One DL is the Global Leader (GL). The GL replicates its
  log to the other DLs; each DL replicates it inside its domain.
* **Commit.** An entry is committed once it is on a majority of the GL's domain *and* on a
  majority of one other domain (DLs report their in-domain majority index to the GL).
* **Fast Return.** A client in domain B sends its write to the GL. The GL appends it and sends it
  to every DL at once. As soon as the GL's own domain has a majority, the GL tells the DLs ("GLMaj").
  DL_B answers the client when B has a majority *and* GLMaj covers the entry. That is one
  cross-domain round trip (client to GL, then GL to DL_B). A client in the GL's domain is answered
  by the GL after one round trip to the nearest other domain.
* **Global Leader election.** When the GL is silent, a DL asks the other DLs for votes. It needs
  N-1 DLs (itself included) and an up-to-date log, as in the paper (III-C). The new GL commits
  a no-op in its term.
* **Reads.** Served by the GL. The paper sets the read index to the GL's in-domain commit index
  and waits until it is applied. We use the per-key version of the same rule: a read of key *k*
  waits only for the newest log entry for *k*. Fast Return can acknowledge a write before the
  GL has committed it, so this wait is needed for linearizability, but it only has to cover the
  key being read.
* **Placement.** `internal/placement` implements Eqs. 1-4 literally (one-way latency
  l_ij = RTT/2, W_i/R_i = write/read share of domain i) and picks argmin_z L_s(z).

### 1.2 Online placement (paper III-E)
`internal/node/adaptive.go`. This only applies to CD-Raft and LeaseRaft; Raft and FR keep a fixed leader.
* **Measuring.**
  * Every DL pings the other DLs every 200 ms and keeps a moving average of each RTT. It reports
    this row of the RTT matrix to the GL with every replication reply.
  * The GL counts writes by the domain they came from (`Entry.Origin`), and reads it serves by the
    client's domain.
  * LeaseRaft lease holders report how many reads they served locally.
* **Deciding.**
  * Every **Tp = 100 × the cross-domain RTT** (2.4 s here, the paper's choice), the GL evaluates the
    model on the measured l_ij, W_i and R_i of the last window.
  * If another GL position is better by more than 10% (hysteresis against flapping), it migrates.
  * LeaseRaft evaluates its joint model. If only the best lease set changed, it just changes the lease
    set and keeps the leader.
* **Migrating** (the Raft leadership-transfer pattern):
  1. The GL stops ordering new writes. It holds them and grants no new leases.
  2. It waits until the target DL has the whole log.
  3. It sends `TimeoutNow`. The target starts a global election at once, and the old GL steps down
     and votes for it.
  4. The held writes are forwarded to the new GL.

  In LeaseRaft, the old GL also hands over its lease table, so the new GL need not wait for old leases
  to expire. If the transfer does not finish within 2 s, the GL stays leader.

### 1.3 Durability and crash recovery
`internal/storage`.
* Each server has a write-ahead log of CRC-checked records (entries, plus truncation markers when a
  new leader overwrites a suffix). A torn record at the end, from a crash in mid-write, is cut off on
  recovery.
* Terms and votes are kept in a separate file, replaced atomically (write temp, fsync, rename).
* **Group commit.** The server processes a batch of up to 128 messages, appends to the log, and
  fsyncs once. Only then does it release the messages that promise something about its disk state:
  acknowledgements, votes, client replies, receipt notices.
* As the Raft thesis allows (§10.2.1), a leader sends new entries to followers *before* its own
  fsync, but counts itself in a majority only up to its durable index.
* A restarted server replays its log, rejoins as a follower and is brought up to date by its leader
  (with the usual conflict-term back-off).
* Disk: data goes to the laptop's NVMe SSD (fsync median 0.98 ms, P99 2.7 ms). We measured the HDD at
  33 ms per fsync, which is unusable for consensus.

### 1.4 LeaseRaft: our improvement
**Problem (from our proposal).** In CD-Raft every read from outside the GL's domain pays a
cross-domain round trip, and the paper's own Fig. 8c shows that reads gain least
(15-19%). Most real workloads are read-heavy (YCSB B: 95%, C: 100% reads).

**Idea 1: read leases at Domain Leaders.** The GL grants a time-bounded *read lease* to the DL
of selected domains. A lease holder answers reads from its own replica, with no cross-domain
traffic. To keep reads **linearizable**, LeaseRaft adds one condition to both the commit rule and
Fast Return: *an entry may be committed or acknowledged only when every valid lease holder
knows about it.* A holder that knows about a pending write to *k* delays reads of *k* until
that write is applied. Any write that a client has already seen acknowledged, or that any
other replica has already applied, is therefore visible to every lease holder.

**Idea 2: write intents.** If "knows" meant "has the entry in its log", a write from domain B
would need the path B → GL → C → B (C a holder). Instead, the client's own DL sends a
small **intent** (key + request id) to every holder at the same moment it forwards the write
to the GL. The holder records the intent, blocks reads of that key, and acknowledges. So
"knows" costs one round trip B ↔ C, run in parallel with B ↔ GL:

    write latency (client in i != z) = max( 2*l_iz , max_{c in S, c != i} 2*l_ic )
    write latency (client in z)      = max( 2*min_j l_zj , max_{c in S} 2*l_zc )
    read latency                     = 0 if i in S or i = z, else 2*l_iz

**Idea 3: joint placement.** Leases make reads cheaper and writes (a little) dearer, so
whether they pay off depends on the workload. We extend the paper's latency model with the
formulas above and choose the GL domain z **and** the lease set S together
(`placement.BestPRaft`, all z and all 2^(N-1) subsets). For a write-only load the model picks
S = ∅, so LeaseRaft *is* CD-Raft. For read-heavy loads it leases every domain. With online
placement (1.2) the lease set follows the workload at run time.

**Safety details.**
* **Lease timing.** A holder's lease ends at `sendTime(request) + duration - 10 ms`; the GL's view
  of it ends at `grantTime + duration`. So the GL always believes a lease lasts at least as long as
  the holder does. A new GL waits one lease duration before committing, because old leases may
  still be valid. The exception is a leadership transfer, which hands over the lease table.
* **Granting.** The GL grants a lease only to a DL it has already sent its whole log to. Links are
  FIFO, so the holder has every earlier entry before its lease starts.
* **Intents are bounded in time.**
  * The GL refuses to order a write announced more than 3 s ago.
  * It counts intent acknowledgements only for 6 s.
  * Holders forget intents after 9 s.
  * A read blocked by an intent that never became a log entry (for example, because the GL died) is
    forwarded to the GL after 1 s, which is always safe.
* **Only lease holders wait on intents.** The GL orders every write itself, so any acknowledged write
  is already in its log.
* **No starvation.** A read waits only for the intents and entries that existed when it *arrived*,
  so a stream of new writes cannot starve it.

**Cost.** (1) Writes wait for the farthest lease holder. The model keeps leases only where
the read savings are larger. (2) When a lease holder dies, writes stall until its lease
expires (1 s here). Section 5 measures this.

### 1.5 The other baselines (paper Section IV-B)
The paper names these baselines but does not say how it configured them, so each follows its own paper.
All three keep Raft's (or Paxos') safety; what differs is who talks to whom.

**PigPaxos** (Charapko et al., SIGMOD'21), `internal/node/pigpaxos.go`.
* Raft with relay-based communication. Instead of messaging every follower, the leader packs a city's
  AppendEntries into one message to a **relay**: a server of that city chosen at random for every message,
  as in PigPaxos.
* The relay hands each part to its addressee and collects the replies. Each replier still fsyncs before
  answering. The relay returns all replies together, or whatever has arrived after 20 ms.
* The leader processes the replies exactly as in Raft. So commit and safety are Raft's; only the message
  pattern changes, to one cross-domain message each way per city.
* PigPaxos targets leader throughput, not latency. The relay hop and the wait for the slowest server in
  the city make it slightly slower than Raft, matching the paper's remark that the two perform "very
  similarly".

**Mencius** (Mao et al., OSDI'08), `internal/node/mencius.go`: a separate replica implementation.
* **Slots.** Log slot *i* is coordinated by server *i mod 9*, so every server is a leader and clients use
  the servers of their own city.
* **Writes.** A server proposes a client's write in its next own slot. A majority of acceptances
  (fsynced) chooses it.
* **Skipping.** A server that sees a proposal for slot *k* gives up all of its own unused slots below *k*
  (no-ops, learned at once).
* **Execution.** Slots execute in order, so a write waits for its majority and for the farthest server's
  skip. That is Mencius' known WAN behaviour.
* **Failures.** A server silent for 800 ms is **revoked**: the live server with the lowest id runs Paxos
  with a higher ballot (phase 1 and 2) on the dead server's unfinished slots, in blocks ahead of the
  execution point.
* **Reads.** Original Mencius orders reads in the log like writes, which makes them as slow as writes.
  The paper's Mencius read latencies are close to Raft's, so its prototype must serve reads without a log
  slot. We use a per-key quorum read-index:
  1. Ask every server for the highest slot in which it accepted a write of the key.
  2. With a majority of answers, wait until that slot has executed locally, then answer.

  This is linearizable, because any completed write was accepted by a majority. It costs one round trip
  to the nearest majority.
* **Limitation.** A Mencius server cannot restart from disk; rejoining needs state transfer, which we did
  not implement. So in the failure tests its failures are permanent (exercising revocation), and it is not
  part of the full-crash test.

**GeoLM** (Xu et al., INFOCOM'25): Raft whose leader is placed by a latency model (`placement.BestGeoLM`).
* The model prices a write from city *i* at RTT(i, leader) plus the leader's quorum round trip (to the
  nearest cities that complete a majority), and a read at RTT(i, leader).
* It picks the city with the lowest weighted total. That is SH for the balanced mix, and BJ, SH or GZ for
  BJ80, SH80 or GZ80.
* GeoLM can also move the leader at run time. The paper's workloads are fixed, so the placement is
  computed once at start (we demonstrate online migration with CD-Raft, Section 3.5).
* As the paper notes, its writes still pay two cross-domain round trips.

## 2. Experimental setup (and how it differs from the paper)

| | Paper | Us |
|---|---|---|
| Machines | Huawei Cloud, 4 cities, 3 servers + 1 client node per city | one laptop (8 cores), 3 server processes + 1 client process per "domain" |
| Network | real WAN | real TCP on localhost; inter-domain one-way delay RTT/2 injected per message (FIFO), jitter σ = 0.5 ms |
| RTTs | not published | **calibrated from the paper's own Raft bars** (Section 2.1) |
| Storage | RocksDB on SSD | own write-ahead log, fsync on NVMe SSD, in-memory map as the state machine (Section 1.3); Fig. 8 also repeated fully in memory |
| Messaging | gRPC/protobuf | Go `encoding/gob` over TCP |
| Baselines | Raft, PigPaxos, Mencius, GeoLM, FR (framework not stated) | all five implemented in our code base (Section 1.5); 9 servers, same storage and network for every protocol |
| Workload | YCSB Load/A/B/C, Zipf, 16 B keys, 1 KB values, 1 M records, 1 M ops per client | same generator (YCSB ScrambledZipfian), 16 B keys, 1 KB values, 100 k records, closed loop, 8 threads/client, 10 s measured after 2 s warm-up |
| Averaging | equal ops per client | each site's samples weighted by its client share (equal, or 8:1:1) |
| Repetitions | not stated | 3 per point, the median is reported |

### 2.1 Calibrating the network from the paper
The paper does not publish its inter-city RTTs, so we recovered them from its own Raft
results. Raft's leader is in Beijing, so a Raft read from city X costs ≈ RTT(X, BJ) + a fixed
overhead *b*. Fig. 9c gives Raft's read latency with 80% of the requests in one city:
SH80 ≈ 26 ms, BJ80 ≈ 9 ms, GZ80 ≈ 32 ms:

    0.8 r_SH + 0.1 r_GZ + b = 26
    0.1 r_SH + 0.1 r_GZ + b =  9     =>  r_SH ≈ 24 ms, r_GZ ≈ 33 ms, b ≈ 3 ms
    0.1 r_SH + 0.8 r_GZ + b = 32

These values check out against the paper's other figures:
* Fig. 8c: predicted Raft read 22.4 ms, paper ≈ 22 ms.
* Fig. 9b (Raft write): consistent with the same RTTs, with a write overhead of ≈ 7 ms.
* FR's write latency (≈ 34 ms) and CD-Raft's (≈ 29 ms, GL in SH) give RTT(SH, GZ) ≈ 21-27 ms, so we
  use 24 ms.
* Figs. 10 and 11 give Guiyang: BJ-GY ≈ 34, SH-GY ≈ 28, GZ-GY ≈ 18 ms.

| RTT (ms) | BJ | SH | GZ | GY |
|---|---|---|---|---|
| **BJ** | 0.5 | 24 | 33 | 34 |
| **SH** | 24 | 0.5 | 24 | 28 |
| **GZ** | 33 | 24 | 0.5 | 18 |
| **GY** | 34 | 28 | 18 | 0.5 |

### 2.2 Emulation accuracy
* **Sleep overshoot.** On Windows, `time.Sleep` overshoots by about 0.5 ms on average. With the
  default 15.6 ms timer its P99 overshoot exceeded 40 ms. We raise the system timer resolution to
  1 ms (`timeBeginPeriod`) and subtract the mean overshoot.
* **Intra-domain messages are not delayed.** The real localhost latency, about 0.1 ms, stands in for
  the cloud's 0.5 ms.
* **Host stalls.** The host still has occasional stalls of a few hundred ms that hit every process
  at once. These affect P99, which is why every point is repeated 3 times and the median is reported.

## 3. Reproduction results (paper Figs. 8-11, III-E)

Full tables, including read/write split and throughput: [results/TABLES.md](results/TABLES.md)
(with fsync) and [results_mem/TABLES.md](results_mem/TABLES.md) (Fig. 8 in memory). Every number is the
median of 3 runs. Charts show average latency as bars and P99 as dots, as in the paper. The protocols
appear in the paper's order: Raft, PigPaxos, Mencius, GeoLM, FR, CD-Raft, then LeaseRaft.

### 3.1 Overall, YCSB workloads (Fig. 8)

![](results/charts/overall_all.svg)

Average / P99 latency in ms, with fsync:

| Workload | Raft | PigPaxos | Mencius | GeoLM | FR | CD-Raft |
|---|---|---|---|---|---|---|
| Load (100% write) | 49.1 / 68.4 | 53.0 / 83.9 | 48.9 / 103.3 | 46.5 / 63.6 | 37.5 / 52.4 | **37.3 / 51.5** |
| A (50/50) | 34.8 / 66.3 | 36.0 / 73.7 | 35.4 / 61.6 | 31.4 / 58.0 | 29.0 / 60.8 | **25.4 / 40.4** |
| B (95% read) | 21.4 / 60.5 | 21.4 / 61.5 | 25.7 / 40.8 | 18.8 / 55.1 | 20.6 / 40.4 | **17.7 / 33.7** |
| C (100% read) | 19.6 / 34.6 | 19.6 / 34.7 | 24.8 / 26.9 | 16.8 / 28.8 | 19.5 / 34.6 | **16.6 / 25.8** |

CD-Raft's reduction against each baseline (average / P99):

| Workload | | vs Raft | vs PigPaxos | vs Mencius | vs GeoLM | **paper (vs all four)** |
|---|---|---|---|---|---|---|
| Load | in memory | -39.0% / -42.4% | -44.8% / -54.2% | -33.8% / -39.4% | -35.1% / -40.1% | **-34-41% / -42-52%** |
| | fsync | -24.2% / -24.7% | -29.6% / -38.6% | -23.8% / -50.1% | -19.8% / -19.0% | |
| A | in memory | -31.6% / -40.6% | -36.5% / -50.0% | -35.7% / -40.3% | -27.9% / -45.5% | **-25-33% / -42-52%** |
| | fsync | -26.9% / -39.0% | -29.3% / -45.2% | -28.1% / -34.4% | -19.1% / -30.3% | |
| B | in memory | -17.9% / -48.5% | -18.7% / -50.4% | -35.4% / -26.3% | -3.1% / -39.6% | **-7-20% / -49-53%** |
| | fsync | -17.3% / -44.3% | -17.6% / -45.3% | -31.3% / -17.5% | -6.2% / -38.9% | |
| C | in memory | -15.3% / -25.7% | -15.3% / -25.6% | -34.0% / -15.5% | +0.1% / -0.4% | GeoLM ≈ CD-Raft |

* **The in-memory run matches the paper closely.**
  * On A, CD-Raft is 28-37% faster on average than each of the four baselines (paper: 25-33%) and
    40-50% faster at P99 (paper: 42-52%).
  * On Load it is 34-45% faster on average (paper: 34-41%) and 39-54% at P99 (paper: 42-52%).
  * On C, GeoLM equals CD-Raft, exactly as the paper says.
* **Writes.** On A, in memory, CD-Raft's writes are faster than Raft's by 40%, PigPaxos's by 46% and
  Mencius's by 36% (paper: 39-41% for these three), and than GeoLM's by 38% (paper: 35-36%).
* **Reads.**
  * CD-Raft's reads are 11-13% faster than Raft's and PigPaxos's (paper: 17-19%).
  * Against Mencius the read gap is larger in our runs (-35%, paper -15-17%). Our Mencius read needs a
    majority round trip, about 24 ms from every city. The paper's prototype apparently has a cheaper read
    path that it does not describe.
* **Mencius' strength is its tail.** Its P99 is the lowest of the baselines on B and C, because every
  client talks to its own city and no city is far from a majority. Its weakness is throughput on
  read-heavy loads: about 950 op/s, against 4,500-13,000 for the leader-based protocols. A quorum read
  costs real round trips, while a leader read is local.
* **Fast Return is the main source of CD-Raft's gain.** FR alone gives -34% on Load in memory (paper
  -24-31%). The placement adds the rest, as the paper argues. CD-Raft puts the GL in Shanghai, the
  "middle" city.
* **Why fsync shrinks the relative gains.** A write's latency is the network path plus a few milliseconds
  of disk work, on the leader and on the followers that form the quorum. The disk part is about the same
  for every protocol, so it narrows the *relative* gap while keeping the absolute one. The in-memory run is
  closest to the paper's setting: the paper's absolute latencies show only 3-7 ms of non-network overhead.

![](results/charts/overall_write.svg)
![](results/charts/overall_read.svg)

### 3.2 Client distribution 8-1-1 (Fig. 9)

![](results/charts/dist_all.svg)

| 80% of requests in | Raft | PigPaxos | Mencius | GeoLM (leader) | FR | CD-Raft (GL) | CD-Raft vs Raft |
|---|---|---|---|---|---|---|---|
| BJ | 24.4 | 29.6 | 43.6 | 21.7 (BJ) | 21.8 | 24.7 (BJ) | +1.4% / -19.0% (paper -9.42% / -48.44%) |
| SH | 38.1 | 39.4 | 34.8 | 21.2 (SH) | 28.9 | **20.5** (SH) | -46.3% / -33.3% |
| GZ | 43.7 | 45.1 | 35.3 | 22.9 (GZ) | 34.6 | **21.5** (GZ) | -50.8% / -28.4% |

(average latency in ms; the last column is average / P99)

* **The placement models follow the clients.** CD-Raft and GeoLM both put the leader in the busy city.
  Mencius has no leader to misplace, but every write still waits for skips from the far cities.
* **SH80 and GZ80.** With 80% of requests in Shanghai or Guangzhou, CD-Raft is the fastest of the paper's protocols, and
  it beats Raft by about 50% because Raft's leader is in the wrong place.
* **BJ80.** With 80% in Beijing, where Raft's leader already is, only Fast Return can help. FR, GeoLM and
  CD-Raft then have the same leader placement, and their spread (21.7-24.7 ms) is within run-to-run noise.
  In our two earlier 4-protocol runs of the same point, CD-Raft was 5% and 7% faster than Raft. The paper
  reports a small average gain (-9.42%) here too.

### 3.3 Geographic topology (Fig. 10)

![](results/charts/topo_all.svg)

| Topology | Raft | PigPaxos | Mencius | GeoLM | FR | CD-Raft | CD-Raft vs Raft |
|---|---|---|---|---|---|---|---|
| BJ-SH-GY | 35.3 | 36.8 | 37.2 | 32.9 | 28.5 | **26.7** | -24.4% / -35.7% |
| BJ-SH-GZ | 34.5 | 36.1 | 35.1 | 31.6 | 28.2 | **25.7** | -25.6% / -37.6% |
| BJ-GZ-GY | 42.9 | 47.8 | 41.3 | 31.1 | 33.4 | **26.5** | -38.3% / -43.6% |
| SH-GZ-GY | 35.7 | 34.4 | 32.5 | **27.9** | 28.3 | 33.3 | -6.7% / -42.4% |

(average latency in ms; the last column is average / P99)

* **CD-Raft has the lowest average of the paper's protocols in three of the four topologies.** The gain is largest for BJ-GZ-GY,
  where a Beijing leader is far from both other cities.
* **SH-GZ-GY is an outlier.** CD-Raft's 33.3 ms there is above GeoLM and FR. In our two earlier runs of
  the same point, CD-Raft measured 22.7 and 24.5 ms, lowest both times, so we attribute this one to host
  noise surviving the median. Its P99 (-42% vs Raft) is unaffected.

### 3.4 Number of domains (Fig. 11)

![](results/charts/domains_all.svg)

| Domains | Raft | PigPaxos | Mencius | GeoLM | FR | CD-Raft | CD-Raft vs Raft |
|---|---|---|---|---|---|---|---|
| 2 (BJ-SH) | 26.9 | 29.6 | 31.0 | 26.9 | 22.7 | **22.2** | -17.4% / -21.3% |
| 3 (BJ-SH-GZ) | 36.1 | 38.2 | 41.4 | 32.9 | 28.4 | **25.6** | -29.1% / -37.4% |
| 4 (BJ-SH-GZ-GY) | 43.6 | 45.0 | 44.1 | 35.9 | 33.1 | **30.4** | -30.3% / -31.8% |

* **CD-Raft is the fastest of the paper's protocols at every domain count**, and its advantage over Raft grows with more domains,
  as the paper says. The single-group protocols need a majority of *all* servers, while CD-Raft needs only
  two domains.
* **GeoLM gains more with more cities.** With two cities there is nothing to optimise (its leader stays
  in BJ). With four it is 18% faster than Raft.

### 3.5 Online placement under a workload shift (paper III-E)

Workload A on BJ-SH-GZ:
* 0-12 s: 80% of the client threads in Beijing; the initial placement is made for this.
* 12-24 s: 80% in Guangzhou.

| Protocol | Placement | 0-12 s avg | 12-24 s avg | last 6 s avg | what happened |
|---|---|---|---|---|---|
| CD-Raft | static | 19.7 | 33.6 | 31.8 | GL stays in Beijing |
| CD-Raft | **adaptive** | 19.5 | **22.0** | **19.6** | GL migrated BJ → GZ about 1.5 s after the shift (handover 88 ms) |
| LeaseRaft | static | 19.7 | 27.3 | 27.5 | lease stays in Beijing |
| LeaseRaft | **adaptive** | 18.8 | **21.6** | **20.9** | GL kept in SH; read lease moved BJ → GZ |

![](results/charts/adaptive.svg)

* **CD-Raft migrated.** At its first evaluation after the shift, the GL computed L_s = 42.8k for its
  current position and 27.5k for Guangzhou, and handed over leadership.
* **LeaseRaft only moved its lease.** Its joint model found it cheaper to keep the GL in Shanghai and move
  the read lease to the clients' new city. That is a decision only the extended model can make, and it
  costs no leader change at all.
* With adaptive placement both protocols return to their pre-shift latency. Static placement stays
  60% (CD-Raft) and 30% (LeaseRaft) worse.
* Tp = 2.4 s means a shift is noticed within one or two periods. Each transfer causes a pause of about
  0.1 s, so the 10% hysteresis matters.

### 3.6 Where the reproduction differs, and why
* **Absolute values** are a few ms below the paper's: we have no RocksDB, YCSB or gRPC overhead.
* **Writing to disk narrows the relative gains** (3.1). The in-memory run is the closest match to the
  paper.
* **Mencius' read path is not described in the paper.** Ours is a linearizable per-key quorum
  read-index (Section 1.5). That makes Mencius reads about 5 ms slower than in the paper's runs, which
  is why CD-Raft's read gain against Mencius is larger in our results.
* **The CD-Raft read gain is slightly smaller** (-11-13% vs -17-19% against Raft). Our CD-Raft reads wait
  for in-flight writes to the same key, which adds to the read tail. This is needed for linearizability
  under Fast Return (Section 1.1); the paper does not say how its prototype handles it.
* **We did not run EPaxos (the paper's Fig. 12).**

## 4. Comparison: Raft vs CD-Raft vs LeaseRaft (and the other baselines)

![](results/charts/readratio_avg.svg)

| Workload (BJ-SH-GZ, fsync) | Raft avg / P99 | CD-Raft avg / P99 | **LeaseRaft avg / P99** | LeaseRaft vs Raft | LeaseRaft vs CD-Raft | throughput Raft / CD / P (ops/s) |
|---|---|---|---|---|---|---|
| Load (0% read) | 49.1 / 68.4 | 37.3 / 51.5 | 35.0 / 48.4 | -28.9% / -29.3% | -6.2% / -6.1% | 546 / 646 / 689 |
| A (50% read) | 34.8 / 66.3 | 25.4 / 40.4 | **21.2** / 52.7 | -39.0% / -20.5% | **-16.6%** / +30.5% | 900 / 1009 / 1144 |
| B (95% read) | 21.4 / 60.5 | 17.7 / 33.7 | **3.4** / 42.8 | -84.3% / -29.2% | **-81.0%** / +27.2% | 4900 / 4500 / 7192 |
| C (100% read) | 19.6 / 34.6 | 16.6 / 25.8 | **0.8 / 2.2** | -95.9% / -93.8% | **-95.2% / -91.6%** | 12342 / 13002 / **29712** |

* **LeaseRaft has the lowest average latency of all seven protocols on every workload of Fig. 8.** On A, B
  and C it is well ahead of every one of the paper's baselines.
* **In memory** the picture is the same: LeaseRaft vs CD-Raft is -17.8% on A, -84.8% on B and -95.2% on C.

**The joint placement model at work.** The read-ratio sweep shows when leases are granted:
* At 0% and 25% reads the model grants **no** leases, and LeaseRaft equals CD-Raft (within 2-6%, i.e. noise).
* From 50% reads it leases SH and GZ and moves the GL to BJ. Average latency vs CD-Raft then falls by:

  | Reads | 50% | 75% | 90% | 95% | 99% | 100% |
  |---|---|---|---|---|---|---|
  | LeaseRaft vs CD-Raft, avg | -20% | -46% | -71% | -81% | -92% | -96% |

![](results/charts/readratio_p99.svg)

**The honest trade-off: tail latency.**
* With leases, a write must also reach the farthest lease holder. So LeaseRaft's *write* latency is about
  40 ms, against CD-Raft's 32 ms.
* For mixed workloads the overall P99 (which is a write) is therefore about 30% above CD-Raft's.
* The model minimises the paper's objective, total latency L_s, which is why it accepts this. A
  deployment that cares more about P99 than the average could bias the model towards fewer leases.
* LeaseRaft's P99 is still 20-30% below Raft's on A and B.

**Other configurations.** LeaseRaft also has a lower average latency than CD-Raft in every other mixed
configuration:
* topologies: -11% to -21%, and -42% on SH-GZ-GY, where this run's CD-Raft point was noisy;
* 2/3/4 domains: -20%, -18%, -17%;
* the 8-1-1 distributions: -7% to -19%.

## 5. Correctness, failures and recovery

### 5.1 Linearizability check
Each write writes a unique value, and every operation's invocation and response times are recorded
(one machine, one clock). `cdraft lincheck` then searches each key's history for:

* **stale reads**: the read returned write W, but a later write W' (invoked after W completed) had already
  completed before the read started;
* **future reads**: the value was written by a write invoked after the read completed;
* **phantom reads**: the value was never written.
| Runs (all with persistence) | histories | reads | writes | violations |
|---|---|---|---|---|
| contention test, 100 keys, 50% reads, all 7 protocols | 7 | 36,756 | 36,538 | **0** |
| contention test, 100 keys, 95% reads, all 7 protocols | 7 | 307,126 | 16,180 | **0** |
| single failures (Section 5.2): 4 scenarios × 6 protocols | 24 | 110,095 | 109,892 | **0** |
| full-cluster crash (6 protocols) | 6 | 25,678 | 25,728 | **0** |
| *full-cluster crash, persistence **OFF** (Raft, FR, CD-Raft, LeaseRaft)* | 4 | 26,068 | 26,030 | **3,486 stale** (806-949 per protocol) |

* **Every recorded history with persistence is clean.** That includes every leader and Domain Leader
  election, every restart from disk, Mencius slot revocation, PigPaxos relaying, and LeaseRaft's lease and
  intent machinery under failures.
* **The checker does catch real violations.** `go test ./cmd/cdraft` checks that it flags a hand-made
  stale read. With persistence switched off, it flags hundreds of stale reads after the crash: restarted
  servers forgot acknowledged writes.
* **Limits.** This check finds the violations a broken lease, intent, relay, revocation or recovery
  mechanism would cause, but it is not a full linearizability proof. The paper has a TLA+ proof for
  CD-Raft; LeaseRaft has none yet.

### 5.2 Single failures, with restart from disk (proposal objective 4)
Setup:
* Workload A. A fault is injected 3 s into the measured window (±0.3 s, the process start offset).
* The killed servers restart from their disks 2 s later. Mencius is the exception: its failures are
  permanent (Section 1.5).
* "Outage" = time with zero completed operations, median of 3 runs. It includes the clients' retry
  timeouts: a client waits 300 ms before retrying, and every second attempt goes back to the leader it
  knows. So it varies by up to about 0.6 s between runs.
* "Election" = time from the kill until the new leader (for CD-Raft and LeaseRaft: the new Global Leader)
  is elected, read from the server logs. This is the protocol's own repair time.
* For Mencius, the "leader" is server 0 in Beijing, and the "leader's domain" is Beijing.

| Failure | Raft | PigPaxos | Mencius | GeoLM | CD-Raft | LeaseRaft |
|---|---|---|---|---|---|---|
| a follower in the leader's domain | 0.2 s | 0 s | 0.4 s | 0 s | 0 s | 0 s |
| the leader (Global Leader) | 0.6 s | 0.6 s | 0.5 s | 0.6 s | 1.8 s | 1.2 s |
| ... election after the leader failure | 0.28 s | 0.40 s | - | 0.39 s | 0.88 s | 0.85 s |
| a whole non-leader domain | 0.2 s | 0 s | 0.4 s | 0 s | **0 s** | 0.6 s (lease expiry) |
| the leader's whole domain | 1.2 s | 0.8 s | 0.5 s | 1.2 s | 1.2 s | 0.9 s |
| ... election after the domain failure | 0.26 s | 0.32 s | - | 0.75 s | 0.77 s | 0.88 s |
| restarted servers: catch-up after restart | 0.05-0.1 s | 0.07-0.25 s | - | 0.04-0.3 s | 0.1-0.46 s | 0.03-0.5 s |

![](results/charts/fault_gl.svg)
![](results/charts/fault_domain.svg)
![](results/charts/fault_gl-domain.svg)

* **The single-group protocols** (Raft, PigPaxos, GeoLM) elect a new leader in 0.3-0.4 s after a
  leader failure; clients see 0.6 s. With Pre-Vote, each failure causes one election. The exception was
  one GeoLM run, where the new leader had to win a second time (cause not found; elections are now
  logged).
* **CD-Raft repairs a GL failure in two steps.** It needs a domain election (0.24 s here) and then a
  Global Leader election, which waits for the 800 ms global timeout (0.88 s in total). So a GL failure
  takes longer to repair. The paper does not report
  this cost.
* **A non-GL domain failing does not affect CD-Raft at all.** It keeps committing with the GL domain
  plus the remaining domain.
* **Mencius has no leader, but it does stall.**
  * When *any* server dies, every server must wait for that server's slots. Slot execution stops until
    the dead server is revoked: 800 ms to suspect it, then one Paxos round.
  * So even losing a follower stalls Mencius. Afterwards it runs more slowly, because the revoked slots
    must be filled by the revoker.
* **LeaseRaft pays for its leases here.**
  * Writes wait until the dead holder's lease expires. The lease is 1 s; the outage is shorter because
    the lease was partly used.
  * A new LeaseRaft GL also waits one lease period before committing.
  * A shorter lease shortens both pauses, at the cost of more renewal messages.

### 5.3 Full-cluster crash
All 9 servers are killed at once (workload A, 1,000 keys) and restarted 1 s later from their disks.

| Protocol | log replay per server | until the cluster commits again (after restart) | total outage | violations |
|---|---|---|---|---|
| Raft | 9-32 ms | 0.5 s | 1.5 s | 0 |
| PigPaxos | 16-29 ms | 0.6 s | 1.5 s | 0 |
| GeoLM | 19-49 ms | 0.5-0.6 s | 1.5 s | 0 |
| FR | 29-134 ms | 1.7-1.8 s | 2.6 s | 0 |
| CD-Raft | 25-62 ms | 1.4 s | 2.2 s | 0 |
| LeaseRaft | 46-97 ms | 2.2-2.4 s | 3.2 s | 0 |
| any protocol, **persistence off** | - | - | - | **806-949 stale reads** |

* **The single-group protocols recover fastest.** They need one election.
* **CD-Raft and FR need two.** First every domain elects a DL, then the DLs elect a GL (which needs N-1
  of them).
* **LeaseRaft's new GL must also wait one lease period**, because before the crash leases were valid that
  it cannot know about.
* **Mencius is not included** (no restart from disk; Section 1.5).

### 5.4 Bugs found by these tests
Building durability and online placement exposed several bugs, all fixed:
* **Raft stale reads after a full crash.** The checker found 2 stale reads. A new Raft leader answered
  reads before committing an entry of its own term, so its commit index could still be behind the old
  leader's. Fixed by gating reads on the leader's first entry (`termStart`), as the Raft paper
  prescribes.
* **Split votes after a domain restart** (about 6 s outage). A candidate kept its stale leader hint and
  refused votes. Fixed by clearing the hint when the term changes.
* **A crash (index underflow)** when a DL's own log was truncated by a new GL. Its per-follower
  replication index ran past the end of its log.
* **Reads stuck at a new LeaseRaft GL** on intents left over from when it was a lease holder.
* **LeaseRaft clients kept retrying a dead Domain Leader.** They now move to another server of their own
  site after a timeout.
* **Raft election livelock (3 s without a leader).** Found when the Raft-family baselines were added.
  A server reset its election timer whenever it saw a higher term, even when it refused the vote. Raft
  only allows that reset when the server grants a vote, hears from the leader or starts an election
  (§5.2). After the Beijing leader died, servers in the other cities, whose logs were too stale to win,
  kept starting elections, and each one silenced the two Beijing servers that could have won. With the
    fix, every Raft-family protocol recovers from a leader failure in 0.6 s.
* **A second election after a failover** (found by investigating one slow Raft recovery). In 3 of 7
  repeated leader-failure runs, a server that had not yet heard from the newly elected leader timed out
  and started a higher term. That forced the new leader to step down and win again, costing about 0.4 s.
  Fixed with **Pre-Vote** (Raft thesis §9.6, as in etcd): before raising its term, a server asks whether
  it could win, and servers that have recently heard from a leader, or whose logs are newer, refuse.
    Since then every failure we logged causes one election. The exception was one GeoLM run, whose
  cause we have not found; elections are now logged.

  The slow recovery that started this investigation was a separate effect. In one run, Raft's
  throughput stayed at about a quarter of normal for about 6 s after the failover, with writes taking
  about 100 ms even at the leader. It did not recur in 6 repeats with the same leader placement, or in
  any later run, so we attribute it to a transient host disturbance. Since then every failure row is the
  median of 3 runs.

## 6. Conclusions
1. **The paper's main claims reproduce against all of its baselines.** We used an emulated WAN calibrated
   from the paper's own Raft numbers. On a balanced workload, CD-Raft has 28-37% lower average latency
   and 40-50% lower P99 than Raft, PigPaxos, Mencius and GeoLM (in memory; paper 25-33% / 42-52%). The
   gaps narrow but remain with every server fsyncing.
   * The gain comes mostly from Fast Return.
   * PigPaxos behaves like Raft, and GeoLM is the strongest baseline. Without writes it equals CD-Raft.
   * CD-Raft's advantage grows with the number of domains, and losing a non-leader domain causes no
     outage.
2. **Online placement works as the paper proposes.** Re-evaluating the model every Tp lets CD-Raft
   follow a moving workload, with one 88 ms leadership handover.
3. **LeaseRaft turns CD-Raft's cross-domain reads into local ones.** They stay linearizable, at about
   1-3 ms instead of about 17 ms. Its extended model enables leases only when they pay off, and can move
   a lease instead of the leader. Result: the lowest average latency of all seven protocols on every
   workload. Against CD-Raft that means up to **95% lower average latency and 2.3× read throughput**, and
   the same performance for write-heavy loads.
4. **LeaseRaft's price** is a higher write tail (about +30% P99 on mixed workloads) and a pause of up to one
   lease period when a lease holder or the Global Leader fails. These are standard lease trade-offs, now
   made explicit in the placement model.
5. **Durability is not optional.** Without the write-ahead log, a full crash loses acknowledged writes
   in every protocol. With it, every protocol recovers with zero violations.

### Limitations / future work
* The network is emulated on one laptop. Host activity adds noise (mitigated by 3 repetitions and the
  median, but visible in two points of Figs. 9-10). One overnight run had to be discarded and repeated
  because the machine was disturbed during it.
* There is no TLA+ model for LeaseRaft. Its correctness rests on the argument in 1.4 and the checker in 5.1.
* Mencius cannot restart a server from disk (no state transfer).
* GeoLM's leader placement is computed once at start, not re-evaluated online.
* No cluster membership changes or log compaction (snapshots). The log grows for the length of a run.
* A tail-aware objective for the placement model (for example, minimising P99) would let LeaseRaft avoid
  its tail cost on mixed workloads.
