package telegram

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/BazZziliuS/mcproxy/internal/config"
	"github.com/BazZziliuS/mcproxy/internal/logger"
	"github.com/BazZziliuS/mcproxy/internal/stats"
)

const (
	maxResponseBody = 4096
	// minSendInterval prevents Telegram API rate limiting when
	// multiple events fire simultaneously (e.g. all servers go down).
	minSendInterval = 500 * time.Millisecond
)

// Notifier sends alerts and reports via the Telegram Bot API.
type Notifier struct {
	cfg    config.Telegram
	client *http.Client

	mu       sync.Mutex
	lastSend time.Time
}

func New(cfg config.Telegram) *Notifier {
	return &Notifier{
		cfg:    cfg,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Send posts an HTML message to the configured Telegram chat.
// Calls are serialized with a minimum interval to avoid rate limiting.
func (n *Notifier) Send(message string) error {
	if !n.cfg.Enabled || n.cfg.Token == "" || n.cfg.ChatID == "" {
		return nil
	}

	n.mu.Lock()
	if wait := minSendInterval - time.Since(n.lastSend); wait > 0 {
		time.Sleep(wait)
	}
	defer func() {
		n.lastSend = time.Now()
		n.mu.Unlock()
	}()

	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", n.cfg.Token)
	resp, err := n.client.PostForm(apiURL, url.Values{
		"chat_id":    {n.cfg.ChatID},
		"text":       {message},
		"parse_mode": {"HTML"},
	})
	if err != nil {
		return fmt.Errorf("telegram send: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram API %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// ServerDown notifies that a server health check has failed.
func (n *Notifier) ServerDown(name, target string, err error) {
	if sendErr := n.Send(fmt.Sprintf(
		"🔴 <b>Server DOWN</b>\n<b>%s</b> → <code>%s</code>\nError: %v",
		name, target, err,
	)); sendErr != nil {
		logger.Error("telegram notification failed", "event", "server_down", "err", sendErr)
	}
}

// ServerUp notifies that a server has recovered.
func (n *Notifier) ServerUp(name, target string) {
	if sendErr := n.Send(fmt.Sprintf(
		"🟢 <b>Server UP</b>\n<b>%s</b> → <code>%s</code>",
		name, target,
	)); sendErr != nil {
		logger.Error("telegram notification failed", "event", "server_up", "err", sendErr)
	}
}

// Reloaded notifies that the configuration was reloaded.
func (n *Notifier) Reloaded() {
	if err := n.Send("🔄 <b>MCProxy</b>: config reloaded successfully"); err != nil {
		logger.Error("telegram notification failed", "event", "reload", "err", err)
	}
}

// MonthlyReport sends a formatted usage report for the given month.
func (n *Notifier) MonthlyReport(month time.Time, snapshots []stats.Snapshot) {
	if len(snapshots) == 0 {
		return
	}

	var b strings.Builder
	var totalIn, totalOut, totalConn int64

	fmt.Fprintf(&b, "📊 <b>Monthly Report — %s</b>\n", month.Format("January 2006"))

	for _, s := range snapshots {
		totalIn += s.BytesIn
		totalOut += s.BytesOut
		totalConn += s.ConnTotal
		fmt.Fprintf(&b,
			"\n• <b>%s</b>\n  ↑ %s  ↓ %s  conns: %d",
			s.Name,
			stats.FormatBytes(s.BytesIn),
			stats.FormatBytes(s.BytesOut),
			s.ConnTotal,
		)
	}

	fmt.Fprintf(&b,
		"\n\n<b>Total</b>\n↑ %s  ↓ %s  conns: %d",
		stats.FormatBytes(totalIn),
		stats.FormatBytes(totalOut),
		totalConn,
	)

	if err := n.Send(b.String()); err != nil {
		logger.Error("telegram notification failed", "event", "monthly_report", "err", err)
	}
}
