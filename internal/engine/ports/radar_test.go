package ports

import (
	"context"
	"net"
	"os"
	"testing"
)

func TestScanListeningFindsOwnListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()
	wantPort := ln.Addr().(*net.TCPAddr).Port

	list, err := ScanListening(context.Background())
	if err != nil {
		t.Fatalf("ScanListening: %v", err)
	}
	found := false
	for _, item := range list {
		if item.Port == wantPort {
			found = true
			if item.PID != 0 && !item.IsSelf {
				t.Fatalf("expected IsSelf=true for own listener PID=%d, self=%d", item.PID, os.Getpid())
			}
			break
		}
	}
	if !found {
		t.Fatalf("expected listening port %d in scan result (%d items)", wantPort, len(list))
	}

	if err := KillPID(os.Getpid()); err == nil {
		t.Fatal("expected KillPID to refuse killing self")
	}
}
