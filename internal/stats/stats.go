package stats

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BazZziliuS/mcproxy/internal/logger"
)

// ServerStats holds live atomic counters for a single server.
type ServerStats struct {
	Name      string
	BytesIn   atomic.Int64
	BytesOut  atomic.Int64
	ConnTotal atomic.Int64
}

func (s *ServerStats) AddIn(n int64)  { s.BytesIn.Add(n) }
func (s *ServerStats) AddOut(n int64) { s.BytesOut.Add(n) }
func (s *ServerStats) AddConn()       { s.ConnTotal.Add(1) }

// Snapshot is a point-in-time, JSON-serializable view of server stats.
type Snapshot struct {
	Name      string `json:"name"`
	BytesIn   int64  `json:"bytes_in"`
	BytesOut  int64  `json:"bytes_out"`
	ConnTotal int64  `json:"conn_total"`
}

// Registry manages per-server stats, monthly accumulation, and persistence.
type Registry struct {
	mu      sync.RWMutex
	servers map[string]*ServerStats

	persistPath string
	monthly     map[string]*monthlyAcc // key = "name:YYYY-MM"
}

type monthlyAcc struct {
	BytesIn   int64 `json:"bytes_in"`
	BytesOut  int64 `json:"bytes_out"`
	ConnTotal int64 `json:"conn_total"`
}

func NewRegistry(persistPath string) *Registry {
	r := &Registry{
		servers:     make(map[string]*ServerStats),
		monthly:     make(map[string]*monthlyAcc),
		persistPath: persistPath,
	}
	r.load()
	return r
}

// Get returns (or creates) stats for the named server.
func (r *Registry) Get(name string) *ServerStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.servers[name]; ok {
		return s
	}
	s := &ServerStats{Name: name}
	r.servers[name] = s
	return s
}

// Snapshot returns current live stats for all servers.
func (r *Registry) Snapshot() []Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]Snapshot, 0, len(r.servers))
	for _, s := range r.servers {
		out = append(out, Snapshot{
			Name:      s.Name,
			BytesIn:   s.BytesIn.Load(),
			BytesOut:  s.BytesOut.Load(),
			ConnTotal: s.ConnTotal.Load(),
		})
	}
	return out
}

// retainMonths is how many months of data to keep (current + 12 previous).
const retainMonths = 13

// Flush atomically moves live counters into monthly buckets and persists.
func (r *Registry) Flush(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	month := t.Format("2006-01")
	for _, s := range r.servers {
		key := s.Name + ":" + month
		acc, ok := r.monthly[key]
		if !ok {
			acc = &monthlyAcc{}
			r.monthly[key] = acc
		}
		acc.BytesIn += s.BytesIn.Swap(0)
		acc.BytesOut += s.BytesOut.Swap(0)
		acc.ConnTotal += s.ConnTotal.Swap(0)
	}

	r.pruneOldMonths(t)
	r.save()
}

// pruneOldMonths removes monthly entries older than retainMonths.
func (r *Registry) pruneOldMonths(now time.Time) {
	cutoff := now.AddDate(0, -retainMonths, 0).Format("2006-01")
	for k := range r.monthly {
		_, m, ok := strings.Cut(k, ":")
		if ok && m < cutoff {
			delete(r.monthly, k)
		}
	}
}

// MonthlyReport returns accumulated stats for the given month,
// including any unflushed live counters.
func (r *Registry) MonthlyReport(t time.Time) []Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	month := t.Format("2006-01")

	// Combine persisted monthly data with current live counters.
	combined := make(map[string]*monthlyAcc)
	for k, v := range r.monthly {
		combined[k] = &monthlyAcc{
			BytesIn:   v.BytesIn,
			BytesOut:  v.BytesOut,
			ConnTotal: v.ConnTotal,
		}
	}
	for _, s := range r.servers {
		key := s.Name + ":" + month
		acc, ok := combined[key]
		if !ok {
			acc = &monthlyAcc{}
			combined[key] = acc
		}
		acc.BytesIn += s.BytesIn.Load()
		acc.BytesOut += s.BytesOut.Load()
		acc.ConnTotal += s.ConnTotal.Load()
	}

	var out []Snapshot
	for k, acc := range combined {
		name, m, ok := strings.Cut(k, ":")
		if !ok || m != month {
			continue
		}
		out = append(out, Snapshot{
			Name:      name,
			BytesIn:   acc.BytesIn,
			BytesOut:  acc.BytesOut,
			ConnTotal: acc.ConnTotal,
		})
	}
	return out
}

// --- persistence ---

type persistData struct {
	Monthly map[string]*monthlyAcc `json:"monthly"`
}

// save writes monthly data atomically (write to temp file, then rename).
func (r *Registry) save() {
	if r.persistPath == "" {
		return
	}
	d := persistData{Monthly: r.monthly}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		logger.Error("stats marshal failed", "err", err)
		return
	}

	tmp := r.persistPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		logger.Error("stats write failed", "path", tmp, "err", err)
		return
	}
	if err := os.Rename(tmp, r.persistPath); err != nil {
		logger.Error("stats rename failed", "err", err)
	}
}

func (r *Registry) load() {
	if r.persistPath == "" {
		return
	}
	b, err := os.ReadFile(r.persistPath)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.Error("stats load failed", "path", r.persistPath, "err", err)
		}
		return
	}
	var d persistData
	if err := json.Unmarshal(b, &d); err != nil {
		logger.Error("stats parse failed", "path", r.persistPath, "err", err)
		return
	}
	if d.Monthly != nil {
		r.monthly = d.Monthly
	}
}

// EnsureDir creates the directory for the persist path if it doesn't exist.
func EnsureDir(path string) error {
	dir := filepath.Dir(path)
	return os.MkdirAll(dir, 0755)
}

// FormatBytes returns a human-readable byte size string.
func FormatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
