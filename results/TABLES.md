# Generated result tables

All latencies in ms; every number is the median of the repetitions. Δ columns are relative changes (negative = lower latency).

## Fig. 8 - YCSB workloads, BJ-SH-GZ

![](charts/overall_all.svg)

| Config | Protocol | GL site | Leases | Avg | P99 | Read avg | Read P99 | Write avg | Write P99 | Thrpt (op/s) | Δavg vs Raft | ΔP99 vs Raft | CD-Raft vs this (avg / P99) | LeaseRaft vs CD-Raft (avg / P99) |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Load | Raft | BJ |  | 49.1 | 68.4 | 0.0 | 0.0 | 49.1 | 68.4 | 546 | - | - | -24.2% / -24.7% | - |
| Load | PigPaxos | BJ |  | 53.0 | 83.9 | 0.0 | 0.0 | 53.0 | 83.9 | 499 | +7.8% | +22.6% | -29.6% / -38.6% | - |
| Load | Mencius | BJ |  | 48.9 | 103.3 | 0.0 | 0.0 | 48.9 | 103.3 | 494 | -0.5% | +51.0% | -23.8% / -50.1% | - |
| Load | GeoLM | SH |  | 46.5 | 63.6 | 0.0 | 0.0 | 46.5 | 63.6 | 562 | -5.4% | -7.0% | -19.8% / -19.0% | - |
| Load | FR | BJ |  | 37.5 | 52.4 | 0.0 | 0.0 | 37.5 | 52.4 | 651 | -23.7% | -23.4% | -0.6% / -1.8% | - |
| Load | CD-Raft | SH |  | 37.3 | 51.5 | 0.0 | 0.0 | 37.3 | 51.5 | 646 | -24.2% | -24.7% | - | - |
| Load | LeaseRaft (ours) | SH |  | 35.0 | 48.4 | 0.0 | 0.0 | 35.0 | 48.4 | 689 | -28.9% | -29.3% | - | -6.2% / -6.1% |
| A | Raft | BJ |  | 34.8 | 66.3 | 20.6 | 39.6 | 48.5 | 67.7 | 900 | - | - | -26.9% / -39.0% | - |
| A | PigPaxos | BJ |  | 36.0 | 73.7 | 20.5 | 38.8 | 51.2 | 76.4 | 844 | +3.3% | +11.1% | -29.3% / -45.2% | - |
| A | Mencius | BJ |  | 35.4 | 61.6 | 27.5 | 38.6 | 43.2 | 63.8 | 682 | +1.6% | -7.1% | -28.1% / -34.4% | - |
| A | GeoLM | SH |  | 31.4 | 58.0 | 17.8 | 31.1 | 45.3 | 59.0 | 946 | -9.7% | -12.5% | -19.1% / -30.3% | - |
| A | FR | BJ |  | 29.0 | 60.8 | 21.9 | 52.6 | 36.2 | 80.1 | 929 | -16.6% | -8.3% | -12.4% / -33.5% | - |
| A | CD-Raft | SH |  | 25.4 | 40.4 | 18.6 | 42.3 | 32.4 | 40.3 | 1009 | -26.9% | -39.0% | - | - |
| A | LeaseRaft (ours) | BJ | SH,GZ | 21.2 | 52.7 | 2.9 | 45.7 | 39.6 | 55.2 | 1144 | -39.0% | -20.5% | - | -16.6% / +30.5% |
| B | Raft | BJ |  | 21.4 | 60.5 | 20.0 | 37.6 | 47.1 | 68.2 | 4900 | - | - | -17.3% / -44.3% | - |
| B | PigPaxos | BJ |  | 21.4 | 61.5 | 20.0 | 38.1 | 48.9 | 73.5 | 4699 | +0.3% | +1.7% | -17.6% / -45.3% | - |
| B | Mencius | BJ |  | 25.7 | 40.8 | 25.3 | 30.5 | 34.0 | 57.1 | 936 | +20.4% | -32.6% | -31.3% / -17.5% | - |
| B | GeoLM | SH |  | 18.8 | 55.1 | 17.5 | 41.2 | 45.2 | 101.1 | 4762 | -11.8% | -8.9% | -6.2% / -38.9% | - |
| B | FR | BJ |  | 20.6 | 40.4 | 20.0 | 38.3 | 31.8 | 43.5 | 4523 | -3.4% | -33.1% | -14.4% / -16.7% | - |
| B | CD-Raft | SH |  | 17.7 | 33.7 | 17.0 | 31.1 | 28.6 | 36.7 | 4500 | -17.3% | -44.3% | - | - |
| B | LeaseRaft (ours) | BJ | SH,GZ | 3.4 | 42.8 | 1.6 | 31.8 | 36.8 | 47.9 | 7192 | -84.3% | -29.2% | - | -81.0% / +27.2% |
| C | Raft | BJ |  | 19.6 | 34.6 | 19.6 | 34.6 | 0.0 | 0.0 | 12342 | - | - | -15.3% / -25.4% | - |
| C | PigPaxos | BJ |  | 19.6 | 34.7 | 19.6 | 34.7 | 0.0 | 0.0 | 12250 | +0.0% | +0.1% | -15.3% / -25.5% | - |
| C | Mencius | BJ |  | 24.8 | 26.9 | 24.8 | 26.9 | 0.0 | 0.0 | 970 | +26.8% | -22.4% | -33.2% / -3.8% | - |
| C | GeoLM | SH |  | 16.8 | 28.8 | 16.8 | 28.8 | 0.0 | 0.0 | 12013 | -14.0% | -16.8% | -1.5% / -10.3% | - |
| C | FR | BJ |  | 19.5 | 34.6 | 19.5 | 34.6 | 0.0 | 0.0 | 13034 | -0.2% | -0.1% | -15.2% / -25.3% | - |
| C | CD-Raft | SH |  | 16.6 | 25.8 | 16.6 | 25.8 | 0.0 | 0.0 | 13002 | -15.3% | -25.4% | - | - |
| C | LeaseRaft (ours) | BJ | SH,GZ | 0.8 | 2.2 | 0.8 | 2.2 | 0.0 | 0.0 | 29712 | -95.9% | -93.8% | - | -95.2% / -91.6% |

Write latency: ![](charts/overall_write.svg)

Read latency: ![](charts/overall_read.svg)

## Fig. 9 - 8-1-1 client distribution (50% reads)

![](charts/dist_all.svg)

| Config | Protocol | GL site | Leases | Avg | P99 | Read avg | Read P99 | Write avg | Write P99 | Thrpt (op/s) | Δavg vs Raft | ΔP99 vs Raft | CD-Raft vs this (avg / P99) | LeaseRaft vs CD-Raft (avg / P99) |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| BJ80 | Raft | BJ |  | 24.4 | 72.0 | 9.2 | 41.9 | 39.6 | 76.0 | 951 | - | - | +1.4% / -19.0% | - |
| BJ80 | PigPaxos | BJ |  | 29.6 | 89.2 | 10.0 | 45.5 | 48.8 | 98.2 | 755 | +21.4% | +23.9% | -16.5% / -34.6% | - |
| BJ80 | Mencius | BJ |  | 43.6 | 102.5 | 33.1 | 71.3 | 53.7 | 114.3 | 462 | +78.7% | +42.5% | -43.3% / -43.1% | - |
| BJ80 | GeoLM | BJ |  | 21.7 | 65.7 | 7.8 | 37.7 | 36.2 | 67.3 | 1098 | -10.9% | -8.7% | +13.8% / -11.3% | - |
| BJ80 | FR | BJ |  | 21.8 | 47.4 | 8.4 | 39.4 | 34.8 | 49.7 | 984 | -10.8% | -34.1% | +13.7% / +22.9% | - |
| BJ80 | CD-Raft | BJ |  | 24.7 | 58.3 | 9.4 | 43.2 | 39.5 | 62.7 | 914 | +1.4% | -19.0% | - | - |
| BJ80 | LeaseRaft (ours) | SH | BJ | 20.0 | 49.4 | 5.1 | 55.0 | 34.9 | 46.8 | 1032 | -18.2% | -31.3% | - | -19.3% / -15.2% |
| SH80 | Raft | BJ |  | 38.1 | 65.3 | 24.4 | 36.9 | 52.0 | 67.0 | 586 | - | - | -46.3% / -33.3% | - |
| SH80 | PigPaxos | BJ |  | 39.4 | 74.3 | 24.5 | 38.0 | 54.6 | 82.4 | 561 | +3.4% | +13.8% | -48.0% / -41.4% | - |
| SH80 | Mencius | BJ |  | 34.8 | 59.5 | 28.1 | 41.1 | 41.6 | 62.0 | 577 | -8.8% | -8.8% | -41.1% / -26.8% | - |
| SH80 | GeoLM | SH |  | 21.2 | 58.5 | 7.3 | 30.4 | 35.6 | 60.3 | 1070 | -44.3% | -10.3% | -3.6% / -25.6% | - |
| SH80 | FR | BJ |  | 28.9 | 48.1 | 25.1 | 44.6 | 32.6 | 48.3 | 723 | -24.3% | -26.3% | -29.0% / -9.5% | - |
| SH80 | CD-Raft | SH |  | 20.5 | 43.5 | 7.7 | 31.4 | 33.2 | 45.7 | 1020 | -46.3% | -33.3% | - | - |
| SH80 | LeaseRaft (ours) | BJ | SH,GZ | 19.0 | 47.8 | 2.9 | 49.4 | 35.2 | 47.8 | 1059 | -50.2% | -26.7% | - | -7.4% / +9.9% |
| GZ80 | Raft | BJ |  | 43.7 | 66.7 | 30.1 | 39.0 | 57.1 | 68.2 | 528 | - | - | -50.8% / -28.4% | - |
| GZ80 | PigPaxos | BJ |  | 45.1 | 74.5 | 30.2 | 40.4 | 59.4 | 77.1 | 504 | +3.3% | +11.7% | -52.3% / -35.8% | - |
| GZ80 | Mencius | BJ |  | 35.3 | 62.5 | 27.0 | 38.4 | 43.6 | 64.2 | 571 | -19.2% | -6.4% | -39.1% / -23.5% | - |
| GZ80 | GeoLM | GZ |  | 22.9 | 68.2 | 8.2 | 41.1 | 37.3 | 77.2 | 1028 | -47.6% | +2.2% | -6.1% / -29.9% | - |
| GZ80 | FR | BJ |  | 34.6 | 58.2 | 31.1 | 54.7 | 38.2 | 56.6 | 624 | -20.7% | -12.8% | -37.9% / -17.9% | - |
| GZ80 | CD-Raft | GZ |  | 21.5 | 47.8 | 8.3 | 38.3 | 34.5 | 51.0 | 998 | -50.8% | -28.4% | - | - |
| GZ80 | LeaseRaft (ours) | SH | GZ | 20.1 | 49.6 | 5.0 | 53.7 | 34.5 | 48.9 | 1026 | -54.0% | -25.7% | - | -6.6% / +3.7% |

Write latency: ![](charts/dist_write.svg)

Read latency: ![](charts/dist_read.svg)

## Fig. 10 - geographic topologies (50% reads)

![](charts/topo_all.svg)

| Config | Protocol | GL site | Leases | Avg | P99 | Read avg | Read P99 | Write avg | Write P99 | Thrpt (op/s) | Δavg vs Raft | ΔP99 vs Raft | CD-Raft vs this (avg / P99) | LeaseRaft vs CD-Raft (avg / P99) |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| BJ-SH-GY | Raft | BJ |  | 35.3 | 69.2 | 21.1 | 40.8 | 49.1 | 71.9 | 884 | - | - | -24.4% / -35.7% | - |
| BJ-SH-GY | PigPaxos | BJ |  | 36.8 | 76.0 | 20.9 | 39.4 | 51.9 | 79.3 | 826 | +4.2% | +9.8% | -27.5% / -41.5% | - |
| BJ-SH-GY | Mencius | BJ |  | 37.2 | 66.2 | 28.6 | 42.6 | 45.8 | 68.5 | 648 | +5.5% | -4.3% | -28.4% / -32.8% | - |
| BJ-SH-GY | GeoLM | SH |  | 32.9 | 62.9 | 19.1 | 35.2 | 46.9 | 65.8 | 911 | -6.8% | -9.1% | -18.9% / -29.3% | - |
| BJ-SH-GY | FR | BJ |  | 28.5 | 48.4 | 21.7 | 50.7 | 35.2 | 48.1 | 954 | -19.2% | -30.1% | -6.4% / -8.0% | - |
| BJ-SH-GY | CD-Raft | SH |  | 26.7 | 44.5 | 19.9 | 44.9 | 33.5 | 43.5 | 984 | -24.4% | -35.7% | - | - |
| BJ-SH-GY | LeaseRaft (ours) | BJ | SH,GY | 21.2 | 51.4 | 2.9 | 45.9 | 39.4 | 52.0 | 1144 | -39.8% | -25.8% | - | -20.4% / +15.4% |
| BJ-SH-GZ | Raft | BJ |  | 34.5 | 66.5 | 20.7 | 38.8 | 48.6 | 67.7 | 906 | - | - | -25.6% / -37.6% | - |
| BJ-SH-GZ | PigPaxos | BJ |  | 36.1 | 74.4 | 20.6 | 38.8 | 51.4 | 78.2 | 844 | +4.7% | +11.9% | -28.9% / -44.2% | - |
| BJ-SH-GZ | Mencius | BJ |  | 35.1 | 61.1 | 27.3 | 42.4 | 43.0 | 63.0 | 686 | +1.8% | -8.1% | -26.9% / -32.1% | - |
| BJ-SH-GZ | GeoLM | SH |  | 31.6 | 58.8 | 17.8 | 30.8 | 45.3 | 60.2 | 944 | -8.4% | -11.6% | -18.7% / -29.4% | - |
| BJ-SH-GZ | FR | BJ |  | 28.2 | 48.5 | 21.4 | 47.2 | 35.0 | 48.4 | 956 | -18.3% | -27.2% | -8.9% / -14.3% | - |
| BJ-SH-GZ | CD-Raft | SH |  | 25.7 | 41.5 | 18.8 | 43.9 | 32.8 | 41.4 | 1004 | -25.6% | -37.6% | - | - |
| BJ-SH-GZ | LeaseRaft (ours) | BJ | SH,GZ | 20.9 | 50.8 | 3.0 | 43.4 | 38.9 | 51.4 | 1165 | -39.5% | -23.7% | - | -18.7% / +22.3% |
| BJ-GZ-GY | Raft | BJ |  | 42.9 | 88.6 | 24.2 | 44.0 | 61.5 | 91.5 | 707 | - | - | -38.3% / -43.6% | - |
| BJ-GZ-GY | PigPaxos | BJ |  | 47.8 | 130.1 | 26.5 | 58.5 | 69.8 | 168.6 | 607 | +11.3% | +46.8% | -44.5% / -61.6% | - |
| BJ-GZ-GY | Mencius | BJ |  | 41.3 | 84.6 | 29.3 | 59.6 | 53.1 | 99.9 | 584 | -3.8% | -4.5% | -35.8% / -40.9% | - |
| BJ-GZ-GY | GeoLM | GZ |  | 31.1 | 63.0 | 19.6 | 40.0 | 42.2 | 64.4 | 1025 | -27.6% | -29.0% | -14.7% / -20.6% | - |
| BJ-GZ-GY | FR | BJ |  | 33.4 | 55.6 | 24.9 | 58.7 | 41.7 | 55.3 | 778 | -22.2% | -37.3% | -20.7% / -10.0% | - |
| BJ-GZ-GY | CD-Raft | GZ |  | 26.5 | 50.0 | 20.1 | 44.7 | 32.9 | 53.0 | 1047 | -38.3% | -43.6% | - | - |
| BJ-GZ-GY | LeaseRaft (ours) | BJ | GZ,GY | 23.6 | 56.4 | 3.3 | 51.2 | 44.1 | 57.2 | 1023 | -45.1% | -36.4% | - | -11.1% / +12.8% |
| SH-GZ-GY | Raft | SH |  | 35.7 | 91.6 | 20.8 | 68.6 | 50.6 | 120.9 | 825 | - | - | -6.7% / -42.4% | - |
| SH-GZ-GY | PigPaxos | SH |  | 34.4 | 66.9 | 19.1 | 33.8 | 49.7 | 69.0 | 860 | -3.8% | -27.0% | -3.0% / -21.1% | - |
| SH-GZ-GY | Mencius | SH |  | 32.5 | 58.0 | 24.5 | 38.8 | 40.5 | 60.5 | 742 | -9.0% | -36.7% | +2.6% / -9.0% | - |
| SH-GZ-GY | GeoLM | GZ |  | 27.9 | 53.6 | 16.6 | 30.8 | 39.3 | 56.0 | 1069 | -22.0% | -41.5% | +19.5% / -1.5% | - |
| SH-GZ-GY | FR | SH |  | 28.3 | 47.7 | 20.7 | 47.5 | 35.9 | 48.5 | 909 | -20.7% | -47.9% | +17.6% / +10.6% | - |
| SH-GZ-GY | CD-Raft | GZ |  | 33.3 | 52.8 | 22.3 | 41.4 | 45.1 | 56.1 | 798 | -6.7% | -42.4% | - | - |
| SH-GZ-GY | LeaseRaft (ours) | SH | GZ,GY | 19.5 | 47.7 | 2.9 | 40.8 | 36.0 | 48.5 | 1238 | -45.4% | -48.0% | - | -41.5% / -9.7% |

Write latency: ![](charts/topo_write.svg)

Read latency: ![](charts/topo_read.svg)

## Fig. 11 - number of domains (50% reads)

![](charts/domains_all.svg)

| Config | Protocol | GL site | Leases | Avg | P99 | Read avg | Read P99 | Write avg | Write P99 | Thrpt (op/s) | Δavg vs Raft | ΔP99 vs Raft | CD-Raft vs this (avg / P99) | LeaseRaft vs CD-Raft (avg / P99) |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 2D | Raft | BJ |  | 26.9 | 58.2 | 13.3 | 31.5 | 40.5 | 65.6 | 772 | - | - | -17.4% / -21.3% | - |
| 2D | PigPaxos | BJ |  | 29.6 | 97.5 | 14.2 | 42.9 | 44.1 | 133.0 | 685 | +10.0% | +67.5% | -24.9% / -53.0% | - |
| 2D | Mencius | BJ |  | 31.0 | 52.5 | 25.8 | 33.6 | 36.3 | 54.0 | 517 | +15.5% | -9.8% | -28.5% / -12.8% | - |
| 2D | GeoLM | BJ |  | 26.9 | 59.8 | 13.6 | 33.2 | 40.7 | 67.2 | 765 | +0.1% | +2.7% | -17.6% / -23.4% | - |
| 2D | FR | BJ |  | 22.7 | 45.7 | 13.8 | 38.6 | 31.1 | 50.3 | 761 | -15.5% | -21.5% | -2.3% / +0.3% | - |
| 2D | CD-Raft | BJ |  | 22.2 | 45.8 | 13.8 | 41.4 | 30.9 | 52.5 | 788 | -17.4% | -21.3% | - | - |
| 2D | LeaseRaft (ours) | BJ | SH | 17.7 | 43.9 | 2.1 | 28.8 | 33.0 | 58.8 | 905 | -34.0% | -24.6% | - | -20.1% / -4.2% |
| 3D | Raft | BJ |  | 36.1 | 71.6 | 21.7 | 43.2 | 50.5 | 76.2 | 846 | - | - | -29.1% / -37.4% | - |
| 3D | PigPaxos | BJ |  | 38.2 | 89.4 | 21.7 | 47.7 | 54.7 | 101.3 | 781 | +5.8% | +24.7% | -33.0% / -49.8% | - |
| 3D | Mencius | BJ |  | 41.4 | 94.2 | 32.1 | 70.2 | 50.6 | 100.5 | 583 | +14.6% | +31.5% | -38.1% / -52.4% | - |
| 3D | GeoLM | SH |  | 32.9 | 65.2 | 18.5 | 35.3 | 47.0 | 67.8 | 910 | -8.9% | -9.1% | -22.2% / -31.1% | - |
| 3D | FR | BJ |  | 28.4 | 50.9 | 21.5 | 46.4 | 35.5 | 51.6 | 951 | -21.4% | -29.0% | -9.8% / -11.8% | - |
| 3D | CD-Raft | SH |  | 25.6 | 44.9 | 18.7 | 42.6 | 32.5 | 44.8 | 1006 | -29.1% | -37.4% | - | - |
| 3D | LeaseRaft (ours) | BJ | SH,GZ | 21.0 | 50.9 | 2.9 | 42.9 | 38.8 | 51.2 | 1156 | -41.8% | -28.9% | - | -17.9% / +13.5% |
| 4D | Raft | BJ |  | 43.6 | 80.3 | 25.1 | 44.5 | 61.9 | 82.7 | 880 | - | - | -30.3% / -31.8% | - |
| 4D | PigPaxos | BJ |  | 45.0 | 87.4 | 25.2 | 43.2 | 65.0 | 93.5 | 840 | +3.2% | +8.9% | -32.5% / -37.3% | - |
| 4D | Mencius | BJ |  | 44.1 | 75.3 | 34.0 | 57.3 | 54.2 | 78.7 | 730 | +1.1% | -6.2% | -31.1% / -27.3% | - |
| 4D | GeoLM | GZ |  | 35.9 | 68.2 | 21.6 | 39.9 | 50.1 | 69.5 | 1071 | -17.8% | -15.0% | -15.3% / -19.7% | - |
| 4D | FR | BJ |  | 33.1 | 54.8 | 26.5 | 57.4 | 39.8 | 55.6 | 1067 | -24.1% | -31.8% | -8.2% / +0.0% | - |
| 4D | CD-Raft | GZ |  | 30.4 | 54.8 | 23.5 | 51.5 | 37.2 | 57.1 | 1154 | -30.3% | -31.8% | - | - |
| 4D | LeaseRaft (ours) | BJ | SH,GZ,GY | 25.4 | 58.7 | 4.9 | 53.5 | 45.8 | 60.0 | 1274 | -41.8% | -26.9% | - | -16.5% / +7.1% |

Write latency: ![](charts/domains_write.svg)

Read latency: ![](charts/domains_read.svg)

## Read-ratio sweep (ours): CD-Raft vs LeaseRaft, BJ-SH-GZ

![](charts/readratio_avg.svg)

![](charts/readratio_p99.svg)

| Read % | Protocol | GL | Leases | Avg | P99 | Read avg | Write avg | Thrpt | Δavg vs CD-Raft |
|---|---|---|---|---|---|---|---|---|---|
| 0 | CD-Raft | SH |  | 34.5 | 48.0 | 0.0 | 34.5 | 698 | - |
| 0 | LeaseRaft (ours) | SH |  | 35.3 | 46.8 | 0.0 | 35.3 | 682 | +2.3% |
| 25 | CD-Raft | SH |  | 29.5 | 43.5 | 19.0 | 33.0 | 823 | - |
| 25 | LeaseRaft (ours) | SH |  | 31.2 | 47.4 | 20.4 | 34.8 | 782 | +5.6% |
| 50 | CD-Raft | SH |  | 25.6 | 45.0 | 18.6 | 32.6 | 1004 | - |
| 50 | LeaseRaft (ours) | BJ | SH,GZ | 20.6 | 50.6 | 2.9 | 38.5 | 1186 | -19.5% |
| 75 | CD-Raft | SH |  | 21.3 | 40.4 | 17.9 | 31.0 | 1522 | - |
| 75 | LeaseRaft (ours) | BJ | SH,GZ | 11.4 | 49.0 | 2.4 | 38.1 | 2130 | -46.4% |
| 90 | CD-Raft | SH |  | 18.4 | 36.1 | 17.2 | 29.2 | 2986 | - |
| 90 | LeaseRaft (ours) | BJ | SH,GZ | 5.4 | 45.2 | 1.9 | 37.2 | 4452 | -70.5% |
| 95 | CD-Raft | SH |  | 17.6 | 32.6 | 17.0 | 28.6 | 4785 | - |
| 95 | LeaseRaft (ours) | BJ | SH,GZ | 3.4 | 42.2 | 1.6 | 36.3 | 7108 | -80.6% |
| 99 | CD-Raft | SH |  | 16.8 | 27.5 | 16.6 | 27.5 | 11055 | - |
| 99 | LeaseRaft (ours) | BJ | SH,GZ | 1.3 | 33.6 | 1.0 | 34.6 | 18077 | -92.0% |
| 100 | CD-Raft | SH |  | 16.5 | 25.7 | 16.5 | 0.0 | 15027 | - |
| 100 | LeaseRaft (ours) | BJ | SH,GZ | 0.7 | 1.7 | 0.7 | 0.0 | 33648 | -95.7% |

## Online placement under a workload shift (paper III-E)

50% reads; 0-12 s: 80% of clients in BJ, 12-24 s: 80% in GZ. Tp = 100 x cross-domain RTT.

| Protocol | Placement | Phase 1 avg | Phase 2 avg | Phase 2, last 6 s | Leader changes |
|---|---|---|---|---|---|
| CD-Raft | static | 19.7 | 33.6 | 31.8 | 0 |
| CD-Raft | adaptive | 19.5 | 22.0 | 19.6 | 1 |
| LeaseRaft (ours) | static | 19.7 | 27.3 | 27.5 | 0 |
| LeaseRaft (ours) | adaptive | 18.8 | 21.6 | 20.9 | 0 |

![](charts/adaptive.svg)

## Linearizability check

| Run | reads | writes | stale | future | phantom |
|---|---|---|---|---|---|
| lincheck_R50_cdraft | 5878 | 5791 | 0 | 0 | 0 |
| lincheck_R50_fr | 5537 | 5552 | 0 | 0 | 0 |
| lincheck_R50_geolm | 5639 | 5572 | 0 | 0 | 0 |
| lincheck_R50_mencius | 3464 | 3499 | 0 | 0 | 0 |
| lincheck_R50_pigpaxos | 4930 | 4811 | 0 | 0 | 0 |
| lincheck_R50_praft | 6314 | 6328 | 0 | 0 | 0 |
| lincheck_R50_raft | 4994 | 4985 | 0 | 0 | 0 |
| lincheck_R95_cdraft | 39887 | 2108 | 0 | 0 | 0 |
| lincheck_R95_fr | 41051 | 2103 | 0 | 0 | 0 |
| lincheck_R95_geolm | 57425 | 3047 | 0 | 0 | 0 |
| lincheck_R95_mencius | 10204 | 557 | 0 | 0 | 0 |
| lincheck_R95_pigpaxos | 53539 | 2776 | 0 | 0 | 0 |
| lincheck_R95_praft | 54119 | 2946 | 0 | 0 | 0 |
| lincheck_R95_raft | 50901 | 2643 | 0 | 0 | 0 |
| fault_domain_cdraft | 5856 | 5871 | 0 | 0 | 0 |
| fault_domain_geolm | 4684 | 4660 | 0 | 0 | 0 |
| fault_domain_mencius | 2258 | 2210 | 0 | 0 | 0 |
| fault_domain_pigpaxos | 4670 | 4601 | 0 | 0 | 0 |
| fault_domain_praft | 5366 | 5471 | 0 | 0 | 0 |
| fault_domain_raft | 4823 | 4922 | 0 | 0 | 0 |
| fault_gl-domain_cdraft | 4807 | 4729 | 0 | 0 | 0 |
| fault_gl-domain_geolm | 4458 | 4447 | 0 | 0 | 0 |
| fault_gl-domain_mencius | 1812 | 1788 | 0 | 0 | 0 |
| fault_gl-domain_pigpaxos | 4805 | 4767 | 0 | 0 | 0 |
| fault_gl-domain_praft | 3969 | 4046 | 0 | 0 | 0 |
| fault_gl-domain_raft | 4915 | 5041 | 0 | 0 | 0 |
| fault_gl-follower_cdraft | 5963 | 5856 | 0 | 0 | 0 |
| fault_gl-follower_geolm | 5504 | 5521 | 0 | 0 | 0 |
| fault_gl-follower_mencius | 2777 | 2763 | 0 | 0 | 0 |
| fault_gl-follower_pigpaxos | 5049 | 4863 | 0 | 0 | 0 |
| fault_gl-follower_praft | 6747 | 6779 | 0 | 0 | 0 |
| fault_gl-follower_raft | 5206 | 5205 | 0 | 0 | 0 |
| fault_gl_cdraft | 5031 | 5040 | 0 | 0 | 0 |
| fault_gl_geolm | 4431 | 4503 | 0 | 0 | 0 |
| fault_gl_mencius | 1805 | 1885 | 0 | 0 | 0 |
| fault_gl_pigpaxos | 4846 | 4770 | 0 | 0 | 0 |
| fault_gl_praft | 5237 | 5225 | 0 | 0 | 0 |
| fault_gl_raft | 5076 | 4929 | 0 | 0 | 0 |
| crash_all_cdraft | 4312 | 4295 | 0 | 0 | 0 |
| crash_all_fr | 4031 | 3849 | 0 | 0 | 0 |
| crash_all_geolm | 4592 | 4672 | 0 | 0 | 0 |
| crash_all_pigpaxos | 4112 | 4308 | 0 | 0 | 0 |
| crash_all_praft | 4136 | 4228 | 0 | 0 | 0 |
| crash_all_raft | 4495 | 4376 | 0 | 0 | 0 |
| crash_all_cdraft (persistence OFF) | 6542 | 6563 | 902 | 0 | 0 |
| crash_all_fr (persistence OFF) | 6268 | 6219 | 829 | 0 | 0 |
| crash_all_praft (persistence OFF) | 7681 | 7698 | 949 | 0 | 0 |
| crash_all_raft (persistence OFF) | 5577 | 5550 | 806 | 0 | 0 |

## Full-cluster crash: all 9 servers killed, restarted 1 s later from disk

| Protocol | WAL replay per server (ms) | catch-up after restart (ms) | outage (s) |
|---|---|---|---|
| Raft | 9-32 | 477-515 | 1.5 |
| PigPaxos | 16-29 | 568-601 | 1.5 |
| GeoLM | 19-49 | 474-560 | 1.5 |
| FR | 29-134 | 1732-1831 | 2.6 |
| CD-Raft | 25-62 | 1354-1439 | 2.2 |
| LeaseRaft (ours) | 46-97 | 2236-2382 | 3.2 |

## Failures (ours, proposal objective 4): workload A, BJ-SH-GZ, fault injected 3 s into the measured window

| Scenario | Protocol | Outage (s, 100 ms bins with zero completions) | Ops in 2 s after fault vs 2 s before | Failed ops | Restarted servers caught up after (ms) |
|---|---|---|---|---|---|
| gl-follower | Raft | 0.2 | 99% | 0 | 83 |
| gl-follower | PigPaxos | 0.0 | 92% | 0 | 70 |
| gl-follower | Mencius | 0.4 | 41% | 0 | - |
| gl-follower | GeoLM | 0.0 | 98% | 0 | 41 |
| gl-follower | CD-Raft | 0.0 | 85% | 0 | 96 |
| gl-follower | LeaseRaft (ours) | 0.0 | 98% | 0 | 43 |
| gl | Raft | 0.6 | 73% | 0 | 46 |
| gl | PigPaxos | 0.6 | 75% | 0 | 253 |
| gl | Mencius | 0.5 | 8% | 0 | - |
| gl | GeoLM | 0.6 | 86% | 0 | 61 |
| gl | CD-Raft | 1.8 | 6% | 0 | 114 |
| gl | LeaseRaft (ours) | 1.2 | 12% | 0 | 33 |
| domain | Raft | 0.2 | 84% | 0 | 84-96 |
| domain | PigPaxos | 0.0 | 85% | 0 | 171-189 |
| domain | Mencius | 0.4 | 33% | 0 | - |
| domain | GeoLM | 0.0 | 119% | 0 | 131-168 |
| domain | CD-Raft | 0.0 | 46% | 0 | 427-434 |
| domain | LeaseRaft (ours) | 0.6 | 45% | 0 | 479-498 |
| gl-domain | Raft | 1.2 | 24% | 0 | 75-91 |
| gl-domain | PigPaxos | 0.8 | 58% | 0 | 229-241 |
| gl-domain | Mencius | 0.5 | 24% | 0 | - |
| gl-domain | GeoLM | 1.2 | 29% | 0 | 130-300 |
| gl-domain | CD-Raft | 1.2 | 27% | 0 | 458-459 |
| gl-domain | LeaseRaft (ours) | 0.9 | 11% | 0 | 401-412 |

![](charts/fault_gl-follower.svg)

![](charts/fault_gl.svg)

![](charts/fault_domain.svg)

![](charts/fault_gl-domain.svg)

