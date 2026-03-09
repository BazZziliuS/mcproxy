package proxy

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/BazZziliuS/mcproxy/internal/logger"
	"github.com/BazZziliuS/mcproxy/internal/stats"
)

const (
	udpBufSize    = 65535
	udpSessionTTL = 30 * time.Second
)

// UDPProxy forwards UDP datagrams between a local address and a remote target.
type UDPProxy struct {
	name   string
	listen string
	target string
	stats  *stats.ServerStats

	conn   *net.UDPConn
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewUDP(name, listen, target string, srvStats *stats.ServerStats) *UDPProxy {
	return &UDPProxy{
		name:   name,
		listen: listen,
		target: target,
		stats:  srvStats,
	}
}

// Start binds a UDP socket and begins forwarding datagrams.
func (p *UDPProxy) Start(ctx context.Context) error {
	laddr, err := net.ResolveUDPAddr("udp", p.listen)
	if err != nil {
		return fmt.Errorf("resolve udp %s: %w", p.listen, err)
	}
	conn, err := net.ListenUDP("udp", laddr)
	if err != nil {
		return fmt.Errorf("udp listen %s: %w", p.listen, err)
	}

	raddr, err := net.ResolveUDPAddr("udp", p.target)
	if err != nil {
		conn.Close()
		return fmt.Errorf("resolve target udp %s: %w", p.target, err)
	}

	ctx, p.cancel = context.WithCancel(ctx)
	p.conn = conn

	logger.Info("udp proxy started", "server", p.name, "listen", p.listen, "target", p.target)

	p.wg.Add(1)
	go p.forward(ctx, raddr)

	return nil
}

// Stop closes the UDP socket and waits for the forwarding goroutine.
func (p *UDPProxy) Stop() {
	p.cancel()
	p.conn.Close()
	p.wg.Wait()
}

type udpSession struct {
	conn   *net.UDPConn
	closed bool
}

func (p *UDPProxy) forward(ctx context.Context, raddr *net.UDPAddr) {
	defer p.wg.Done()

	sessions := make(map[string]*udpSession)
	var mu sync.Mutex

	buf := make([]byte, udpBufSize)
	for {
		n, clientAddr, err := p.conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				logger.Error("udp read", "server", p.name, "err", err)
				continue
			}
		}

		p.stats.AddIn(int64(n))

		key := clientAddr.String()
		mu.Lock()
		sess, ok := sessions[key]

		// Skip if session exists but was marked closed by reverse goroutine.
		if ok && sess.closed {
			delete(sessions, key)
			ok = false
		}

		if !ok {
			upstream, dialErr := net.DialUDP("udp", nil, raddr)
			if dialErr != nil {
				mu.Unlock()
				logger.Error("udp dial", "server", p.name, "target", p.target, "err", dialErr)
				continue
			}
			sess = &udpSession{conn: upstream}
			sessions[key] = sess

			// Reverse path: target → client.
			p.wg.Add(1)
			go func(s *udpSession, caddr *net.UDPAddr) {
				defer p.wg.Done()
				rbuf := make([]byte, udpBufSize)
				for {
					s.conn.SetReadDeadline(time.Now().Add(udpSessionTTL))
					rn, _, rerr := s.conn.ReadFromUDP(rbuf)
					if rerr != nil {
						break
					}
					p.conn.WriteToUDP(rbuf[:rn], caddr)
					p.stats.AddOut(int64(rn))
				}
				s.conn.Close()
				mu.Lock()
				s.closed = true
				mu.Unlock()
			}(sess, clientAddr)
		}

		// Write to upstream while still holding the lock,
		// so the reverse goroutine cannot close the conn concurrently.
		sess.conn.Write(buf[:n])
		mu.Unlock()
	}
}
