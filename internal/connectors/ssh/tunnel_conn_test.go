package sshconn

import (
	"errors"
	"net"
	"testing"
	"time"
)

type unsupportedDeadlineConn struct {
	net.Conn
}

func (c *unsupportedDeadlineConn) SetDeadline(_ time.Time) error {
	return errors.New("ssh: tcpChan: deadline not supported")
}
func (c *unsupportedDeadlineConn) SetReadDeadline(_ time.Time) error {
	return errors.New("ssh: tcpChan: deadline not supported")
}
func (c *unsupportedDeadlineConn) SetWriteDeadline(_ time.Time) error {
	return errors.New("ssh: tcpChan: deadline not supported")
}

func TestTunnelConnSwallowsUnsupportedDeadlines(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	wrapped := &tunnelConn{Conn: &unsupportedDeadlineConn{Conn: c1}}
	now := time.Now().Add(time.Second)

	if err := wrapped.SetDeadline(now); err != nil {
		t.Fatalf("SetDeadline expected nil, got %v", err)
	}
	if err := wrapped.SetReadDeadline(now); err != nil {
		t.Fatalf("SetReadDeadline expected nil, got %v", err)
	}
	if err := wrapped.SetWriteDeadline(now); err != nil {
		t.Fatalf("SetWriteDeadline expected nil, got %v", err)
	}
}
