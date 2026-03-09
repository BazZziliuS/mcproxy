package stats

import (
	"testing"
	"time"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		input int64
		want  string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.00 KB"},
		{1536, "1.50 KB"},
		{1048576, "1.00 MB"},
		{1073741824, "1.00 GB"},
	}
	for _, tt := range tests {
		got := FormatBytes(tt.input)
		if got != tt.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestRegistry_GetOrCreate(t *testing.T) {
	r := NewRegistry("")

	s1 := r.Get("server1")
	s2 := r.Get("server1")
	if s1 != s2 {
		t.Fatal("expected same pointer for same name")
	}

	s3 := r.Get("server2")
	if s1 == s3 {
		t.Fatal("expected different pointer for different name")
	}
}

func TestRegistry_FlushAndReport(t *testing.T) {
	r := NewRegistry("")

	s := r.Get("test")
	s.AddIn(1000)
	s.AddOut(2000)
	s.AddConn()
	s.AddConn()

	now := time.Date(2025, 3, 15, 10, 0, 0, 0, time.UTC)
	r.Flush(now)

	// Live counters should be reset after flush.
	if s.BytesIn.Load() != 0 {
		t.Fatalf("expected BytesIn=0 after flush, got %d", s.BytesIn.Load())
	}

	report := r.MonthlyReport(now)
	if len(report) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(report))
	}
	snap := report[0]
	if snap.BytesIn != 1000 || snap.BytesOut != 2000 || snap.ConnTotal != 2 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
}

func TestRegistry_ReportIncludesLiveCounters(t *testing.T) {
	r := NewRegistry("")

	s := r.Get("test")
	now := time.Date(2025, 6, 1, 10, 0, 0, 0, time.UTC)

	s.AddIn(500)
	r.Flush(now)

	// Add more bytes after flush (not yet flushed).
	s.AddIn(300)

	report := r.MonthlyReport(now)
	if len(report) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(report))
	}
	if report[0].BytesIn != 800 {
		t.Fatalf("expected 800 (flushed 500 + live 300), got %d", report[0].BytesIn)
	}
}

func TestRegistry_Snapshot(t *testing.T) {
	r := NewRegistry("")

	s := r.Get("srv")
	s.AddIn(100)
	s.AddOut(200)

	snaps := r.Snapshot()
	if len(snaps) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(snaps))
	}
	if snaps[0].BytesIn != 100 || snaps[0].BytesOut != 200 {
		t.Fatalf("unexpected snapshot: %+v", snaps[0])
	}
}
