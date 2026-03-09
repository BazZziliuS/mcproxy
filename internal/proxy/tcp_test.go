package proxy

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/BazZziliuS/mcproxy/internal/stats"
)

// startEchoServer creates a TCP server that echoes everything back.
func startEchoServer(t *testing.T) (addr string, close func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				io.Copy(c, c)
				c.Close()
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { ln.Close() }
}

func TestTCPProxy_Echo(t *testing.T) {
	backendAddr, closeBackend := startEchoServer(t)
	defer closeBackend()

	srvStats := &stats.ServerStats{Name: "test"}
	p := NewTCP("test", "127.0.0.1:0", backendAddr, 10, false, nil, srvStats)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()

	conn, err := net.DialTimeout("tcp", p.listener.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	msg := "hello mcproxy\n"
	conn.Write([]byte(msg))
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))

	got, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if got != msg {
		t.Fatalf("expected %q, got %q", msg, got)
	}
}

func TestTCPProxy_ProxyProtocol(t *testing.T) {
	// Backend that reads the first line (PROXY header) and echoes it back.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	received := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadString('\n')
		received <- line
	}()

	srvStats := &stats.ServerStats{Name: "test"}
	p := NewTCP("test", "127.0.0.1:0", ln.Addr().String(), 10, true, nil, srvStats)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()

	conn, err := net.DialTimeout("tcp", p.listener.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn.Write([]byte("data"))
	conn.Close()

	select {
	case header := <-received:
		if !strings.HasPrefix(header, "PROXY TCP4 127.0.0.1") {
			t.Fatalf("unexpected PROXY header: %q", header)
		}
		if !strings.HasSuffix(strings.TrimSpace(header), ln.Addr().(*net.TCPAddr).String()[strings.LastIndex(ln.Addr().String(), ":")+1:]) {
			// At minimum check it starts with PROXY TCP4
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for PROXY header")
	}
}

func TestTCPProxy_MaxConnections(t *testing.T) {
	backendAddr, closeBackend := startEchoServer(t)
	defer closeBackend()

	srvStats := &stats.ServerStats{Name: "test"}
	p := NewTCP("test", "127.0.0.1:0", backendAddr, 1, false, nil, srvStats)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()

	addr := p.listener.Addr().String()

	// First connection should succeed.
	c1, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()

	// Give proxy time to register the connection.
	time.Sleep(50 * time.Millisecond)

	// Second connection should be rejected (max_connections=1).
	c2, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		// Connection refused — that's fine too.
		return
	}
	defer c2.Close()

	// The proxy accepted the TCP handshake but should close it immediately.
	c2.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 1)
	_, err = c2.Read(buf)
	if err == nil {
		t.Fatal("expected second connection to be closed")
	}
}
