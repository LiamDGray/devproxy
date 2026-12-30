package main

import (
	"testing"
	"time"
)

func TestPercentile(t *testing.T) {
	durations := []time.Duration{1, 2, 3, 4, 5}
	cases := []struct {
		percentile int
		want       time.Duration
	}{
		{percentile: 0, want: 1},
		{percentile: 50, want: 3},
		{percentile: 90, want: 5},
		{percentile: 95, want: 5},
		{percentile: 99, want: 5},
	}
	for _, tc := range cases {
		if got := percentile(durations, tc.percentile); got != tc.want {
			t.Errorf("percentile(%v, %d) = %v, want %v", durations, tc.percentile, got, tc.want)
		}
	}
	if got := percentile(nil, 50); got != 0 {
		t.Errorf("percentile(nil, 50) = %v, want 0", got)
	}
}

func TestSortedStatuses(t *testing.T) {
	got := sortedStatuses(map[int]int64{500: 1, 200: 10, 404: 2})
	want := []int{200, 404, 500}
	if len(got) != len(want) {
		t.Fatalf("sortedStatuses length = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sortedStatuses[%d] = %d, want %d", i, got[i], want[i])
		}
	}
}
