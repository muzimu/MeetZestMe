package main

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
		mean, variance, score float64
		missing               int
	}{
		{14, 36, 11.6, 0},
		{16, 0, 8.4, 0},
		{17, 49, 14.4, 0},
		{18, 16, 12.2, 0},
		{0, 0, 0, 1},
	}
	for i, tt := range want {
		got := candidates[i]
		if math.Abs(got.Mean-tt.mean) > 1e-9 || math.Abs(got.Variance-tt.variance) > 1e-9 ||
			math.Abs(got.Score-tt.score) > 1e-9 || got.Missing != tt.missing {
			t.Fatalf("candidate %d = mean %.2f variance %.2f score %.2f missing %d, want %.2f %.2f %.2f %d",
				i, got.Mean, got.Variance, got.Score, got.Missing, tt.mean, tt.variance, tt.score, tt.missing)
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
