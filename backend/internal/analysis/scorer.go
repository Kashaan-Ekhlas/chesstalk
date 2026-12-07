package analysis

import (
	"errors"
	"math"
	"sort"
	"time"
)

// ErrNoGames is returned when there are no facts to analyse.
var ErrNoGames = errors.New("no games to analyse")

// Input is everything the pure analysis engine needs. AsOf must be supplied by
// the caller so tests and reanalysis remain deterministic.
type Input struct {
	Player  Player
	Facts   []Fact
	Window  Window
	Ratings Ratings
	AsOf    time.Time
}

// Scorer turns facts into the stable PlayerAnalysis contract.
type Scorer struct {
	cfg ScorerConfig
}

// NewScorer validates cfg and returns a scorer.
func NewScorer(cfg ScorerConfig) (*Scorer, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Scorer{cfg: cfg.clone()}, nil
}

// DefaultScorer loads the embedded scoring configuration.
func DefaultScorer() (*Scorer, error) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		return nil, err
	}
	return NewScorer(cfg)
}

// Config returns a deep copy of the scoring config, so callers cannot mutate
// the engine's rules.
func (s *Scorer) Config() ScorerConfig {
	return s.cfg.clone()
}

// Analyze computes the complete deterministic analysis. It never performs I/O,
// reads the clock or mutates its input.
func (s *Scorer) Analyze(in Input) (PlayerAnalysis, error) {
	if len(in.Facts) == 0 {
		return PlayerAnalysis{}, ErrNoGames
	}
	if in.AsOf.IsZero() {
		return PlayerAnalysis{}, errors.New("analysis time is required")
	}
	facts := append([]Fact(nil), in.Facts...)
	sort.SliceStable(facts, func(i, j int) bool {
		if facts[i].EndTime.Equal(facts[j].EndTime) {
			return facts[i].GameURL < facts[j].GameURL
		}
		return facts[i].EndTime.Before(facts[j].EndTime)
	})

	metrics := computeMetrics(facts, s.cfg)
	card, radar := s.score(metrics, in.Ratings.Current, len(facts))

	return PlayerAnalysis{
		SchemaVersion:  SchemaVersion,
		ScoringVersion: s.cfg.Version,
		Player:         in.Player,
		Window:         buildWindow(in, facts),
		AsOf:           in.AsOf.UTC().Format(time.RFC3339),
		DataThrough:    latestEndTime(facts).Format(time.RFC3339),
		Confidence:     s.confidence(len(facts)),
		Card:           card,
		Radar:          radar,
		Metrics:        metrics,
		Ratings:        in.Ratings,
		Insights:       nil,
	}, nil
}

// Rescore recomputes the card and radar from metrics produced by an earlier
// analysis. Calibration uses it to evaluate new bounds over the same sample
// without fetching games again. Metrics are bound-independent.
func (s *Scorer) Rescore(metrics map[string]Metric, rating, games int) (Card, []RadarAxis) {
	return s.score(metrics, rating, games)
}

func (s *Scorer) score(metrics map[string]Metric, rating, games int) (Card, []RadarAxis) {
	axes := s.computeAxes(metrics)
	atk := axisValue(axes["attack"])
	def := axisValue(axes["defence"])
	conversion, conversionOK := s.conversionScore(metrics)
	mnt, mntOK := s.mntScore(axes, conversion, conversionOK)
	ratingScore, ratingOK := s.ratingScore(rating)
	ovr := s.overallScore(ratingScore, ratingOK, axes, mnt, mntOK)

	strength := s.strength(metrics)
	card := Card{
		OVR:       ovr,
		ATK:       atk,
		DEF:       def,
		MNT:       mnt,
		Tier:      s.tier(ovr),
		Strength:  strength,
		Weakness:  s.weakness(metrics, strength),
		Archetype: "pawn",
	}
	card.Archetype, card.SecondaryArchetype, card.Provisional = s.archetype(ovr, axes, games)
	if games < s.cfg.ProvisionalBelow {
		card.Provisional = true
	}
	return card, radarAxes(axes)
}

func (s *Scorer) computeAxes(metrics map[string]Metric) map[string]axisOutcome {
	out := make(map[string]axisOutcome, len(s.cfg.Axes))
	for i := range s.cfg.Axes {
		cfg := &s.cfg.Axes[i]
		out[cfg.Name] = s.axisScore(*cfg, metrics)
	}
	return out
}

func (s *Scorer) axisScore(axis AxisConfig, metrics map[string]Metric) axisOutcome {
	var weighted float64
	var weightSum float64
	var maxN int
	for i := range axis.Components {
		component := &axis.Components[i]
		metric, ok := metrics[component.Metric]
		if !ok || metric.N < component.MinN {
			continue
		}
		value, ok := s.componentScore(metric, component.Lo, component.Hi, component.HigherBetter)
		if !ok {
			continue
		}
		weighted += value * component.Weight
		weightSum += component.Weight
		if metric.N > maxN {
			maxN = metric.N
		}
	}
	if weightSum == 0 {
		return axisOutcome{key: axis.Name}
	}
	return axisOutcome{
		key:       axis.Name,
		value:     weighted / weightSum,
		available: true,
		n:         maxN,
	}
}

func (s *Scorer) componentScore(metric Metric, lo, hi float64, higherBetter bool) (float64, bool) {
	if metric.N <= 0 || hi <= lo {
		return 0, false
	}
	value := normalize(metric.Value, lo, hi)
	if !higherBetter {
		value = 1 - value
	}
	return s.shrink(value, metric.N), true
}

func (s *Scorer) shrink(value float64, n int) float64 {
	if s.cfg.Shrinkage.K <= 0 {
		return clamp(value, 0, 1)
	}
	if n <= 0 {
		return clamp(s.cfg.Shrinkage.Prior, 0, 1)
	}
	return clamp((float64(n)*value+s.cfg.Shrinkage.K*s.cfg.Shrinkage.Prior)/(float64(n)+s.cfg.Shrinkage.K), 0, 1)
}

func (s *Scorer) conversionScore(metrics map[string]Metric) (float64, bool) {
	parts := []struct {
		metric string
		cfg    ConversionComponentConfig
	}{
		{"blown_win_rate", s.cfg.Conversion.BlownWinRate},
		{"endgame_conversion", s.cfg.Conversion.EndgameConversion},
	}
	var total, weights float64
	for _, part := range parts {
		if part.cfg.Weight <= 0 {
			continue
		}
		metric, ok := metrics[part.metric]
		if !ok || metric.N < part.cfg.MinN {
			continue
		}
		value, ok := s.componentScore(metric, part.cfg.Lo, part.cfg.Hi, part.cfg.HigherBetter)
		if !ok {
			continue
		}
		total += value * part.cfg.Weight
		weights += part.cfg.Weight
	}
	if weights == 0 {
		return 0, false
	}
	return total / weights, true
}

func (s *Scorer) mntScore(axes map[string]axisOutcome, conversion float64, conversionOK bool) (int, bool) {
	parts := []struct {
		outcome axisOutcome
		weight  float64
	}{
		{axes["time_management"], s.cfg.MNT.TimeManagement},
		{axes["resilience"], s.cfg.MNT.Resilience},
	}
	if conversionOK {
		parts = append(parts, struct {
			outcome axisOutcome
			weight  float64
		}{axisOutcome{value: conversion, available: true}, s.cfg.MNT.Conversion})
	}
	var total, weights float64
	for _, part := range parts {
		if !part.outcome.available || part.weight <= 0 {
			continue
		}
		total += part.outcome.value * part.weight
		weights += part.weight
	}
	if weights == 0 {
		return 0, false
	}
	return score99(total / weights), true
}

func (s *Scorer) ratingScore(rating int) (float64, bool) {
	if rating <= 0 {
		return 0, false
	}
	return normalize(float64(rating), float64(s.cfg.Rating.Min), float64(s.cfg.Rating.Max)) * 99, true
}

func (s *Scorer) overallScore(ratingScore float64, ratingOK bool, axes map[string]axisOutcome, mnt int, mntOK bool) int {
	// Only available axes enter the composite; unavailable axes must never be
	// zero-filled and drag the card down.
	axisValues := make([]int, 0, 3)
	for _, key := range []string{"attack", "defence"} {
		if axis, ok := axes[key]; ok && axis.available {
			axisValues = append(axisValues, axisValue(axis))
		}
	}
	if mntOK {
		axisValues = append(axisValues, mnt)
	}

	if len(axisValues) == 0 {
		if !ratingOK {
			return 0
		}
		return int(math.Round(clamp(ratingScore, 0, 99)))
	}
	var axisMean float64
	for _, v := range axisValues {
		axisMean += float64(v)
	}
	axisMean /= float64(len(axisValues))

	if !ratingOK {
		return int(math.Round(clamp(axisMean, 0, 99)))
	}
	// Scale the weights by the larger one before blending. This preserves their
	// ratio and cannot overflow even when both are large.
	scale := math.Max(s.cfg.OVR.RatingWeight, s.cfg.OVR.AxesWeight)
	ratingWeight := s.cfg.OVR.RatingWeight / scale
	axesWeight := s.cfg.OVR.AxesWeight / scale
	value := (ratingWeight*ratingScore + axesWeight*axisMean) / (ratingWeight + axesWeight)
	return int(math.Round(clamp(value, 0, 99)))
}

func (s *Scorer) confidence(games int) Confidence {
	level := "high"
	if games < s.cfg.Confidence.LowBelow {
		level = "low"
	} else if games < s.cfg.Confidence.HighAt {
		level = "medium"
	}
	return Confidence{Level: level, Games: games}
}

func (s *Scorer) tier(ovr int) string {
	name := s.cfg.Tiers[0].Name
	for _, tier := range s.cfg.Tiers {
		if ovr >= tier.Min {
			name = tier.Name
		}
	}
	return name
}

func (s *Scorer) archetype(ovr int, axes map[string]axisOutcome, games int) (primary, secondary string, provisional bool) {
	order := []string{"attack", "defence", "opening", "endgame", "time_management", "resilience"}
	available := make([]axisOutcome, 0, len(order))
	for _, key := range order {
		if axis, ok := axes[key]; ok && axis.available {
			available = append(available, axis)
		}
	}
	if len(available) == 0 {
		return "pawn", "", true
	}

	lowest := available[0]
	for _, axis := range available[1:] {
		if axis.value < lowest.value {
			lowest = axis
		}
	}
	if ovr >= s.cfg.Archetype.QueenMinOVR && score99(lowest.value) >= s.cfg.Archetype.QueenFloor {
		secondary = archetypeForAxis(secondHighest(available).key)
		return "queen", secondary, games < s.cfg.ProvisionalBelow
	}

	sorted := append([]axisOutcome(nil), available...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].value > sorted[j].value })
	leader := sorted[0]
	primary = archetypeForAxis(leader.key)
	provisional = games < s.cfg.ProvisionalBelow
	if len(sorted) == 1 {
		return primary, "", true
	}
	if score99(leader.value)-score99(sorted[1].value) < s.cfg.Archetype.DominanceMargin {
		provisional = true
		primary = "pawn"
	}
	return primary, archetypeForAxis(sorted[1].key), provisional
}

func secondHighest(axes []axisOutcome) axisOutcome {
	if len(axes) < 2 {
		return axisOutcome{}
	}
	sorted := append([]axisOutcome(nil), axes...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].value > sorted[j].value })
	return sorted[1]
}

func archetypeForAxis(axis string) string {
	switch axis {
	case "attack":
		return "knight"
	case "defence":
		return "king"
	case "opening":
		return "bishop"
	case "endgame":
		return "rook"
	case "time_management", "resilience":
		return "pawn"
	default:
		return ""
	}
}

type axisOutcome struct {
	key       string
	value     float64
	available bool
	n         int
}

func axisValue(axis axisOutcome) int {
	if !axis.available {
		return 0
	}
	return score99(axis.value)
}

func score99(value float64) int {
	return int(math.Round(clamp(value, 0, 1) * 99))
}

func radarAxes(axes map[string]axisOutcome) []RadarAxis {
	order := []string{"attack", "defence", "opening", "endgame", "time_management", "resilience"}
	out := make([]RadarAxis, 0, len(order))
	for _, key := range order {
		axis := axes[key]
		out = append(out, RadarAxis{
			Axis:      key,
			Value:     axisValue(axis),
			Available: axis.available,
			N:         axis.n,
		})
	}
	return out
}

func buildWindow(in Input, facts []Fact) Window {
	window := in.Window
	if window.TimeClass == "" {
		window.TimeClass = dominantTimeClass(facts)
	}
	if window.GamesAnalyzed == 0 {
		window.GamesAnalyzed = len(facts)
	}
	if window.From == "" {
		window.From = facts[0].EndTime.UTC().Format("2006-01-02")
	}
	if window.To == "" {
		window.To = latestEndTime(facts).Format("2006-01-02")
	}
	if window.MonthsCovered == 0 {
		seen := make(map[string]bool)
		for i := range facts {
			seen[facts[i].EndTime.UTC().Format("2006-01")] = true
		}
		window.MonthsCovered = len(seen)
	}
	if len(window.GamesByTime) == 0 {
		window.GamesByTime = make(map[string]int)
		for i := range facts {
			window.GamesByTime[facts[i].TimeClass]++
		}
	}
	return window
}

func dominantTimeClass(facts []Fact) string {
	counts := make(map[string]int)
	for i := range facts {
		counts[facts[i].TimeClass]++
	}
	best := ""
	bestCount := 0
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if counts[key] > bestCount {
			best = key
			bestCount = counts[key]
		}
	}
	return best
}

func latestEndTime(facts []Fact) time.Time {
	var latest time.Time
	for i := range facts {
		if facts[i].EndTime.After(latest) {
			latest = facts[i].EndTime
		}
	}
	return latest.UTC()
}

func normalize(value, lo, hi float64) float64 {
	if hi <= lo {
		return 0
	}
	return clamp((value-lo)/(hi-lo), 0, 1)
}

func notEnoughData() Insight {
	return Insight{Key: "not_enough_data", Label: "Not enough data", Evidence: map[string]float64{}}
}

func (s *Scorer) strength(metrics map[string]Metric) Insight {
	candidates := s.insightCandidates(metrics)
	if len(candidates) == 0 {
		return notEnoughData()
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score == candidates[j].score {
			return candidates[i].rule.Key < candidates[j].rule.Key
		}
		return candidates[i].score > candidates[j].score
	})
	return insightFrom(candidates[0], true)
}

func (s *Scorer) weakness(metrics map[string]Metric, strength Insight) Insight {
	candidates := s.insightCandidates(metrics)
	if len(candidates) < 2 {
		return notEnoughData()
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score == candidates[j].score {
			return candidates[i].rule.Key < candidates[j].rule.Key
		}
		return candidates[i].score < candidates[j].score
	})
	for _, candidate := range candidates {
		if candidate.rule.Key == strength.Key {
			continue
		}
		return insightFrom(candidate, false)
	}
	return notEnoughData()
}

type insightCandidate struct {
	rule   InsightRuleConfig
	metric Metric
	score  float64
}

func (s *Scorer) insightCandidates(metrics map[string]Metric) []insightCandidate {
	out := make([]insightCandidate, 0, len(s.cfg.Insights))
	for i := range s.cfg.Insights {
		rule := &s.cfg.Insights[i]
		metric, ok := metrics[rule.Metric]
		if !ok || metric.N < rule.MinN {
			continue
		}
		score, ok := s.componentScore(metric, rule.Lo, rule.Hi, rule.HigherBetter)
		if !ok {
			continue
		}
		out = append(out, insightCandidate{rule: *rule, metric: metric, score: score})
	}
	return out
}

func insightFrom(candidate insightCandidate, strength bool) Insight {
	label := candidate.rule.Weakness
	if strength {
		label = candidate.rule.Strength
	}
	return Insight{
		Key:      candidate.rule.Key,
		Label:    label,
		Evidence: map[string]float64{candidate.rule.Metric: candidate.metric.Value},
	}
}

// Sanity check helper used by tests: confirm every radar axis is present once.
func radarComplete(radar []RadarAxis) bool {
	if len(radar) != 6 {
		return false
	}
	seen := make(map[string]bool, 6)
	for _, axis := range radar {
		if seen[axis.Axis] {
			return false
		}
		seen[axis.Axis] = true
	}
	return len(seen) == 6
}
