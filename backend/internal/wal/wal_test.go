package wal

import (
	"testing"
	"time"
)

func TestParseLSN(t *testing.T) {
	tests := []struct {
		input       string
		expected    LSN
		expectedStr string
		expectErr   bool
	}{
		{"0/0", 0, "0/0", false},
		{"0/12000610", 0x12000610, "0/12000610", false},
		{"1/0", 0x100000000, "1/0", false},
		{"0/19000000", 0x19000000, "0/19000000", false},
		{"1F/A000010", 0x1F0A000010, "1F/A000010", false},
		{"", 0, "0/0", false},
		{"invalid", 0, "", true},
		{"0/ZZZZ", 0, "", true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			lsn, err := ParseLSN(tt.input)
			if tt.expectErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tt.input, err)
			}
			if lsn != tt.expected {
				t.Errorf("expected LSN %d (0x%X), got %d (0x%X)", tt.expected, tt.expected, lsn, lsn)
			}
			if lsn.String() != tt.expectedStr {
				t.Errorf("expected string %q, got %q", tt.expectedStr, lsn.String())
			}
		})
	}
}

func TestLSNDiffAndMath(t *testing.T) {
	lsn1, _ := ParseLSN("0/12000610")
	lsn2, _ := ParseLSN("0/120005A8")

	diff := lsn1.Diff(lsn2)
	if diff != 104 {
		t.Errorf("expected diff 104 bytes (0x68), got %d", diff)
	}

	// Test segment calculation (16MB standard = 0x1000000)
	segNum := lsn1.SegmentNumber(DefaultWALSegmentSize)
	offset := lsn1.SegmentOffset(DefaultWALSegmentSize)

	expectedSeg := uint64(0x12000610) / (16 * 1024 * 1024) // 18
	expectedOffset := uint64(0x12000610) % (16 * 1024 * 1024)

	if segNum != expectedSeg {
		t.Errorf("expected segment %d, got %d", expectedSeg, segNum)
	}
	if offset != expectedOffset {
		t.Errorf("expected offset %d, got %d", expectedOffset, offset)
	}

	fileName := lsn1.WALFileName(1, DefaultWALSegmentSize)
	expectedName := "000000010000000000000012"
	if fileName != expectedName {
		t.Errorf("expected WAL file name %q, got %q", expectedName, fileName)
	}
}

func TestWALSemantics(t *testing.T) {
	sem := DefaultWALSemantics()
	if !sem.FullPageWritesEnabled {
		t.Errorf("expected full_page_writes_enabled to be true")
	}
	if sem.EstimatedFPIOverhead <= 0 {
		t.Errorf("expected FPI overhead to be positive")
	}
	if sem.Explanation == "" {
		t.Errorf("expected explanation not to be empty")
	}
}

func TestWALRateCalculation(t *testing.T) {
	wi := New(nil, nil).(*walIntelligence)

	now := time.Now()
	// Record 2 samples 10 seconds apart with 1MB progress (104,857.6 bytes/sec)
	lsn1 := LSN(0x10000000)
	lsn2 := LSN(0x10000000 + 1024*1024) // +1MB

	wi.RecordSample("primary", lsn1, now.Add(-10*time.Second))
	wi.RecordSample("primary", lsn2, now)

	rate := wi.calculateRate("primary")
	expectedRate := float64(1024*1024) / 10.0

	diff := rate - expectedRate
	if diff < -1.0 || diff > 1.0 {
		t.Errorf("expected rate ~%.2f B/s, got %.2f B/s", expectedRate, rate)
	}
}

func TestStalenessEvaluation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StalenessLagBytes = 10 * 1024 * 1024 // 10MB
	cfg.StalenessLagDuration = 15 * time.Second

	wi := New(nil, &cfg).(*walIntelligence)
	if wi.cfg.StalenessLagBytes != 10*1024*1024 {
		t.Errorf("expected custom lag bytes threshold")
	}
}
