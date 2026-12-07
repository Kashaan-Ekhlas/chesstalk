package analysis

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testFact(url string, end time.Time, color Color, result Result, tweaks ...func(*Fact)) Fact {
	f := Fact{
		GameURL:         url,
		EndTime:         end,
		TimeClass:       "blitz",
		Color:           color,
		Result:          result,
		Plies:           40,
		FeaturesVersion: FeaturesVersion,
	}
	for _, tweak := range tweaks {
		tweak(&f)
	}
	return f
}

func at(day, hour int) time.Time {
	return time.Date(2026, 1, day, hour, 0, 0, 0, time.UTC)
}

func intPtr(v int) *int { return &v }

func floatPtr(v float64) *float64 { return &v }

func TestDefaultScoringConfigIsValid(t *testing.T) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		t.Fatalf("DefaultScoringConfig() error = %v", err)
	}
	if cfg.Version != ScoringVersion {
		t.Errorf("version = %d, want %d", cfg.Version, ScoringVersion)
	}
	if len(cfg.Axes) != 6 || len(cfg.Insights) < 10 {
		t.Errorf("axes=%d insights=%d, want 6 and >=10", len(cfg.Axes), len(cfg.Insights))
	}
	if cfg.Facts != DefaultFactConfig() {
		t.Errorf("facts config = %+v, want embedded default", cfg.Facts)
	}
}

func TestLoadScoringConfigRejectsInvalid(t *testing.T) {
	valid, err := DefaultScoringConfig()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*ScorerConfig){
		"zero version":          func(c *ScorerConfig) { c.Version = 0 },
		"bad shrinkage":         func(c *ScorerConfig) { c.Shrinkage.Prior = 2 },
		"bad confidence":        func(c *ScorerConfig) { c.Confidence.HighAt = 10 },
		"bad rating":            func(c *ScorerConfig) { c.Rating.Max = c.Rating.Min },
		"bad rating min":        func(c *ScorerConfig) { c.Rating.Min = -1 },
		"first tier not zero":   func(c *ScorerConfig) { c.Tiers[0].Min = 5 },
		"bad ovr":               func(c *ScorerConfig) { c.OVR.RatingWeight = 0; c.OVR.AxesWeight = 0 },
		"bad conversion":        func(c *ScorerConfig) { c.Conversion.BlownWinRate.Hi = 0 },
		"bad facts":             func(c *ScorerConfig) { c.Facts.EarlyPlies = 0 },
		"unsorted tiers":        func(c *ScorerConfig) { c.Tiers[1].Min = c.Tiers[0].Min },
		"missing axis":          func(c *ScorerConfig) { c.Axes = c.Axes[:5] },
		"axis weight total":     func(c *ScorerConfig) { c.Axes[0].Components[0].Weight = 0.5 },
		"duplicate insight key": func(c *ScorerConfig) { c.Insights[1].Key = c.Insights[0].Key },
		"unknown axis metric":   func(c *ScorerConfig) { c.Axes[0].Components[0].Metric = "time_truble_rate" },
		"unknown insight metric": func(c *ScorerConfig) {
			c.Insights[0].Metric = "not_a_metric"
		},
		"session gap overflow": func(c *ScorerConfig) { c.SessionGapMinutes = int(maxSessionGapMinutes) + 1 },
		"parity ply":           func(c *ScorerConfig) { c.EarlyParity.Plies = 10 },
		"parity max negative":  func(c *ScorerConfig) { c.EarlyParity.MaxAbsBalance = -1 },
		"bad performance min":  func(c *ScorerConfig) { c.PerformanceRating.MinScore = 0 },
		"bad performance max":  func(c *ScorerConfig) { c.PerformanceRating.MaxScore = 1 },
		"huge ovr weight":      func(c *ScorerConfig) { c.OVR.RatingWeight = 1e300 },
		"negative ovr weight":  func(c *ScorerConfig) { c.OVR.AxesWeight = -1 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := valid
			cfg.Axes = append([]AxisConfig(nil), valid.Axes...)
			for i := range cfg.Axes {
				cfg.Axes[i].Components = append([]ComponentConfig(nil), valid.Axes[i].Components...)
			}
			cfg.Tiers = append([]TierConfig(nil), valid.Tiers...)
			cfg.Insights = append([]InsightRuleConfig(nil), valid.Insights...)
			mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatal("Validate() = nil, want error")
			}
		})
	}
}

func TestCompositesAndBoundaries(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	if got := normalize(5, 0, 10); got != 0.5 {
		t.Errorf("normalize mid = %v, want 0.5", got)
	}
	if got := normalize(-1, 0, 10); got != 0 {
		t.Errorf("normalize low = %v, want 0", got)
	}
	if got := normalize(11, 0, 10); got != 1 {
		t.Errorf("normalize high = %v, want 1", got)
	}
	if got := score99(0.5); got != 50 {
		t.Errorf("score99(0.5) = %d, want 50", got)
	}
	// k=8, prior=0.5: (n*v + 8*0.5) / (n+8).
	if got := scorer.shrink(1, 0); got != 0.5 {
		t.Errorf("shrink(1,0) = %v, want 0.5", got)
	}
	if got := scorer.shrink(1, 8); math.Abs(got-0.75) > 1e-9 {
		t.Errorf("shrink(1,8) = %v, want 0.75", got)
	}

	tiers := []struct {
		ovr  int
		want string
	}{
		{0, "walnut"}, {54, "walnut"}, {55, "brass"}, {69, "brass"},
		{70, "ivory"}, {84, "ivory"}, {85, "emerald"}, {99, "emerald"},
	}
	for _, tc := range tiers {
		if got := scorer.tier(tc.ovr); got != tc.want {
			t.Errorf("tier(%d) = %q, want %q", tc.ovr, got, tc.want)
		}
	}
}

func axes(values map[string]float64) map[string]axisOutcome {
	out := make(map[string]axisOutcome, len(values))
	for key, value := range values {
		out[key] = axisOutcome{key: key, value: value, available: true, n: 50}
	}
	return out
}

func TestArchetypeRules(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	allHigh := axes(map[string]float64{
		"attack": 0.90, "defence": 0.80, "opening": 0.75,
		"endgame": 0.70, "time_management": 0.66, "resilience": 0.72,
	})
	primary, secondary, provisional := scorer.archetype(90, allHigh, 100)
	if primary != "queen" || secondary != "king" || provisional {
		t.Errorf("queen case = %q/%q/%v, want queen/king/false", primary, secondary, provisional)
	}

	lowQueen := axes(map[string]float64{
		"attack": 0.90, "defence": 0.80, "opening": 0.75,
		"endgame": 0.70, "time_management": 0.82, "resilience": 0.50,
	})
	primary, _, _ = scorer.archetype(90, lowQueen, 100)
	if primary != "knight" {
		t.Errorf("low-axis queen case = %q, want knight", primary)
	}

	dominant := axes(map[string]float64{
		"attack": 0.90, "defence": 0.50, "opening": 0.40,
		"endgame": 0.30, "time_management": 0.20, "resilience": 0.10,
	})
	primary, secondary, provisional = scorer.archetype(60, dominant, 100)
	if primary != "knight" || provisional {
		t.Errorf("dominant case = %q provisional=%v, want knight/false", primary, provisional)
	}
	if secondary != "king" {
		t.Errorf("dominant secondary = %q, want king", secondary)
	}

	tied := axes(map[string]float64{
		"attack": 0.80, "defence": 0.78, "opening": 0.70,
		"endgame": 0.60, "time_management": 0.50, "resilience": 0.40,
	})
	primary, _, provisional = scorer.archetype(60, tied, 100)
	if primary != "pawn" || !provisional {
		t.Errorf("tied case = %q provisional=%v, want pawn/true", primary, provisional)
	}

	small := axes(map[string]float64{
		"attack": 0.90, "defence": 0.50, "opening": 0.40,
		"endgame": 0.30, "time_management": 0.20, "resilience": 0.10,
	})
	_, _, provisional = scorer.archetype(60, small, 5)
	if !provisional {
		t.Error("small sample was not provisional")
	}

	primary, _, provisional = scorer.archetype(60, axes(map[string]float64{"time_management": 0.90, "attack": 0.20, "defence": 0.30, "opening": 0.10, "endgame": 0.40, "resilience": 0.50}), 100)
	if primary != "pawn" || provisional {
		t.Errorf("time-management leader = %q provisional=%v, want pawn/false", primary, provisional)
	}
}

func TestMetricsRatesAndScores(t *testing.T) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		t.Fatal(err)
	}
	facts := []Fact{
		testFact("1", at(1, 10), White, Win, func(f *Fact) {
			f.OwnRating, f.OppRating = intPtr(1500), intPtr(1600)
			f.Plies = 30
		}),
		testFact("2", at(1, 11), Black, Loss, func(f *Fact) {
			f.OwnRating, f.OppRating = intPtr(1490), intPtr(1400)
			f.Plies = 60
			f.OwnResultCode = "timeout"
		}),
		testFact("3", at(1, 12), White, Draw, func(f *Fact) {
			f.OwnRating, f.OppRating = intPtr(1510), intPtr(1520)
			f.Plies = 50
		}),
		testFact("4", at(1, 13), Black, Win, func(f *Fact) {
			f.OwnRating, f.OppRating = intPtr(1500), intPtr(1550)
			f.Plies = 45
		}),
	}
	m := computeMetrics(facts, cfg)

	want := map[string]float64{
		"win_rate": 0.5, "draw_rate": 0.25, "loss_rate": 0.25, "score": 0.625,
		"score_white": 0.75, "score_black": 0.5, "score_vs_higher": 0.833333,
		"timeout_loss_rate": 0.25,
	}
	for key, value := range want {
		metric, ok := m[key]
		if !ok {
			t.Errorf("missing metric %q", key)
			continue
		}
		if math.Abs(metric.Value-value) > 1e-9 {
			t.Errorf("%s = %v, want %v", key, metric.Value, value)
		}
		if metric.N <= 0 {
			t.Errorf("%s has n=%d", key, metric.N)
		}
	}
	if _, ok := m["performance_rating"]; !ok {
		t.Error("performance_rating missing")
	}
	if got := m["avg_loss_length"]; got.Value != 60 || got.N != 1 {
		t.Errorf("avg_loss_length = %+v, want 60/1", got)
	}
	if got := m["time_trouble_rate"]; got.N != 0 {
		t.Errorf("time_trouble_rate should be absent without clocks, got %+v", got)
	}
	if got := m["early_parity_rate"]; got.N != 0 {
		t.Errorf("early_parity_rate should be absent without balance data, got %+v", got)
	}
}

func TestMetricsOpeningsPerColor(t *testing.T) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		t.Fatal(err)
	}
	facts := []Fact{
		testFact("1", at(1, 10), White, Win, func(f *Fact) { f.ECO = "B01" }),
		testFact("2", at(1, 11), White, Win, func(f *Fact) { f.ECO = "B01" }),
		testFact("3", at(1, 12), White, Loss, func(f *Fact) { f.ECO = "C20" }),
		testFact("4", at(1, 13), Black, Win, func(f *Fact) { f.ECO = "D00" }),
		testFact("5", at(1, 14), Black, Draw, func(f *Fact) { f.ECO = "D00" }),
		testFact("6", at(1, 15), Black, Loss, func(f *Fact) { f.ECO = "E60" }),
	}
	m := computeMetrics(facts, cfg)

	// White counts: B01=2, C20=1 -> HHI=5/9, entropy=0.9183.
	// Black counts: D00=2, E60=1 -> same, so the per-colour average is unchanged.
	if got := m["opening_concentration"].Value; math.Abs(got-5.0/9.0) > 1e-6 {
		t.Errorf("opening_concentration = %v, want %v", got, 5.0/9.0)
	}
	if got := m["opening_breadth"].Value; math.Abs(got-0.918295834) > 1e-6 {
		t.Errorf("opening_breadth = %v, want 0.9183", got)
	}
	if got := m["score_most_played_openings"]; math.Abs(got.Value-0.875) > 1e-9 || got.N != 4 {
		t.Errorf("score_most_played_openings = %+v, want 0.875/4", got)
	}
}

func TestMetricsClockEndgameAndSwing(t *testing.T) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		t.Fatal(err)
	}
	facts := []Fact{
		testFact("1", at(1, 10), White, Win, func(f *Fact) {
			f.ClockAvailable, f.TimeTrouble = true, true
			f.MinClockRatio = floatPtr(0.05)
			f.EndgameReached = true
			f.MaxDeficit = 4
			f.Comeback = true
			f.MaxAdvantage = 5
		}),
		testFact("2", at(1, 11), White, Draw, func(f *Fact) {
			f.ClockAvailable = true
			f.MinClockRatio = floatPtr(0.2)
			f.EndgameReached = true
			f.MaxDeficit = 5
			f.MaxAdvantage = 6
			f.BlownWin = true
		}),
		testFact("3", at(1, 12), White, Loss, func(f *Fact) {
			f.ClockAvailable = true
			f.MinClockRatio = floatPtr(0.3)
			f.MaxDeficit = 2
			f.Plies = 20
		}),
	}
	m := computeMetrics(facts, cfg)
	if got := m["time_trouble_rate"]; math.Abs(got.Value-1.0/3.0) > 1e-6 || got.N != 3 {
		t.Errorf("time_trouble_rate = %+v, want 1/3 n=3", got)
	}
	if got := m["early_collapse_rate"]; math.Abs(got.Value-1.0/3.0) > 1e-6 || got.N != 3 {
		t.Errorf("early_collapse_rate = %+v, want 1/3 n=3", got)
	}
	if got := m["save_rate"]; math.Abs(got.Value-1.0) > 1e-9 || got.N != 2 {
		t.Errorf("save_rate = %+v, want 1.0 n=2", got)
	}
	if got := m["comeback_rate"]; math.Abs(got.Value-0.5) > 1e-9 || got.N != 2 {
		t.Errorf("comeback_rate = %+v, want 0.5 n=2", got)
	}
	if got := m["blown_win_rate"]; math.Abs(got.Value-0.5) > 1e-9 || got.N != 2 {
		t.Errorf("blown_win_rate = %+v, want 0.5 n=2", got)
	}
	if got := m["endgame_conversion"]; math.Abs(got.Value-0.5) > 1e-9 || got.N != 2 {
		t.Errorf("endgame_conversion = %+v, want 0.5 n=2", got)
	}
	if got := m["endgame_hold"]; math.Abs(got.Value-1.0) > 1e-9 || got.N != 2 {
		t.Errorf("endgame_hold = %+v, want 1.0 n=2", got)
	}
	if got := m["endgame_score"]; math.Abs(got.Value-0.75) > 1e-9 || got.N != 2 {
		t.Errorf("endgame_score = %+v, want 0.75 n=2", got)
	}
}

func TestMetricsSessionAndMonthlyConsistency(t *testing.T) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		t.Fatal(err)
	}
	facts := []Fact{
		testFact("1", time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), White, Loss),
		testFact("2", time.Date(2026, 1, 1, 10, 20, 0, 0, time.UTC), White, Win),
		testFact("3", time.Date(2026, 1, 1, 10, 40, 0, 0, time.UTC), White, Loss),
		// Still within 30 minutes of the previous game: same session.
		testFact("4", time.Date(2026, 1, 1, 10, 55, 0, 0, time.UTC), White, Win),
		testFact("5", time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), White, Win),
		testFact("6", time.Date(2026, 1, 1, 14, 0, 0, 0, time.UTC), White, Loss),
		// Directly after a loss but over 30 minutes later: not the same session.
		testFact("7", time.Date(2026, 1, 1, 15, 0, 0, 0, time.UTC), White, Win),
		testFact("8", time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC), White, Draw),
	}
	m := computeMetrics(facts, cfg)
	if got := m["post_loss_score"]; math.Abs(got.Value-1.0) > 1e-9 || got.N != 2 {
		t.Errorf("post_loss_score = %+v, want 1.0 n=2", got)
	}
	// January score = 4/7, February score = 0.5; stddev = 1/28.
	if got := m["monthly_consistency"]; math.Abs(got.Value-(1.0-1.0/28.0)) > 1e-6 || got.N != 2 {
		t.Errorf("monthly_consistency = %+v, want %v n=2", got, 1.0-1.0/28.0)
	}
}

func TestMetricsTimeTroubleRequiresMeasuredRatio(t *testing.T) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		t.Fatal(err)
	}
	facts := []Fact{
		testFact("1", at(1, 10), White, Win, func(f *Fact) {
			f.ClockAvailable, f.TimeTrouble = true, true
			f.MinClockRatio = floatPtr(0)
		}),
		// Clock comments exist but the starting time is unknown: no ratio, so
		// this game must not count in the time-trouble denominator.
		testFact("2", at(1, 11), White, Win, func(f *Fact) {
			f.ClockAvailable = true
		}),
	}
	m := computeMetrics(facts, cfg)
	got, ok := m["time_trouble_rate"]
	if !ok || got.N != 1 || math.Abs(got.Value-1) > 1e-9 {
		t.Errorf("time_trouble_rate = %+v, want 1 n=1", got)
	}
}

func TestMetricsEarlyParity(t *testing.T) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		t.Fatal(err)
	}
	facts := []Fact{
		testFact("1", at(1, 10), White, Win, func(f *Fact) { f.BalanceAt20 = intPtr(0) }),
		testFact("2", at(1, 11), White, Draw, func(f *Fact) { f.BalanceAt20 = intPtr(-1) }),
		testFact("3", at(1, 12), White, Loss, func(f *Fact) { f.BalanceAt20 = intPtr(3) }),
	}
	m := computeMetrics(facts, cfg)
	if got := m["early_parity_rate"]; math.Abs(got.Value-2.0/3.0) > 1e-6 || got.N != 3 {
		t.Errorf("early_parity_rate = %+v, want 2/3 n=3", got)
	}
}

func TestInsightSelection(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	metrics := map[string]Metric{
		"endgame_conversion": {Value: 0.95, N: 40},
		"time_trouble_rate":  {Value: 0.95, N: 40},
		"score_black":        {Value: 0.60, N: 40},
	}
	strength := scorer.strength(metrics)
	if strength.Key != "endgame_conversion" || strength.Label == "" {
		t.Errorf("strength = %+v, want endgame_conversion", strength)
	}
	weakness := scorer.weakness(metrics, strength)
	if weakness.Key != "time_management" {
		t.Errorf("weakness = %+v, want time_management", weakness)
	}
	if weakness.Evidence["time_trouble_rate"] != 0.95 {
		t.Errorf("weakness evidence = %+v", weakness.Evidence)
	}

	empty := scorer.strength(map[string]Metric{})
	if empty.Key != "not_enough_data" {
		t.Errorf("empty strength = %+v", empty)
	}
	if got := scorer.weakness(map[string]Metric{}, empty); got.Key != "not_enough_data" {
		t.Errorf("empty weakness = %+v", got)
	}
}

func TestAnalyzeIsDeterministicAndComplete(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	facts := make([]Fact, 0, 50)
	for i := range 50 {
		result := Win
		switch i % 5 {
		case 3:
			result = Draw
		case 4:
			result = Loss
		}
		color := White
		if i%2 == 1 {
			color = Black
		}
		end := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC).Add(time.Duration(i) * 15 * time.Minute)
		facts = append(facts, testFact(strings.Repeat("x", i+1), end, color, result, func(f *Fact) {
			f.ECO = []string{"B01", "C20", "D00"}[i%3]
			f.OwnRating, f.OppRating = intPtr(1500), intPtr(1500+i)
			f.Captures30, f.Checks30 = i%5, i%3
			f.CastledSide = "king"
			f.OppositeCastling = i%4 == 0
			f.ClockAvailable = true
			f.TimeTrouble = i%7 == 0
			f.BalanceAt20 = intPtr(i%5 - 2)
			if i%5 == 0 {
				f.EndgameReached = true
				f.EndgameEntryBalance = 2
			}
			if result == Win && i%4 == 0 {
				f.WonByMate = true
			}
		}))
	}
	in := Input{
		Player:  Player{Username: "test", DisplayUsername: "Test", ProfileURL: "https://www.chess.com/member/test"},
		Facts:   facts,
		Ratings: Ratings{Current: 1500, Peak: 1600},
		AsOf:    time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}
	first, err := scorer.Analyze(in)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	second, err := scorer.Analyze(in)
	if err != nil {
		t.Fatalf("Analyze() second error = %v", err)
	}
	a, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("marshal first analysis: %v", err)
	}
	b, err := json.Marshal(second)
	if err != nil {
		t.Fatalf("marshal second analysis: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("Analyze() is not deterministic")
	}
	if len(first.Radar) != 6 || !radarComplete(first.Radar) {
		t.Errorf("radar = %+v, want six unique axes", first.Radar)
	}
	for _, axis := range first.Radar {
		if !axis.Available {
			t.Errorf("axis %q unexpectedly unavailable", axis.Axis)
		}
	}
	if first.Card.OVR < 0 || first.Card.OVR > 99 {
		t.Errorf("OVR = %d", first.Card.OVR)
	}
	if first.Confidence.Level != "medium" || first.Confidence.Games != 50 {
		t.Errorf("confidence = %+v, want medium/50", first.Confidence)
	}
	if first.DataThrough != "2026-01-01T22:15:00Z" {
		t.Errorf("data through = %q", first.DataThrough)
	}
}

func TestRescoreMatchesAnalyze(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	facts := make([]Fact, 0, 40)
	for i := range 40 {
		result := Win
		switch i % 3 {
		case 1:
			result = Draw
		case 2:
			result = Loss
		}
		end := time.Date(2026, 1, 1+i%28, 10+i%12, 0, 0, 0, time.UTC)
		facts = append(facts, testFact(fmt.Sprintf("%d", i), end, Color([]string{"white", "black"}[i%2]), result, func(f *Fact) {
			f.OppRating = intPtr(1400 + i*5)
			f.OwnRating = intPtr(1450 + i*3)
		}))
	}
	in := Input{Player: Player{Username: "rescore"}, Facts: facts, Ratings: Ratings{Current: 1500}, AsOf: at(2, 10)}
	got, err := scorer.Analyze(in)
	if err != nil {
		t.Fatal(err)
	}
	metrics := computeMetrics(facts, scorer.cfg)
	card, radar := scorer.Rescore(metrics, 1500, len(facts))
	if !reflect.DeepEqual(card, got.Card) {
		t.Errorf("Rescore card = %+v, want %+v", card, got.Card)
	}
	if !reflect.DeepEqual(radar, got.Radar) {
		t.Errorf("Rescore radar = %+v, want %+v", radar, got.Radar)
	}
}

func TestAnalyzeExcludesUnavailableAxes(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	in := Input{
		Player: Player{Username: "test"},
		Facts:  []Fact{testFact("1", at(1, 10), White, Win)},
		AsOf:   at(2, 10),
	}
	got, err := scorer.Analyze(in)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	status := make(map[string]RadarAxis, 6)
	for _, axis := range got.Radar {
		status[axis.Axis] = axis
	}
	for _, key := range []string{"opening", "endgame", "resilience"} {
		axis, ok := status[key]
		if !ok {
			t.Fatalf("missing axis %q", key)
		}
		if axis.Available {
			t.Errorf("axis %q should be unavailable for one sparse fact", key)
		}
	}
	if got.Confidence.Level != "low" {
		t.Errorf("confidence = %q, want low", got.Confidence.Level)
	}
	if !got.Card.Provisional {
		t.Error("card should be provisional with one fact")
	}
}

func TestAnalyzeErrors(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scorer.Analyze(Input{}); !errors.Is(err, ErrNoGames) {
		t.Errorf("empty Analyze error = %v, want ErrNoGames", err)
	}
	in := Input{Facts: []Fact{testFact("1", at(1, 10), White, Win)}}
	if _, err := scorer.Analyze(in); err == nil {
		t.Error("Analyze() accepted a zero AsOf")
	}
}

func TestAnalyzeGolden(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "erik_2014_01_05_fact.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fact Fact
	if err := json.Unmarshal(raw, &fact); err != nil {
		t.Fatal(err)
	}
	in := Input{
		Player: Player{
			Username:        "erik",
			DisplayUsername: "Erik",
			PlayerID:        1,
			ProfileURL:      "https://www.chess.com/member/erik",
			Status:          "premium",
		},
		Facts:   []Fact{fact},
		Ratings: Ratings{Current: 1691, Peak: 2600},
		AsOf:    time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
	}
	got, err := scorer.Analyze(in)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	encoded, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	golden := filepath.Join("testdata", "erik_2014_01_05_analysis.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with UPDATE_GOLDEN=1 to create): %v", err)
	}
	if !reflect.DeepEqual(encoded, want) {
		t.Fatalf("analysis golden mismatch\n--- got ---\n%s\n--- want ---\n%s", encoded, want)
	}
}

func BenchmarkAnalyze(b *testing.B) {
	scorer, err := DefaultScorer()
	if err != nil {
		b.Fatal(err)
	}
	facts := make([]Fact, 0, 200)
	for i := range 200 {
		result := Win
		if i%3 == 0 {
			result = Loss
		}
		facts = append(facts, testFact(strings.Repeat("g", i+1), at(1+i/20, i%20), White, result, func(f *Fact) {
			f.OwnRating, f.OppRating = intPtr(1500), intPtr(1500)
		}))
	}
	in := Input{Facts: facts, Ratings: Ratings{Current: 1500}, AsOf: at(28, 23)}
	b.ResetTimer()
	for range b.N {
		if _, err := scorer.Analyze(in); err != nil {
			b.Fatal(err)
		}
	}
}

func TestComponentAndAxisScores(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	metric := Metric{Value: 0.5, N: 10}
	value, ok := scorer.componentScore(metric, 0, 1, true)
	if !ok || math.Abs(value-0.5) > 1e-9 {
		t.Errorf("componentScore(higher) = %v/%v, want 0.5/true", value, ok)
	}
	inverted, ok := scorer.componentScore(Metric{Value: 0.5, N: 10}, 0, 1, false)
	if !ok || math.Abs(inverted-0.5) > 1e-9 {
		t.Errorf("componentScore(inverted) = %v/%v, want 0.5/true", inverted, ok)
	}
	if _, ok := scorer.componentScore(Metric{Value: 0.5, N: 0}, 0, 1, true); ok {
		t.Error("zero-sample component was available")
	}

	axis := AxisConfig{
		Name: "attack",
		Components: []ComponentConfig{
			{Metric: "a", Weight: 0.6, Lo: 0, Hi: 1, HigherBetter: true, MinN: 1},
			{Metric: "b", Weight: 0.4, Lo: 0, Hi: 1, HigherBetter: true, MinN: 1},
		},
	}
	outcome := scorer.axisScore(axis, map[string]Metric{
		"a": {Value: 1, N: 10},
		"b": {Value: 0.5, N: 10},
	})
	if !outcome.available || math.Abs(outcome.value-2.0/3.0) > 1e-9 {
		t.Errorf("axisScore = %+v, want available 2/3", outcome)
	}

	// A component below its minimum sample size is skipped, not zero-filled.
	partial := scorer.axisScore(axis, map[string]Metric{
		"a": {Value: 1, N: 10},
		"b": {Value: 0.1, N: 0},
	})
	if !partial.available || math.Abs(partial.value-7.0/9.0) > 1e-9 {
		t.Errorf("partial axisScore = %+v, want available 7/9", partial)
	}
	if missing := scorer.axisScore(axis, nil); missing.available {
		t.Errorf("missing axisScore = %+v, want unavailable", missing)
	}
}

func TestCompositeScores(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	rating, ok := scorer.ratingScore(1600)
	if !ok || math.Abs(rating-49.5) > 1e-9 {
		t.Errorf("ratingScore(1600) = %v/%v, want 49.5", rating, ok)
	}
	if score, ok := scorer.ratingScore(0); ok {
		t.Errorf("ratingScore(0) = %v/%v, want unavailable", score, ok)
	}
	if score, _ := scorer.ratingScore(100); score != 0 {
		t.Errorf("ratingScore(100) = %v, want clamped 0", score)
	}
	if score, _ := scorer.ratingScore(3000); score != 99 {
		t.Errorf("ratingScore(3000) = %v, want clamped 99", score)
	}

	fullAxes := axes(map[string]float64{"attack": 0.5, "defence": 0.5})
	if got := scorer.overallScore(49.5, true, fullAxes, 50, true); got != 50 {
		t.Errorf("overallScore balanced = %d, want 50", got)
	}
	if got := scorer.overallScore(0, false, axes(map[string]float64{"attack": 0.4, "defence": 0.6}), 0, false); got != 50 {
		t.Errorf("overallScore without rating or MNT = %d, want 50", got)
	}
	if got := scorer.overallScore(70, true, nil, 0, false); got != 70 {
		t.Errorf("overallScore rating-only = %d, want 70", got)
	}
	if got := scorer.overallScore(0, false, nil, 0, false); got != 0 {
		t.Errorf("overallScore empty = %d, want 0", got)
	}

	mnt, ok := scorer.mntScore(map[string]axisOutcome{
		"time_management": {value: 0.8, available: true},
		"resilience":      {value: 0.6, available: true},
	}, 0.5, true)
	if !ok || mnt != 63 {
		t.Errorf("mntScore = %d/%v, want 63/true", mnt, ok)
	}
	if _, ok := scorer.mntScore(nil, 0, false); ok {
		t.Error("mntScore was available with no inputs")
	}

	conversion, ok := scorer.conversionScore(map[string]Metric{
		"blown_win_rate":     {Value: 0.1, N: 10},
		"endgame_conversion": {Value: 0.5, N: 10},
	})
	if !ok || math.Abs(conversion-0.6848723723723724) > 1e-6 {
		t.Errorf("conversionScore = %v/%v, want 0.6849/true", conversion, ok)
	}
	if _, ok := scorer.conversionScore(map[string]Metric{
		"blown_win_rate": {Value: 0.1, N: 4},
	}); ok {
		t.Error("conversionScore was available below min_n")
	}
}

func TestConfidenceBoundaries(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		games int
		want  string
	}{{0, "low"}, {29, "low"}, {30, "medium"}, {99, "medium"}, {100, "high"}, {250, "high"}}
	for _, tc := range cases {
		if got := scorer.confidence(tc.games); got.Level != tc.want || got.Games != tc.games {
			t.Errorf("confidence(%d) = %+v, want %s", tc.games, got, tc.want)
		}
	}
}

func TestAnalyzeDoesNotMutateInput(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	facts := []Fact{
		testFact("2", at(1, 11), White, Win),
		testFact("1", at(1, 10), White, Loss),
	}
	before := append([]Fact(nil), facts...)
	if _, err := scorer.Analyze(Input{Facts: facts, AsOf: at(2, 10)}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(facts, before) {
		t.Errorf("Analyze mutated input: got %+v want %+v", facts, before)
	}
}

func TestScorerConstruction(t *testing.T) {
	if _, err := NewScorer(ScorerConfig{}); err == nil {
		t.Error("NewScorer accepted an empty config")
	}
	if _, err := LoadScoringConfig([]byte("{")); err == nil {
		t.Error("LoadScoringConfig accepted malformed JSON")
	}
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	if scorer.Config().Version != ScoringVersion {
		t.Errorf("Config().Version = %d, want %d", scorer.Config().Version, ScoringVersion)
	}
	cfg := scorer.Config()
	cfg.Axes[0].Components[0].Weight = 99
	cfg.Tiers[0].Name = "mutated"
	if scorer.Config().Axes[0].Components[0].Weight == 99 || scorer.Config().Tiers[0].Name == "mutated" {
		t.Error("Config() exposed mutable storage")
	}

	// NewScorer must also take its own copy of the caller's config.
	input := scorer.Config()
	built, err := NewScorer(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Axes[0].Components[0].Weight = 42
	input.Tiers[0].Name = "changed"
	if got := built.Config(); got.Axes[0].Components[0].Weight == 42 || got.Tiers[0].Name == "changed" {
		t.Error("NewScorer retained the caller's slices")
	}
}

func TestOverallScoreHandlesHugeWeights(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	cfg := scorer.Config()
	cfg.OVR.RatingWeight = 1e300
	cfg.OVR.AxesWeight = 3e300
	if _, err := NewScorer(cfg); err == nil {
		t.Fatal("NewScorer accepted weights above maxWeight")
	}
	cfg.OVR.RatingWeight = maxWeight
	cfg.OVR.AxesWeight = maxWeight / 2
	custom, err := NewScorer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	axes := map[string]axisOutcome{
		"attack":  {key: "attack", value: 0.8, available: true},
		"defence": {key: "defence", value: 0.8, available: true},
	}
	ovr := custom.overallScore(90, true, axes, 80, true)
	if ovr <= 0 || ovr > 99 {
		t.Errorf("overallScore with large weights = %d", ovr)
	}
}

func TestArchetypeWithoutAxes(t *testing.T) {
	scorer, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	primary, secondary, provisional := scorer.archetype(50, nil, 100)
	if primary != "pawn" || secondary != "" || !provisional {
		t.Errorf("archetype(nil) = %q/%q/%v, want pawn/\"\"/true", primary, secondary, provisional)
	}
	if got := normalize(5, 10, 10); got != 0 {
		t.Errorf("normalize degenerate = %v, want 0", got)
	}
	if got := secondHighest(nil); got != (axisOutcome{}) {
		t.Errorf("secondHighest(nil) = %+v, want zero", got)
	}
}

func TestInsightTieBreakAndSingleCandidate(t *testing.T) {
	base, err := DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	// Two rules with identical metric and bounds produce exactly equal scores;
	// the lexicographically smaller key must win.
	cfg := base.Config()
	cfg.Insights = []InsightRuleConfig{
		{Key: "alpha", Metric: "score", Strength: "Alpha", Weakness: "Alpha", Lo: 0.3, Hi: 0.7, HigherBetter: true, MinN: 10},
		{Key: "beta", Metric: "score", Strength: "Beta", Weakness: "Beta", Lo: 0.3, Hi: 0.7, HigherBetter: true, MinN: 10},
	}
	scorer, err := NewScorer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	metrics := map[string]Metric{"score": {Value: 0.5, N: 40}}
	if got := scorer.strength(metrics); got.Key != "alpha" {
		t.Errorf("tie strength = %q, want alpha", got.Key)
	}
	if got := scorer.weakness(metrics, Insight{Key: "alpha"}); got.Key != "beta" {
		t.Errorf("tie weakness = %q, want beta", got.Key)
	}

	scorer, err = DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	only := map[string]Metric{"endgame_conversion": {Value: 0.9, N: 40}}
	strength := scorer.strength(only)
	if strength.Key != "endgame_conversion" {
		t.Fatalf("strength = %+v", strength)
	}
	if weakness := scorer.weakness(only, strength); weakness.Key != "not_enough_data" {
		t.Errorf("single-candidate weakness = %+v, want not enough data", weakness)
	}
}
