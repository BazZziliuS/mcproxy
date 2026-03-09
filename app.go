package mcproxy

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/BazZziliuS/mcproxy/internal/config"
	"github.com/BazZziliuS/mcproxy/internal/health"
	"github.com/BazZziliuS/mcproxy/internal/logger"
	"github.com/BazZziliuS/mcproxy/internal/proxy"
	"github.com/BazZziliuS/mcproxy/internal/stats"
	"github.com/BazZziliuS/mcproxy/internal/telegram"
)

// App is the top-level orchestrator that owns all proxy instances,
// health checking, statistics, and the notification layer.
type App struct {
	configPath string
	cfg        *config.Config
	mu         sync.Mutex

	logCloser io.Closer
	notif     *telegram.Notifier
	checker   *health.Checker
	registry  *stats.Registry

	tcpProxies []*proxy.TCPProxy
	udpProxies []*proxy.UDPProxy

	cancelScheduler context.CancelFunc
	schedulerDone   chan struct{}
}

func New(configPath string) (*App, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	logCloser, err := logger.Init(cfg.LogFile)
	if err != nil {
		return nil, fmt.Errorf("init logger: %w", err)
	}

	if err := stats.EnsureDir(cfg.StatsFile); err != nil {
		logger.Warn("could not create stats directory", "err", err)
	}

	return &App{
		configPath: configPath,
		cfg:        cfg,
		logCloser:  logCloser,
		registry:   stats.NewRegistry(cfg.StatsFile),
	}, nil
}

// Start launches all proxies and the background scheduler.
func (a *App) Start(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.startLocked(ctx); err != nil {
		return err
	}

	schedCtx, cancel := context.WithCancel(ctx)
	a.cancelScheduler = cancel
	a.schedulerDone = make(chan struct{})
	go a.scheduler(schedCtx)

	return nil
}

func (a *App) startLocked(ctx context.Context) error {
	a.notif = telegram.New(a.cfg.Telegram)
	a.checker = health.NewChecker(15 * time.Second)

	for _, srv := range a.cfg.Servers {
		listen := fmt.Sprintf(":%d", srv.Port)
		srvStats := a.registry.Get(srv.Name)

		var status *health.Status
		if srv.HealthCheck {
			status = a.checker.Add(srv.Name, srv.Target, a.notif)
		}

		if srv.TCP {
			tcp := proxy.NewTCP(srv.Name, listen, srv.Target, srv.MaxConnections, srv.ProxyProtocol, status, srvStats)
			if err := tcp.Start(ctx); err != nil {
				a.stopLocked() // rollback already started proxies
				return fmt.Errorf("start TCP [%s]: %w", srv.Name, err)
			}
			a.tcpProxies = append(a.tcpProxies, tcp)
		}

		if srv.UDP {
			udp := proxy.NewUDP(srv.Name, listen, srv.Target, srvStats)
			if err := udp.Start(ctx); err != nil {
				a.stopLocked()
				return fmt.Errorf("start UDP [%s]: %w", srv.Name, err)
			}
			a.udpProxies = append(a.udpProxies, udp)
		}
	}

	a.checker.Start()
	logger.Info("mcproxy started", "servers", len(a.cfg.Servers))
	return nil
}

func (a *App) stopLocked() {
	if a.checker != nil {
		a.checker.Stop()
	}
	for _, p := range a.tcpProxies {
		p.Stop()
	}
	for _, p := range a.udpProxies {
		p.Stop()
	}
	a.tcpProxies = nil
	a.udpProxies = nil
}

// Stop gracefully shuts down all components.
func (a *App) Stop() {
	if a.cancelScheduler != nil {
		a.cancelScheduler()
		<-a.schedulerDone
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.stopLocked()
	if a.logCloser != nil {
		a.logCloser.Close()
	}
	logger.Info("mcproxy stopped")
}

// Reload re-reads the configuration and restarts all proxies.
func (a *App) Reload(ctx context.Context) error {
	cfg, err := config.Load(a.configPath)
	if err != nil {
		return fmt.Errorf("reload config: %w", err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.stopLocked()
	a.cfg = cfg

	if err := a.startLocked(ctx); err != nil {
		return err
	}

	go a.notif.Reloaded()
	logger.Info("reload complete")
	return nil
}

// scheduler runs periodic tasks: hourly stats flush and monthly reports.
func (a *App) scheduler(ctx context.Context) {
	defer close(a.schedulerDone)

	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case t := <-ticker.C:
			a.registry.Flush(t)

			if t.Day() == 1 && t.Hour() == 9 {
				prev := t.AddDate(0, -1, 0)
				snapshots := a.registry.MonthlyReport(prev)

				a.mu.Lock()
				notif := a.notif
				a.mu.Unlock()

				go notif.MonthlyReport(prev, snapshots)
				logger.Info("monthly report sent", "month", prev.Format("2006-01"))
			}
		}
	}
}
