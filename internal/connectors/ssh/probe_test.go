package sshconn

import "testing"

func TestParseProbeOutputRichMetrics(t *testing.T) {
	sample := `
CPU:100 0 50 800 50 0 0:120 0 60 860 60 0 0
NET:102400 204800:128000 256000
HOST:prod-api-01
OS:Ubuntu 24.04.1 LTS
KERNEL:6.8.0-45-generic
ARCH:x86_64
CPUMODEL:Intel(R) Xeon(R) Platinum 8358
IPS:10.0.1.12 172.17.0.1
MemTotal: 16777216 MemAvailable: 8388608 Buffers: 524288 Cached: 2097152 SwapTotal: 4194304 SwapFree: 3145728
LOAD:0.84 0.62 0.51
UPTIME:up 12 days, 4 hours
CORES:8
PROCTOTAL:164
TCP:42 7
DISK_BEGIN
/dev/vda1 107374182400 42949672960 64424509440 40% /
/dev/vdb1 214748364800 107374182400 107374182400 50% /data
DISK_END
PROC_BEGIN
1234 postgres 18.4 6.2 1048576 postgres
5678 java 12.1 24.5 4194304 java
PROC_END
PORT_BEGIN
LISTEN 0.0.0.0:5432 users:(("postgres",pid=1234,fd=5))
LISTEN [::]:8080 users:(("java",pid=5678,fd=9))
PORT_END
`
	pt := parseProbeOutput(sample)
	if pt.Hostname != "prod-api-01" || pt.OSName != "Ubuntu 24.04.1 LTS" || pt.Cores != 8 {
		t.Fatalf("unexpected host info: %+v", pt)
	}
	if pt.CPUPercent != 40 || pt.CPUUser != 20 || pt.CPUSys != 10 || pt.CPUIOWait != 10 {
		t.Fatalf("unexpected CPU breakdown: total=%v user=%v sys=%v io=%v", pt.CPUPercent, pt.CPUUser, pt.CPUSys, pt.CPUIOWait)
	}
	if pt.MemTotalGB != 16 || pt.MemUsedGB != 8 || pt.SwapTotalGB != 4 || pt.SwapUsedGB != 1 {
		t.Fatalf("unexpected mem/swap: %+v", pt)
	}
	if pt.NetRxKBps != 100 || pt.NetTxKBps != 200 {
		t.Fatalf("unexpected net throughput: rx=%v tx=%v", pt.NetRxKBps, pt.NetTxKBps)
	}
	if len(pt.Disks) != 2 || pt.Disks[1].Mount != "/data" || pt.DiskPercent != 40 {
		t.Fatalf("unexpected disks: %+v", pt.Disks)
	}
	if len(pt.TopProcs) != 2 || pt.TopProcs[0].Command != "postgres" || pt.TopProcs[0].RSSMB != 1024 {
		t.Fatalf("unexpected procs: %+v", pt.TopProcs)
	}
	if len(pt.Ports) != 2 || pt.Ports[0].Port != "5432" || pt.Ports[0].Process != "postgres" {
		t.Fatalf("unexpected ports: %+v", pt.Ports)
	}
	if pt.TCPEstablished != 42 || pt.TCPTimeWait != 7 || pt.ProcTotal != 164 {
		t.Fatalf("unexpected tcp/proc counts: %+v", pt)
	}
}
