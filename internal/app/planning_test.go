package app

import (
	"math"
	"testing"
)

func TestCandidateMeasureAndOrder(t *testing.T) {
	candidates := []Candidate{
		{
			Place:  Place{Name: "最快但分散", Rating: 4.2},
			Routes: []Route{{Seconds: 8 * 60}, {Seconds: 20 * 60}},
		},
		{
			Place:  Place{Name: "方差最小", Rating: 3.8},
			Routes: []Route{{Seconds: 16 * 60}, {Seconds: 16 * 60}},
		},
		{
			Place:  Place{Name: "平均适中方差大", Rating: 4.8},
			Routes: []Route{{Seconds: 10 * 60}, {Seconds: 24 * 60}},
		},
		{
			Place:  Place{Name: "评分最高均衡", Rating: 4.9},
			Routes: []Route{{Seconds: 14 * 60}, {Seconds: 22 * 60}},
		},
		{
			Place:  Place{Name: "路线缺失", Rating: 5},
			Routes: []Route{{Seconds: 10 * 60}, {Error: "暂无路线"}},
		},
	}
	for i := range candidates {
		candidates[i].measure()
	}
	want := []struct {
		mean, worst, variance float64
		missing               int
	}{
		{14, 20, 36, 0},
		{16, 16, 0, 0},
		{17, 24, 49, 0},
		{18, 22, 16, 0},
		{0, 0, 0, 1},
	}
	for i, tt := range want {
		got := candidates[i]
		if math.Abs(got.Mean-tt.mean) > 1e-9 || math.Abs(got.Worst-tt.worst) > 1e-9 ||
			math.Abs(got.Variance-tt.variance) > 1e-9 || got.Missing != tt.missing {
			t.Fatalf("candidate %d = mean %.2f worst %.2f variance %.2f missing %d, want %.2f %.2f %.2f %d",
				i, got.Mean, got.Worst, got.Variance, got.Missing, tt.mean, tt.worst, tt.variance, tt.missing)
		}
	}

	strategies := map[string][]string{
		"mean":     {"最快但分散", "方差最小", "平均适中方差大", "评分最高均衡", "路线缺失"},
		"variance": {"方差最小", "评分最高均衡", "最快但分散", "平均适中方差大", "路线缺失"},
		"rating":   {"评分最高均衡", "平均适中方差大", "最快但分散", "方差最小", "路线缺失"},
		"balanced": {"方差最小", "最快但分散", "评分最高均衡", "平均适中方差大", "路线缺失"},
	}
	for strategy, names := range strategies {
		got := append([]Candidate(nil), candidates...)
		orderCandidates(got, strategy)
		for i, name := range names {
			if got[i].Place.Name != name {
				t.Fatalf("%s order[%d] = %q, want %q", strategy, i, got[i].Place.Name, name)
			}
		}
	}
}

func TestBalancedOrderDoesNotTradeRatingForLargeTimePenalty(t *testing.T) {
	candidates := []Candidate{
		{Place: Place{Name: "好评但慢", Rating: 4.9}, Routes: []Route{{Seconds: 30 * 60}, {Seconds: 30 * 60}}},
		{Place: Place{Name: "低分但快", Rating: 3.0}, Routes: []Route{{Seconds: 24 * 60}, {Seconds: 26 * 60}}},
	}
	for i := range candidates {
		candidates[i].measure()
	}
	orderCandidates(candidates, "balanced")
	if candidates[0].Place.Name != "低分但快" {
		t.Fatalf("balanced top = %q, want 低分但快", candidates[0].Place.Name)
	}
}
