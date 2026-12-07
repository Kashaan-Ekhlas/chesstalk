// Package analysis is the pure, deterministic domain core: it turns per-game
// facts into metrics, scores, archetypes and insight selections. It performs no
// I/O, reads no clock, and never iterates maps in an order that affects output.
package analysis

import "time"

const (
	// SchemaVersion versions the PlayerAnalysis JSON contract.
	SchemaVersion = 1
	// FeaturesVersion versions fact extraction. Changing it requires refetching.
	FeaturesVersion = 3
	// ScoringVersion versions weights, bounds and thresholds.
	ScoringVersion = 2
)

// Color is the player's colour in a game.
type Color string

// Colours.
const (
	White Color = "white"
	Black Color = "black"
)

// Result is the game outcome for the analysed player.
type Result string

// Outcomes from the analysed player's perspective.
const (
	Win  Result = "win"
	Draw Result = "draw"
	Loss Result = "loss"
)

// Fact is the compact, PGN-free record persisted per game. Every field is
// derived deterministically from public game data.
type Fact struct {
	GameURL             string    `json:"game_url"`
	EndTime             time.Time `json:"end_time"`
	TimeClass           string    `json:"time_class"`
	Color               Color     `json:"color"`
	Result              Result    `json:"result"`
	OwnResultCode       string    `json:"own_result_code"`
	OppResultCode       string    `json:"opp_result_code"`
	OwnRating           *int      `json:"own_rating,omitempty"`
	OppRating           *int      `json:"opp_rating,omitempty"`
	Plies               int       `json:"plies"`
	ECO                 string    `json:"eco,omitempty"`
	Opening             string    `json:"opening,omitempty"`
	Accuracy            *float64  `json:"accuracy,omitempty"`
	ClockAvailable      bool      `json:"clock_available"`
	TimeTrouble         bool      `json:"time_trouble"`
	MinClockRatio       *float64  `json:"min_clock_ratio,omitempty"`
	Captures30          int       `json:"captures_30"`
	Checks30            int       `json:"checks_30"`
	CastledSide         string    `json:"castled_side,omitempty"`
	OpponentCastledSide string    `json:"opponent_castled_side,omitempty"`
	OppositeCastling    bool      `json:"opposite_castling"`
	MaxDeficit          int       `json:"max_deficit"`
	MaxAdvantage        int       `json:"max_advantage"`
	EndgameReached      bool      `json:"endgame_reached"`
	EndgameEntryBalance int       `json:"endgame_entry_balance"`
	WonByMate           bool      `json:"won_by_mate"`
	Comeback            bool      `json:"comeback"`
	BlownWin            bool      `json:"blown_win"`
	TimeControl         string    `json:"time_control,omitempty"`
	BalanceAt20         *int      `json:"balance_at_20,omitempty"`
	FeaturesVersion     int       `json:"features_version"`
}

// GameMeta is the upstream metadata needed to build a Fact. It deliberately
// mirrors only fields the engine consumes.
type GameMeta struct {
	URL           string
	EndTime       time.Time
	TimeClass     string
	Color         Color
	Result        Result
	OwnResultCode string
	OppResultCode string
	OwnRating     *int
	OppRating     *int
	ECO           string
	Opening       string
	Accuracy      *float64
	TimeControl   string
}

// Player is the public player identity shown on the card.
type Player struct {
	Username        string  `json:"username"`
	DisplayUsername string  `json:"display_username"`
	PlayerID        int64   `json:"player_id"`
	Title           *string `json:"title"`
	AvatarURL       *string `json:"avatar_url"`
	CountryCode     *string `json:"country_code"`
	Status          string  `json:"status"`
	ProfileURL      string  `json:"profile_url"`
	JoinedAt        string  `json:"joined_at"`
}

// Window describes the analysed sample.
type Window struct {
	TimeClass     string         `json:"time_class"`
	From          string         `json:"from"`
	To            string         `json:"to"`
	GamesAnalyzed int            `json:"games_analyzed"`
	MonthsCovered int            `json:"months_covered"`
	GamesByTime   map[string]int `json:"games_by_time_class"`
}

// Confidence states how much evidence backs the card.
type Confidence struct {
	Level string `json:"level"`
	Games int    `json:"games"`
}

// Insight is a selected strength or weakness with supporting evidence.
type Insight struct {
	Key      string             `json:"key"`
	Label    string             `json:"label"`
	Evidence map[string]float64 `json:"evidence"`
}

// Card is the collectible summary.
type Card struct {
	OVR                int     `json:"ovr"`
	ATK                int     `json:"atk"`
	DEF                int     `json:"def"`
	MNT                int     `json:"mnt"`
	Archetype          string  `json:"archetype"`
	SecondaryArchetype string  `json:"secondary_archetype"`
	Provisional        bool    `json:"provisional"`
	Tier               string  `json:"tier"`
	Strength           Insight `json:"strength"`
	Weakness           Insight `json:"weakness"`
}

// RadarAxis is one of the six fixed axes.
type RadarAxis struct {
	Axis      string `json:"axis"`
	Value     int    `json:"value"`
	Available bool   `json:"available"`
	N         int    `json:"n"`
}

// Metric is a named deterministic measurement with its sample size.
type Metric struct {
	Value float64 `json:"value"`
	N     int     `json:"n"`
}

// Ratings are the primary time-class ratings at analysis time.
type Ratings struct {
	Current int `json:"current"`
	Peak    int `json:"peak"`
}

// PlayerAnalysis is the stable JSON contract returned by the API.
type PlayerAnalysis struct {
	SchemaVersion  int               `json:"schema_version"`
	ScoringVersion int               `json:"scoring_version"`
	Player         Player            `json:"player"`
	Window         Window            `json:"window"`
	AsOf           string            `json:"as_of"`
	DataThrough    string            `json:"data_through"`
	Confidence     Confidence        `json:"confidence"`
	Card           Card              `json:"card"`
	Radar          []RadarAxis       `json:"radar"`
	Metrics        map[string]Metric `json:"metrics"`
	Ratings        Ratings           `json:"ratings"`
	Insights       *Insights         `json:"insights"`
}

// Insights is generated description text. AI reports whether an LLM produced
// it; templates are used whenever the LLM is unavailable or invalid.
type Insights struct {
	Summary       string        `json:"summary"`
	Playstyle     string        `json:"playstyle"`
	Strengths     []InsightItem `json:"strengths"`
	Weaknesses    []InsightItem `json:"weaknesses"`
	TrainingTips  []InsightItem `json:"training_tips"`
	AIGenerated   bool          `json:"ai_generated"`
	Model         string        `json:"model,omitempty"`
	PromptVersion string        `json:"prompt_version,omitempty"`
	GeneratedAt   string        `json:"generated_at,omitempty"`
}

// InsightItem is one bullet in the insight panel.
type InsightItem struct {
	Text       string   `json:"text"`
	MetricKeys []string `json:"metric_keys"`
}
