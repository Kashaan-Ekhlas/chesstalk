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
	Version            int                 `json:"version"`
	Shrinkage          ShrinkageConfig     `json:"shrinkage"`
	Confidence         ConfidenceConfig    `json:"confidence"`
	ProvisionalBelow   int                 `json:"provisional_below"`
	Rating             RatingConfig        `json:"rating"`
	OVR                OVRConfig           `json:"ovr"`
	MNT                MNTConfig           `json:"mnt"`
	Conversion         ConversionConfig    `json:"conversion"`
	Facts              FactConfig          `json:"facts"`
	QuickWinPlies      int                 `json:"quick_win_plies"`
	EarlyParity        EarlyParityConfig   `json:"early_parity"`
	EarlyCollapsePlies int                 `json:"early_collapse_plies"`
	SessionGapMinutes  int                 `json:"session_gap_minutes"`
	Archetype          ArchetypeConfig     `json:"archetype"`
	Tiers              []TierConfig        `json:"tiers"`
	Axes               []AxisConfig        `json:"axes"`
	Insights           []InsightRuleConfig `json:"insights"`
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
	if c.OVR.RatingWeight < 0 || c.OVR.AxesWeight < 0 || c.OVR.RatingWeight+c.OVR.AxesWeight <= 0 {
		return fmt.Errorf("invalid OVR weights")
	}
	if c.MNT.TimeManagement < 0 || c.MNT.Resilience < 0 || c.MNT.Conversion < 0 || c.MNT.TimeManagement+c.MNT.Resilience+c.MNT.Conversion <= 0 {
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
		if part.cfg.Weight < 0 || part.cfg.Hi <= part.cfg.Lo || part.cfg.MinN < 0 {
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
	if c.EarlyParity.Plies < 1 || c.EarlyParity.MaxAbsBalance < 0 {
		return fmt.Errorf("invalid early parity config")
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
			if component.Metric == "" || component.Weight <= 0 || component.Hi <= component.Lo || component.MinN < 0 {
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
		if rule.Key == "" || rule.Metric == "" || rule.Strength == "" || rule.Weakness == "" ||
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
