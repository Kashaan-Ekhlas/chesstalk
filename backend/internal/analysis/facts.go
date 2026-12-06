package analysis

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/pgn"
)

var ecoCodeRE = regexp.MustCompile(`^[A-Ea-e]\d{2}$`)

// FactConfig holds the deterministic feature-extraction thresholds. Zero
// values fall back to the documented defaults.
type FactConfig struct {
	// EarlyPlies is the number of opening plies inspected for captures and
	// checks. Only the analysed player's moves are counted.
	EarlyPlies int `json:"early_plies"`
	// SwingThreshold is the material swing that makes a comeback or a blown
	// win possible.
	SwingThreshold int `json:"material_swing"`
	// EndgameNonPawnMaterial is the total non-pawn material, both sides, at or
	// below which the endgame starts.
	EndgameNonPawnMaterial int `json:"endgame_non_pawn_material"`
	// TimeTroubleRatio is the fraction of the starting clock below which a
	// player is considered to be in time trouble.
	TimeTroubleRatio float64 `json:"time_trouble_ratio"`
}

// embeddedFactConfig is the versioned extraction configuration loaded from the
// same embedded scoring.json as every other threshold. It falls back to the
// documented defaults instead of panicking during package initialisation; the
// embedded file is validated by tests.
var embeddedFactConfig = loadEmbeddedFactConfig()

func loadEmbeddedFactConfig() FactConfig {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		return FactConfig{
			EarlyPlies:             30,
			SwingThreshold:         3,
			EndgameNonPawnMaterial: 20,
			TimeTroubleRatio:       0.10,
		}
	}
	return cfg.Facts
}

// DefaultFactConfig returns the extraction thresholds from the embedded
// configuration. Zero values passed to ExtractFact fall back to these.
func DefaultFactConfig() FactConfig { return embeddedFactConfig }

func (c FactConfig) withDefaults() FactConfig {
	d := embeddedFactConfig
	if c.EarlyPlies <= 0 {
		c.EarlyPlies = d.EarlyPlies
	}
	if c.SwingThreshold <= 0 {
		c.SwingThreshold = d.SwingThreshold
	}
	if c.EndgameNonPawnMaterial <= 0 {
		c.EndgameNonPawnMaterial = d.EndgameNonPawnMaterial
	}
	if c.TimeTroubleRatio <= 0 || c.TimeTroubleRatio > 1 {
		c.TimeTroubleRatio = d.TimeTroubleRatio
	}
	return c
}

// ExtractFact turns one replayed PGN plus upstream metadata into the compact
// per-game fact persisted by the store. It performs no I/O and does not read
// the clock, so the same inputs always produce the same fact.
func ExtractFact(meta GameMeta, replay pgn.Replay, cfg FactConfig) (Fact, error) {
	cfg = cfg.withDefaults()
	if strings.TrimSpace(meta.URL) == "" {
		return Fact{}, fmt.Errorf("extract fact: game URL is required")
	}
	if meta.Color != White && meta.Color != Black {
		return Fact{}, fmt.Errorf("extract fact: invalid colour %q", meta.Color)
	}
	if meta.Result != Win && meta.Result != Draw && meta.Result != Loss {
		return Fact{}, fmt.Errorf("extract fact: invalid result %q", meta.Result)
	}
	if len(replay.Moves) == 0 {
		return Fact{}, pgn.ErrEmptyGame
	}

	ownSign := 1
	if meta.Color == Black {
		ownSign = -1
	}

	fact := Fact{
		GameURL:         meta.URL,
		EndTime:         meta.EndTime.UTC(),
		TimeClass:       meta.TimeClass,
		Color:           meta.Color,
		Result:          meta.Result,
		OwnResultCode:   meta.OwnResultCode,
		OppResultCode:   meta.OppResultCode,
		OwnRating:       meta.OwnRating,
		OppRating:       meta.OppRating,
		Plies:           len(replay.Moves),
		ECO:             ecoCode(meta.ECO, replay.Tags),
		Opening:         openingName(meta.Opening, replay.Tags),
		Accuracy:        meta.Accuracy,
		TimeControl:     firstNonEmpty(meta.TimeControl, replay.Tags["TimeControl"]),
		FeaturesVersion: FeaturesVersion,
	}

	if fact.TimeClass == "" {
		fact.TimeClass = replay.Tags["TimeClass"]
	}

	balance := ownSign * replay.StartingMaterial
	deficit, advantage := 0, 0
	if balance < deficit {
		deficit = balance
	}
	if balance > advantage {
		advantage = balance
	}

	for i := range replay.Moves {
		move := &replay.Moves[i]
		if i < cfg.EarlyPlies && isOwnMove(move.Ply, meta.Color) {
			if move.Capture {
				fact.Captures30++
			}
			if move.Check {
				fact.Checks30++
			}
		}

		if move.Castle != "" {
			if isOwnMove(move.Ply, meta.Color) {
				if fact.CastledSide == "" {
					fact.CastledSide = move.Castle
				}
			} else if fact.OpponentCastledSide == "" {
				fact.OpponentCastledSide = move.Castle
			}
		}

		if i >= len(replay.MaterialAfter) {
			continue
		}
		balance = ownSign * replay.MaterialAfter[i]
		if balance < deficit {
			deficit = balance
		}
		if balance > advantage {
			advantage = balance
		}
		if !fact.EndgameReached && endgameAt(replay, i, cfg.EndgameNonPawnMaterial) {
			fact.EndgameReached = true
			fact.EndgameEntryBalance = balance
		}
	}

	if len(replay.MaterialAfter) >= 20 {
		balanceAt20 := ownSign * replay.MaterialAfter[19]
		fact.BalanceAt20 = &balanceAt20
	}
	fact.MaxDeficit = -deficit
	fact.MaxAdvantage = advantage
	fact.OppositeCastling = fact.CastledSide != "" && fact.OpponentCastledSide != "" &&
		fact.CastledSide != fact.OpponentCastledSide
	fact.WonByMate = meta.Result == Win && replay.Checkmate
	fact.Comeback = meta.Result == Win && fact.MaxDeficit >= cfg.SwingThreshold
	fact.BlownWin = meta.Result != Win && fact.MaxAdvantage >= cfg.SwingThreshold

	// Daily chess clocks count down per move over days; a low remaining time
	// says nothing about live time pressure. Keep clock metrics to live games
	// so a daily-only sample cannot look permanently in time trouble. The
	// resolved fact time class is used because the PGN may supply it when the
	// upstream metadata is empty.
	isDaily := strings.EqualFold(strings.TrimSpace(fact.TimeClass), "daily")
	base := ParseTimeControlBase(fact.TimeControl)
	minClock := time.Duration(0)
	clockSeen := false
	haveMin := false
	for i := range replay.Moves {
		move := &replay.Moves[i]
		if !move.HasClock || !isOwnMove(move.Ply, meta.Color) {
			continue
		}
		clockSeen = true
		if !haveMin || move.Clock < minClock {
			minClock = move.Clock
			haveMin = true
		}
	}
	fact.ClockAvailable = clockSeen && !isDaily
	if fact.ClockAvailable && base > 0 {
		ratio := float64(minClock) / float64(base)
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
		fact.MinClockRatio = &ratio
		fact.TimeTrouble = ratio <= cfg.TimeTroubleRatio
	}

	return fact, nil
}

// ParseTimeControlBase returns the starting clock for a Chess.com time control
// such as "300+2", "180" or "1/86400". It returns zero when the base cannot be
// determined, in which case clock ratios are not reported.
func ParseTimeControlBase(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if whole, _, ok := strings.Cut(raw, "/"); ok {
		// Daily chess is expressed as moves per day: 1/86400.
		seconds, err := strconv.ParseFloat(strings.TrimSpace(whole), 64)
		if err != nil || seconds <= 0 {
			return 0
		}
		if seconds == 1 {
			if _, perDay, found := strings.Cut(raw, "/"); found {
				if days, err := strconv.ParseFloat(strings.TrimSpace(perDay), 64); err == nil && days > 0 {
					return time.Duration(days * float64(time.Second))
				}
			}
		}
		return 0
	}
	base, _, _ := strings.Cut(raw, "+")
	seconds, err := strconv.ParseFloat(strings.TrimSpace(base), 64)
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds * float64(time.Second))
}

func isOwnMove(ply int, color Color) bool {
	if color == White {
		return ply%2 == 1
	}
	return ply%2 == 0
}

func endgameAt(replay pgn.Replay, index, nonPawnThreshold int) bool {
	if index < 0 || index >= len(replay.QueensOffAfter) {
		return false
	}
	if replay.QueensOffAfter[index] {
		return true
	}
	return index < len(replay.NonPawnAfter) && replay.NonPawnAfter[index] <= nonPawnThreshold
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ecoCode prefers the PGN's ECO code. Chess.com's monthly JSON `eco` field is
// an opening URL, not a code, so it is only used when it looks like a code.
func ecoCode(metaECO string, tags map[string]string) string {
	if code := strings.TrimSpace(tags["ECO"]); ecoCodeRE.MatchString(code) {
		return strings.ToUpper(code)
	}
	metaECO = strings.TrimSpace(metaECO)
	if ecoCodeRE.MatchString(metaECO) {
		return strings.ToUpper(metaECO)
	}
	return ""
}

// openingName prefers an explicit Opening tag, then an ECOUrl slug. The slug is
// a deterministic fallback for Chess.com PGNs that do not carry Opening.
func openingName(metaOpening string, tags map[string]string) string {
	if opening := strings.TrimSpace(tags["Opening"]); opening != "" {
		return opening
	}
	if opening := strings.TrimSpace(metaOpening); opening != "" {
		return opening
	}
	raw := strings.TrimSpace(tags["ECOUrl"])
	if raw == "" {
		return ""
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Path != "" {
		raw = parsed.Path
	}
	raw = strings.TrimRight(raw, "/")
	if idx := strings.LastIndex(raw, "/"); idx >= 0 {
		raw = raw[idx+1:]
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "openings") {
		// An ECOUrl can stop at the opening collection path, which is not an
		// opening name.
		return ""
	}
	raw = strings.ReplaceAll(raw, "-", " ")
	return strings.TrimSpace(raw)
}
