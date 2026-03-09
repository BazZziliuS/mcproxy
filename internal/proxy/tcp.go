package proxy

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BazZziliuS/mcproxy/internal/health"
	"github.com/BazZziliuS/mcproxy/internal/logger"
	"github.com/BazZziliuS/mcproxy/internal/stats"
)

// countWriter wraps a net.Conn and atomically counts bytes written through it.
type countWriter struct {
	net.Conn
	n *atomic.Int64
}

func (c *countWriter) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.n.Add(int64(n))
	return n, err
}

// TCPProxy forwards TCP connections from a local listener to a remote target.
type TCPProxy struct {
	name       string
	listen     string
	target     string
	maxConn    int
	proxyProto bool
	status     *health.Status
	stats      *stats.ServerStats

	listener  net.Listener
	connCount atomic.Int64
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

func NewTCP(name, listen, target string, maxConn int, proxyProto bool, status *health.Status, srvStats *stats.ServerStats) *TCPProxy {
	return &TCPProxy{
		name:       name,
		listen:     listen,
		target:     target,
		maxConn:    maxConn,
		proxyProto: proxyProto,
		status:     status,
		stats:      srvStats,
	}
}

// Start binds the listener and begins accepting connections.
func (p *TCPProxy) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", p.listen)
	if err != nil {
		return fmt.Errorf("tcp listen %s: %w", p.listen, err)
	}

	ctx, p.cancel = context.WithCancel(ctx)
	p.listener = ln

	logger.Info("tcp proxy started", "server", p.name, "listen", p.listen, "target", p.target)

	p.wg.Add(1)
	go p.accept(ctx)

	return nil
}

// Stop closes the listener and waits for all active connections to drain.
func (p *TCPProxy) Stop() {
	p.cancel()
	p.listener.Close()
	p.wg.Wait()
}

func (p *TCPProxy) accept(ctx context.Context) {
	defer p.wg.Done()

	for {
		conn, err := p.listener.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				logger.Error("tcp accept", "server", p.name, "err", err)
				time.Sleep(100 * time.Millisecond)
				continue
			}
		}

		if p.status != nil && !p.status.IsUp() {
			logger.Warn("rejecting connection, target is down", "server", p.name, "client", conn.RemoteAddr())
			conn.Close()
			continue
		}

		if p.maxConn > 0 && p.connCount.Load() >= int64(p.maxConn) {
			logger.Warn("max connections reached", "server", p.name, "max", p.maxConn)
			conn.Close()
			continue
		}

		p.wg.Add(1)
		go p.handle(ctx, conn)
	}
}

func (p *TCPProxy) handle(ctx context.Context, src net.Conn) {
	defer p.wg.Done()

	p.connCount.Add(1)
	defer p.connCount.Add(-1)

	p.stats.AddConn()

	dialer := net.Dialer{Timeout: 5 * time.Second}
	dst, err := dialer.DialContext(ctx, "tcp", p.target)
	if err != nil {
		logger.Error("tcp dial", "server", p.name, "target", p.target, "err", err)
		src.Close()
		return
	}

	// Send PROXY protocol v1 header so the backend sees the real client IP.
	if p.proxyProto {
		header := proxyHeader(src, dst)
		if _, err := dst.Write([]byte(header)); err != nil {
			logger.Error("proxy protocol write", "server", p.name, "err", err)
			src.Close()
			dst.Close()
			return
		}
	}

	logger.Info("tcp connected", "server", p.name, "client", src.RemoteAddr(), "target", p.target, "active", p.connCount.Load())

	var cntIn, cntOut atomic.Int64
	wDst := &countWriter{Conn: dst, n: &cntIn}
	wSrc := &countWriter{Conn: src, n: &cntOut}

	done := make(chan struct{}, 2)
	relay := func(w, r net.Conn) {
		io.Copy(w, r)
		done <- struct{}{}
	}

	go relay(wDst, src)
	go relay(wSrc, dst)

	// Wait for one direction to finish, then close both sides
	// so the other direction completes promptly.
	<-done
	src.Close()
	dst.Close()
	<-done

	p.stats.AddIn(cntIn.Load())
	p.stats.AddOut(cntOut.Load())
}

// proxyHeader builds a PROXY protocol v1 header line.
// Format: "PROXY TCP4 <srcIP> <dstIP> <srcPort> <dstPort>\r\n"
func proxyHeader(src, dst net.Conn) string {
	srcAddr := src.RemoteAddr().(*net.TCPAddr)
	dstAddr := dst.LocalAddr().(*net.TCPAddr)

	proto := "TCP4"
	if srcAddr.IP.To4() == nil {
		proto = "TCP6"
	}

	return fmt.Sprintf("PROXY %s %s %s %d %d\r\n",
		proto,
		srcAddr.IP.String(),
		dstAddr.IP.String(),
		srcAddr.Port,
		dstAddr.Port,
	)
}
