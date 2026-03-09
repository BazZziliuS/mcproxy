package health

import (
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BazZziliuS/mcproxy/internal/logger"
)

// StatusNotifier is called when a target changes state.
type StatusNotifier interface {
	ServerDown(name, target string, err error)
	ServerUp(name, target string)
}

// Status exposes the health state of a single target.
type Status struct {
	up atomic.Bool
}

func (s *Status) IsUp() bool { return s.up.Load() }

type target struct {
	name     string
	addr     string
	notifier StatusNotifier
	status   *Status
}

// Checker periodically probes registered targets via TCP dial.
type Checker struct {
	interval time.Duration
	targets  []target

	stop chan struct{}
	wg   sync.WaitGroup
}

func NewChecker(interval time.Duration) *Checker {
	return &Checker{
		interval: interval,
		stop:     make(chan struct{}),
	}
}

// Add registers a target for health checking and returns its Status handle.
func (c *Checker) Add(name, addr string, notifier StatusNotifier) *Status {
	s := &Status{}
	s.up.Store(true) // assume healthy until proven otherwise
	c.targets = append(c.targets, target{
		name:     name,
		addr:     addr,
		notifier: notifier,
		status:   s,
	})
	return s
}

// Start begins the background health check loop.
func (c *Checker) Start() {
	if len(c.targets) == 0 {
		return
	}
	c.wg.Add(1)
	go c.loop()
}

// Stop terminates the health check loop and waits for it to finish.
func (c *Checker) Stop() {
	close(c.stop)
	c.wg.Wait()
}

func (c *Checker) loop() {
	defer c.wg.Done()
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	// Run an immediate check on startup.
	c.checkAll()

	for {
		select {
		case <-c.stop:
			return
		case <-ticker.C:
			c.checkAll()
		}
	}
}

func (c *Checker) checkAll() {
	for i := range c.targets {
		t := &c.targets[i]
		conn, err := net.DialTimeout("tcp", t.addr, 5*time.Second)
		wasUp := t.status.up.Load()

		if err != nil {
			t.status.up.Store(false)
			if wasUp {
				logger.Warn("health check failed", "server", t.name, "target", t.addr, "err", err)
				if t.notifier != nil {
					t.notifier.ServerDown(t.name, t.addr, err)
				}
			}
			continue
		}
		conn.Close()
		t.status.up.Store(true)
		if !wasUp {
			logger.Info("health check recovered", "server", t.name, "target", t.addr)
			if t.notifier != nil {
				t.notifier.ServerUp(t.name, t.addr)
			}
		}
	}
}
