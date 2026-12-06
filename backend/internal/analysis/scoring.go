package analysis

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

//go:embed scoring.json
var scoringJSON []byte

// ShrinkageConfig controls small-sample shrinkage toward a neutral prior.
type ShrinkageConfig struct {
	K     float64 `json:"k"`
	Prior float64 `json:"prior"`
}

// ConfidenceConfig defines the games thresholds for confidence bands.
type ConfidenceConfig struct {
	LowBelow int `json:"low_below"`
	HighAt   int `json:"high_at"`
}

// RatingConfig maps a rating linearly onto the 0-99 rating score.
type RatingConfig struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// OVRConfig weights the rating score against the mean card axes.
type OVRConfig struct {
	RatingWeight float64 `json:"rating_weight"`
	AxesWeight   float64 `json:"axes_weight"`
}

// PerformanceRatingConfig clamps the score fraction used by the approximate
// performance rating, keeping the logistic limits in the versioned rules.
type PerformanceRatingConfig struct {
	MinScore float64 `json:"min_score"`
	MaxScore float64 `json:"max_score"`
}

// MNTConfig weights the mental composite.
type MNTConfig struct {
	TimeManagement float64 `json:"time_management"`
	Resilience     float64 `json:"resilience"`
	Conversion     float64 `json:"conversion"`
}

// ConversionComponentConfig is one weighted, bounded input to the conversion
// composite.
type ConversionComponentConfig struct {
	Weight       float64 `json:"weight"`
	Lo           float64 `json:"lo"`
	Hi           float64 `json:"hi"`
	HigherBetter bool    `json:"higher_better"`
	MinN         int     `json:"min_n"`
}

// ConversionConfig weights the conversion composite.
type ConversionConfig struct {
	BlownWinRate      ConversionComponentConfig `json:"blown_win_rate"`
	EndgameConversion ConversionComponentConfig `json:"endgame_conversion"`
}

// EarlyParityConfig controls the parity check at the configured ply.
type EarlyParityConfig struct {
	Plies         int `json:"plies"`
	MaxAbsBalance int `json:"max_abs_balance"`
}

// ArchetypeConfig controls archetype selection.
type ArchetypeConfig struct {
	QueenMinOVR     int `json:"queen_min_ovr"`
	QueenFloor      int `json:"queen_floor"`
	DominanceMargin int `json:"dominance_margin"`
}

// TierConfig is one OVR tier and its inclusive lower bound.
type TierConfig struct {
	Name string `json:"name"`
	Min  int    `json:"min"`
}

// ComponentConfig is one weighted radar-axis input.
type ComponentConfig struct {
	Metric       string  `json:"metric"`
	Weight       float64 `json:"weight"`
	Lo           float64 `json:"lo"`
	Hi           float64 `json:"hi"`
	HigherBetter bool    `json:"higher_better"`
	MinN         int     `json:"min_n"`
}

// AxisConfig is one radar axis and its components.
type AxisConfig struct {
	Name       string            `json:"name"`
	Components []ComponentConfig `json:"components"`
}

// InsightRuleConfig is one deterministic strength/weakness candidate.
type InsightRuleConfig struct {
	Key          string  `json:"key"`
	Metric       string  `json:"metric"`
	Strength     string  `json:"strength"`
	Weakness     string  `json:"weakness"`
	Lo           float64 `json:"lo"`
	Hi           float64 `json:"hi"`
	HigherBetter bool    `json:"higher_better"`
	MinN         int     `json:"min_n"`
}

// ScorerConfig is the complete embedded scoring configuration.
type ScorerConfig struct {
	Version            int                     `json:"version"`
	Shrinkage          ShrinkageConfig         `json:"shrinkage"`
	Confidence         ConfidenceConfig        `json:"confidence"`
	ProvisionalBelow   int                     `json:"provisional_below"`
	Rating             RatingConfig            `json:"rating"`
	OVR                OVRConfig               `json:"ovr"`
	PerformanceRating  PerformanceRatingConfig `json:"performance_rating"`
	MNT                MNTConfig               `json:"mnt"`
	Conversion         ConversionConfig        `json:"conversion"`
	Facts              FactConfig              `json:"facts"`
	QuickWinPlies      int                     `json:"quick_win_plies"`
	EarlyParity        EarlyParityConfig       `json:"early_parity"`
	EarlyCollapsePlies int                     `json:"early_collapse_plies"`
	SessionGapMinutes  int                     `json:"session_gap_minutes"`
	Archetype          ArchetypeConfig         `json:"archetype"`
	Tiers              []TierConfig            `json:"tiers"`
	Axes               []AxisConfig            `json:"axes"`
	Insights           []InsightRuleConfig     `json:"insights"`
}

// LoadScoringConfig parses and validates JSON scoring configuration.
func LoadScoringConfig(data []byte) (ScorerConfig, error) {
	var cfg ScorerConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ScorerConfig{}, fmt.Errorf("decode scoring config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return ScorerConfig{}, err
	}
	return cfg, nil
}

// SessionGap is the maximum gap between games in one session.
func (c ScorerConfig) SessionGap() time.Duration {
	return time.Duration(c.SessionGapMinutes) * time.Minute
}

// Validate rejects ambiguous, unbalanced or incomplete scoring rules.
func (c ScorerConfig) Validate() error {
	if c.Version <= 0 {
		return fmt.Errorf("scoring version must be positive")
	}
	if c.Shrinkage.K < 0 || c.Shrinkage.Prior < 0 || c.Shrinkage.Prior > 1 {
		return fmt.Errorf("invalid shrinkage config")
	}
	if c.Confidence.LowBelow <= 0 || c.Confidence.HighAt < c.Confidence.LowBelow {
		return fmt.Errorf("invalid confidence thresholds")
	}
	if c.ProvisionalBelow < 0 {
		return fmt.Errorf("provisional_below must be >= 0")
	}
	if c.Rating.Min < 0 || c.Rating.Max <= c.Rating.Min {
		return fmt.Errorf("invalid rating bounds")
	}
	if c.PerformanceRating.MinScore <= 0 || c.PerformanceRating.MaxScore >= 1 ||
		c.PerformanceRating.MinScore >= c.PerformanceRating.MaxScore {
		return fmt.Errorf("performance rating score bounds must satisfy 0 < min < max < 1")
	}
	if !validWeight(c.OVR.RatingWeight) || !validWeight(c.OVR.AxesWeight) ||
		(c.OVR.RatingWeight == 0 && c.OVR.AxesWeight == 0) {
		return fmt.Errorf("invalid OVR weights")
	}
	if !validWeight(c.MNT.TimeManagement) || !validWeight(c.MNT.Resilience) ||
		!validWeight(c.MNT.Conversion) ||
		c.MNT.TimeManagement+c.MNT.Resilience+c.MNT.Conversion <= 0 {
		return fmt.Errorf("invalid MNT weights")
	}
	conversionParts := []struct {
		name string
		cfg  ConversionComponentConfig
	}{
		{"blown_win_rate", c.Conversion.BlownWinRate},
		{"endgame_conversion", c.Conversion.EndgameConversion},
	}
	conversionWeight := 0.0
	for _, part := range conversionParts {
		if !validWeight(part.cfg.Weight) || part.cfg.Hi <= part.cfg.Lo || part.cfg.MinN < 0 {
			return fmt.Errorf("conversion component %q is invalid", part.name)
		}
		conversionWeight += part.cfg.Weight
	}
	if conversionWeight <= 0 {
		return fmt.Errorf("invalid conversion weights")
	}
	if c.Facts.EarlyPlies < 1 || c.Facts.SwingThreshold < 1 || c.Facts.EndgameNonPawnMaterial < 1 ||
		c.Facts.TimeTroubleRatio <= 0 || c.Facts.TimeTroubleRatio > 1 {
		return fmt.Errorf("invalid fact extraction config")
	}
	if c.QuickWinPlies < 1 || c.EarlyCollapsePlies < 1 || c.SessionGapMinutes < 1 {
		return fmt.Errorf("metric thresholds must be positive")
	}
	if int64(c.SessionGapMinutes) > maxSessionGapMinutes {
		return fmt.Errorf("session_gap_minutes is too large")
	}
	if c.EarlyParity.Plies != 20 || c.EarlyParity.MaxAbsBalance < 0 {
		// Facts store the material balance after ply 20, so any other parity ply
		// would silently compare the wrong position.
		return fmt.Errorf("early parity must be measured at ply 20")
	}
	if c.Archetype.QueenMinOVR < 0 || c.Archetype.QueenMinOVR > 99 ||
		c.Archetype.QueenFloor < 0 || c.Archetype.QueenFloor > 99 || c.Archetype.DominanceMargin < 0 {
		return fmt.Errorf("invalid archetype config")
	}
	if len(c.Tiers) == 0 {
		return fmt.Errorf("at least one tier is required")
	}
	if c.Tiers[0].Min != 0 {
		return fmt.Errorf("the first tier must start at 0")
	}
	for i := range c.Tiers {
		if c.Tiers[i].Name == "" || c.Tiers[i].Min < 0 || c.Tiers[i].Min > 99 {
			return fmt.Errorf("invalid tier %d", i)
		}
		if i > 0 && c.Tiers[i].Min <= c.Tiers[i-1].Min {
			return fmt.Errorf("tiers must be strictly increasing")
		}
	}

	requiredAxes := []string{"attack", "defence", "opening", "endgame", "time_management", "resilience"}
	if len(c.Axes) != len(requiredAxes) {
		return fmt.Errorf("exactly %d axes are required", len(requiredAxes))
	}
	seenAxes := make(map[string]bool, len(requiredAxes))
	for i := range c.Axes {
		axis := &c.Axes[i]
		if axis.Name != requiredAxes[i] {
			return fmt.Errorf("axis %d must be %q, got %q", i, requiredAxes[i], axis.Name)
		}
		if seenAxes[axis.Name] {
			return fmt.Errorf("duplicate axis %q", axis.Name)
		}
		seenAxes[axis.Name] = true
		if len(axis.Components) == 0 {
			return fmt.Errorf("axis %q has no components", axis.Name)
		}
		var total float64
		for j := range axis.Components {
			component := &axis.Components[j]
			if !knownMetrics[component.Metric] {
				return fmt.Errorf("axis %q component %d references unknown metric %q",
					axis.Name, j, component.Metric)
			}
			if !validWeight(component.Weight) || component.Weight <= 0 ||
				component.Hi <= component.Lo || component.MinN < 0 {
				return fmt.Errorf("axis %q component %d is invalid", axis.Name, j)
			}
			total += component.Weight
		}
		if math.Abs(total-1) > 1e-9 {
			return fmt.Errorf("axis %q component weights sum to %v, want 1", axis.Name, total)
		}
	}

	seenInsights := make(map[string]bool, len(c.Insights))
	for i := range c.Insights {
		rule := &c.Insights[i]
		if rule.Key == "" || !knownMetrics[rule.Metric] || rule.Strength == "" || rule.Weakness == "" ||
			rule.Hi <= rule.Lo || rule.MinN < 0 {
			return fmt.Errorf("insight rule %d is invalid", i)
		}
		if seenInsights[rule.Key] {
			return fmt.Errorf("duplicate insight key %q", rule.Key)
		}
		seenInsights[rule.Key] = true
	}
	return nil
}

// DefaultScoringConfig returns the embedded, validated scoring configuration.
func DefaultScoringConfig() (ScorerConfig, error) {
	return LoadScoringConfig(scoringJSON)
}

// maxWeight bounds configured weights so no product can overflow float64 when
// multiplied by a 0-99 score.
const maxWeight = 1e6

// maxSessionGapMinutes bounds the session gap before the duration conversion
// overflows.
const maxSessionGapMinutes = math.MaxInt64 / int64(time.Minute)

func validWeight(v float64) bool {
	return v >= 0 && v <= maxWeight
}

// knownMetrics is every metric key computeMetrics can emit. Configuration that
// references anything else is a typo, not an absent sample.
var knownMetrics = map[string]bool{
	"win_rate":                   true,
	"draw_rate":                  true,
	"loss_rate":                  true,
	"score":                      true,
	"score_white":                true,
	"score_black":                true,
	"score_vs_higher":            true,
	"performance_rating":         true,
	"mate_win_share":             true,
	"quick_win_share":            true,
	"aggression_index":           true,
	"opposite_castling_rate":     true,
	"save_rate":                  true,
	"avg_loss_length":            true,
	"early_collapse_rate":        true,
	"comeback_rate":              true,
	"blown_win_rate":             true,
	"timeout_loss_rate":          true,
	"time_trouble_rate":          true,
	"opening_concentration":      true,
	"opening_breadth":            true,
	"score_most_played_openings": true,
	"early_parity_rate":          true,
	"endgame_conversion":         true,
	"endgame_hold":               true,
	"endgame_score":              true,
	"post_loss_score":            true,
	"monthly_consistency":        true,
}

// clone returns a deep copy so callers cannot mutate shared slices.
func (c ScorerConfig) clone() ScorerConfig {
	out := c
	out.Tiers = append([]TierConfig(nil), c.Tiers...)
	out.Insights = append([]InsightRuleConfig(nil), c.Insights...)
	out.Axes = make([]AxisConfig, len(c.Axes))
	for i, axis := range c.Axes {
		out.Axes[i] = axis
		out.Axes[i].Components = append([]ComponentConfig(nil), axis.Components...)
	}
	return out
}
