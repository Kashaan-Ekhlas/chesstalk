package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
)

func TestPercentile(t *testing.T) {
	values := []float64{1, 2, 3, 4, 5}
	if got := percentile(values, 0); got != 1 {
		t.Errorf("p0 = %v", got)
	}
	if got := percentile(values, 1); got != 5 {
		t.Errorf("p100 = %v", got)
	}
	if got := percentile(values, 0.5); got != 3 {
		t.Errorf("p50 = %v", got)
	}
	if got := percentile([]float64{0, 10}, 0.25); got != 2.5 {
		t.Errorf("p25 = %v", got)
	}
	if got := percentile(nil, 0.5); got != 0 {
		t.Errorf("empty = %v", got)
	}
}

func TestCorrelation(t *testing.T) {
	if got := correlation([]float64{1, 2, 3}, []float64{2, 4, 6}); math.Abs(got-1) > 1e-9 {
		t.Errorf("perfect positive = %v", got)
	}
	if got := correlation([]float64{1, 2, 3}, []float64{6, 4, 2}); math.Abs(got+1) > 1e-9 {
		t.Errorf("perfect negative = %v", got)
	}
	if got := correlation([]float64{1}, []float64{1}); got != 0 {
		t.Errorf("single = %v", got)
	}
	if got := correlation([]float64{1, 1}, []float64{1, 2}); got != 0 {
		t.Errorf("zero variance = %v", got)
	}
}

func TestBandFor(t *testing.T) {
	tests := map[int]string{
		0: "< 800", 799: "< 800", 800: "800-1199", 1199: "800-1199",
		1200: "1200-1599", 1999: "1600-1999", 2400: "2400+", 9999: "2400+",
	}
	for rating, want := range tests {
		if got := bandFor(rating); got != want {
			t.Errorf("bandFor(%d) = %q, want %q", rating, got, want)
		}
	}
}

func TestComponentStatsFor(t *testing.T) {
	cfg := analysis.ScorerConfig{
		Axes: []analysis.AxisConfig{{
			Name: "attack",
			Components: []analysis.ComponentConfig{
				{Metric: "score_white", MinN: 2, HigherBetter: true, Lo: 0, Hi: 1},
				{Metric: "aggression_index", MinN: 2, HigherBetter: true, Lo: 1, Hi: 7},
			},
		}},
	}
	samples := make([]sample, 0, 12)
	for i := range 12 {
		samples = append(samples, sample{Metrics: map[string]analysis.Metric{
			"score_white":      {Value: float64(i) / 20, N: 10},
			"aggression_index": {Value: float64(i) / 2, N: 10},
		}})
	}
	// A too-small sample is excluded from the percentile pool.
	samples = append(samples, sample{Metrics: map[string]analysis.Metric{
		"score_white": {Value: 0.99, N: 1},
	}})

	stats := componentStatsFor(samples, cfg)
	if len(stats) != 2 {
		t.Fatalf("stats = %d", len(stats))
	}
	for _, stat := range stats {
		if stat.Samples != 12 {
			t.Errorf("%s samples = %d, want 12", stat.Metric, stat.Samples)
		}
		if stat.SuggestedLo >= stat.SuggestedHi {
			t.Errorf("%s bounds = %v..%v", stat.Metric, stat.SuggestedLo, stat.SuggestedHi)
		}
	}
	if stats[0].MinN != 2 || len(stats[0].UsedBy) != 1 || stats[0].UsedBy[0] != "attack" {
		t.Errorf("metadata = %+v", stats[0])
	}
}

func TestBuildReportMonotonicity(t *testing.T) {
	samples := []sample{
		{Username: "a", Rating: 700, OVR: 20, Tier: "walnut", Archetype: "pawn"},
		{Username: "b", Rating: 1400, OVR: 45, Tier: "walnut", Archetype: "knight"},
		{Username: "c", Rating: 2100, OVR: 70, Tier: "ivory", Archetype: "queen"},
	}
	rep := buildReport(samples, analysis.ScorerConfig{}, options{}, 10, 3, 0)
	if !rep.Monotonic {
		t.Error("monotonic series reported as non-monotonic")
	}
	if rep.Tiers["walnut"] != 2 || rep.Archetypes["queen"] != 1 {
		t.Errorf("tiers = %v archetypes = %v", rep.Tiers, rep.Archetypes)
	}
	if rep.Correlation <= 0.9 {
		t.Errorf("correlation = %v", rep.Correlation)
	}

	rep = buildReport([]sample{
		{Username: "a", Rating: 700, OVR: 70},
		{Username: "b", Rating: 2100, OVR: 20},
	}, analysis.ScorerConfig{}, options{}, 2, 2, 0)
	if rep.Monotonic {
		t.Error("decreasing series reported as monotonic")
	}
}

func TestNewSample(t *testing.T) {
	parsed := analysis.PlayerAnalysis{
		Ratings: analysis.Ratings{Current: 1500},
		Window:  analysis.Window{TimeClass: "blitz", GamesAnalyzed: 40},
		Card:    analysis.Card{OVR: 51, ATK: 52, DEF: 50, MNT: 49, Tier: "walnut", Archetype: "pawn"},
		Radar:   []analysis.RadarAxis{{Axis: "attack", Value: 52, Available: true}},
		Metrics: map[string]analysis.Metric{"score": {Value: 0.5, N: 40}},
	}
	s := newSample("Erik", parsed)
	if s.Username != "Erik" || s.Rating != 1500 || s.Games != 40 || s.Axes["attack"] != 52 {
		t.Errorf("sample = %+v", s)
	}
	if s.Metrics["score"].N != 40 {
		t.Errorf("metrics = %+v", s.Metrics)
	}
}

func TestInsightStatsFor(t *testing.T) {
	cfg := analysis.ScorerConfig{Insights: []analysis.InsightRuleConfig{
		{Key: "aggression", Metric: "aggression_index", Lo: 1, Hi: 7, HigherBetter: true, MinN: 5},
		{Key: "time_management", Metric: "time_trouble_rate", Lo: 0, Hi: 0.4, HigherBetter: false, MinN: 8},
	}}
	samples := make([]sample, 0, 12)
	for i := range 12 {
		samples = append(samples, sample{Metrics: map[string]analysis.Metric{
			"aggression_index":  {Value: 1 + float64(i)/2, N: 10},
			"time_trouble_rate": {Value: float64(i) / 20, N: 10},
		}})
	}
	// Below the rule's minimum, so it must not enter that distribution.
	samples = append(samples, sample{Metrics: map[string]analysis.Metric{
		"time_trouble_rate": {Value: 0.9, N: 2},
	}})

	stats := insightStatsFor(samples, cfg)
	if len(stats) != 2 {
		t.Fatalf("stats = %d", len(stats))
	}
	byKey := make(map[string]componentStats, len(stats))
	for _, stat := range stats {
		byKey[stat.UsedBy[0]] = stat
	}
	if got := byKey["aggression"]; got.Samples != 12 || got.SuggestedLo >= got.SuggestedHi {
		t.Errorf("aggression = %+v", got)
	}
	if got := byKey["time_management"]; got.Samples != 12 || got.SuggestedHi >= 0.9 {
		t.Errorf("time_management = %+v", got)
	}
}

func TestReplayRebuildsReports(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "calibration.json")
	mdPath := filepath.Join(dir, "calibration.md")
	seed := report{
		GeneratedAt: "2026-12-06T00:00:00Z", Seed: 1, SampleCount: 1,
		Samples: []sample{{
			Username: "a", Rating: 1500, OVR: 50, Tier: "walnut", Archetype: "pawn",
			Metrics: map[string]analysis.Metric{"score": {Value: 0.5, N: 20}},
		}},
	}
	if err := writeJSON(jsonPath, seed); err != nil {
		t.Fatalf("writeJSON() error = %v", err)
	}
	scorer, err := analysis.DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	opts := options{fromJSON: jsonPath, out: mdPath, jsonOut: jsonPath}
	if err := replay(opts, scorer); err != nil {
		t.Fatalf("replay() error = %v", err)
	}
	data, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if !strings.Contains(string(data), "# Scoring Calibration") {
		t.Errorf("report = %q", data)
	}
	written, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read json: %v", err)
	}
	var got report
	if err := json.Unmarshal(written, &got); err != nil {
		t.Fatalf("decode json: %v", err)
	}
	if got.SampleCount != 1 || len(got.Samples) != 1 {
		t.Errorf("replayed report = %+v", got)
	}
}

func TestReplayRejectsEmptySamples(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "calibration.json")
	if err := writeJSON(jsonPath, report{Seed: 1}); err != nil {
		t.Fatalf("writeJSON() error = %v", err)
	}
	scorer, err := analysis.DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	if err := replay(options{fromJSON: jsonPath, out: filepath.Join(dir, "x.md")}, scorer); err == nil {
		t.Fatal("replay() error = nil, want error")
	}
}
