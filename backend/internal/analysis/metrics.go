package analysis

import (
	"math"
	"sort"
	"strings"
	"time"
)

// computeMetrics derives every named metric from the fact set. Rates always
// carry the denominator as their sample size; ratios whose denominator is zero
// are omitted rather than reported as zero.
func computeMetrics(facts []Fact, cfg ScorerConfig) map[string]Metric {
	out := make(map[string]Metric, 32)
	if len(facts) == 0 {
		return out
	}

	var wins, draws, losses int
	var scoreSum float64
	var whiteGames, blackGames int
	var whiteScore, blackScore float64
	var higherGames int
	var higherScore float64
	var ratedGames int
	var oppRatingSum, ownScoreSum float64
	var mateWins, quickWins int
	var aggressionSum float64
	var castledGames, oppositeCastled int
	var deficitGames, saves, comebacks int
	var advantageGames, blownWins int
	var lossPlies, lossesWithPlies int
	var earlyCollapses int
	var openingGames int
	var openingCounts map[string]int
	var openingColorCounts map[Color]map[string]int
	var openingColorScore map[Color]map[string]float64
	var earlyParityGames, earlyParityHits int
	var endgameGames, endgameWins, endgameDraws int
	var endgameScoreSum float64
	var clockGames, timeTroubleGames int
	var timeoutLosses int

	openingCounts = make(map[string]int)
	openingColorCounts = map[Color]map[string]int{White: {}, Black: {}}
	openingColorScore = map[Color]map[string]float64{White: {}, Black: {}}

	for i := range facts {
		f := facts[i]
		score := resultScore(f.Result)
		scoreSum += score
		switch f.Result {
		case Win:
			wins++
		case Draw:
			draws++
		case Loss:
			losses++
		}
		switch f.Color {
		case White:
			whiteGames++
			whiteScore += score
		case Black:
			blackGames++
			blackScore += score
		}
		if f.OwnRating != nil && f.OppRating != nil {
			ratedGames++
			oppRatingSum += float64(*f.OppRating)
			ownScoreSum += score
			if *f.OppRating > *f.OwnRating {
				higherGames++
				higherScore += score
			}
		}
		if f.Result == Win {
			if f.WonByMate {
				mateWins++
			}
			if f.Plies <= cfg.QuickWinPlies {
				quickWins++
			}
		}
		aggressionSum += float64(f.Captures30 + f.Checks30)
		if f.CastledSide != "" {
			castledGames++
			if f.OppositeCastling {
				oppositeCastled++
			}
		}
		if f.MaxDeficit >= cfg.Facts.SwingThreshold {
			deficitGames++
			if score >= 0.5 {
				saves++
			}
			if f.Result == Win {
				comebacks++
			}
		}
		if f.MaxAdvantage >= cfg.Facts.SwingThreshold {
			advantageGames++
			if f.Result != Win {
				blownWins++
			}
		}
		if f.Result == Loss {
			lossPlies += f.Plies
			lossesWithPlies++
			if f.Plies <= cfg.EarlyCollapsePlies {
				earlyCollapses++
			}
			if isTimeoutCode(f.OwnResultCode) {
				timeoutLosses++
			}
		}
		if key := openingKey(f); key != "" {
			openingGames++
			openingCounts[key]++
			openingColorCounts[f.Color][key]++
			openingColorScore[f.Color][key] += score
		}
		if f.BalanceAt20 != nil {
			earlyParityGames++
			if absInt(*f.BalanceAt20) <= cfg.EarlyParity.MaxAbsBalance {
				earlyParityHits++
			}
		}
		if f.EndgameReached {
			endgameGames++
			endgameScoreSum += score
			switch f.Result {
			case Win:
				endgameWins++
			case Draw:
				endgameDraws++
			}
		}
		if f.MinClockRatio != nil {
			// Only games with a usable starting clock and an observed ratio
			// count, so an unmeasured game cannot dilute the time-trouble rate.
			clockGames++
			if f.TimeTrouble {
				timeTroubleGames++
			}
		}
	}

	games := len(facts)
	addRate(out, "win_rate", float64(wins), games)
	addRate(out, "draw_rate", float64(draws), games)
	addRate(out, "loss_rate", float64(losses), games)
	addMetric(out, "score", scoreSum/float64(games), games)
	addRate(out, "score_white", whiteScore, whiteGames)
	addRate(out, "score_black", blackScore, blackGames)
	addRate(out, "score_vs_higher", higherScore, higherGames)
	if ratedGames > 0 {
		p := clamp(ownScoreSum/float64(ratedGames),
			cfg.PerformanceRating.MinScore, cfg.PerformanceRating.MaxScore)
		perf := oppRatingSum/float64(ratedGames) + 400*math.Log10(p/(1-p))
		addMetric(out, "performance_rating", round1(perf), ratedGames)
	}
	addRate(out, "mate_win_share", float64(mateWins), wins)
	addRate(out, "quick_win_share", float64(quickWins), wins)
	addMetric(out, "aggression_index", aggressionSum/float64(games), games)
	addRate(out, "opposite_castling_rate", float64(oppositeCastled), castledGames)
	addRate(out, "save_rate", float64(saves), deficitGames)
	addMetric(out, "avg_loss_length", average(lossPlies, lossesWithPlies), lossesWithPlies)
	addRate(out, "early_collapse_rate", float64(earlyCollapses), games)
	addRate(out, "comeback_rate", float64(comebacks), deficitGames)
	addRate(out, "blown_win_rate", float64(blownWins), advantageGames)
	addRate(out, "timeout_loss_rate", float64(timeoutLosses), games)
	addRate(out, "time_trouble_rate", float64(timeTroubleGames), clockGames)

	if openingGames > 0 {
		// Concentration and breadth are computed per colour and averaged over
		// the colours that actually appear, as the specification asks.
		var concentrationSum, breadthSum float64
		var colourGroups int
		for _, color := range []Color{White, Black} {
			counts := openingColorCounts[color]
			if len(counts) == 0 {
				continue
			}
			total := 0
			for _, count := range counts {
				total += count
			}
			concentrationSum += herfindahl(counts, total)
			breadthSum += normalizedEntropy(counts, total)
			colourGroups++
		}
		if colourGroups > 0 {
			addMetric(out, "opening_concentration", concentrationSum/float64(colourGroups), openingGames)
			addMetric(out, "opening_breadth", breadthSum/float64(colourGroups), openingGames)
		}
		if total, n := mostPlayedOpeningScore(openingColorCounts, openingColorScore); n > 0 {
			addMetric(out, "score_most_played_openings", total/float64(n), n)
		}
	}
	addRate(out, "early_parity_rate", float64(earlyParityHits), earlyParityGames)
	addRate(out, "endgame_conversion", float64(endgameWins), endgameGames)
	addRate(out, "endgame_hold", float64(endgameWins+endgameDraws), endgameGames)
	if endgameGames > 0 {
		addMetric(out, "endgame_score", endgameScoreSum/float64(endgameGames), endgameGames)
	}
	if score, n, ok := postLossScore(facts, cfg.SessionGap()); ok {
		addMetric(out, "post_loss_score", score, n)
	}
	if score, n, ok := monthlyConsistency(facts); ok {
		addMetric(out, "monthly_consistency", score, n)
	}
	return out
}

func resultScore(r Result) float64 {
	switch r {
	case Win:
		return 1
	case Draw:
		return 0.5
	default:
		return 0
	}
}

func addMetric(out map[string]Metric, key string, value float64, n int) {
	if n <= 0 {
		return
	}
	out[key] = Metric{Value: round6(value), N: n}
}

func addRate(out map[string]Metric, key string, numerator float64, denominator int) {
	if denominator <= 0 {
		return
	}
	addMetric(out, key, numerator/float64(denominator), denominator)
}

func openingKey(f Fact) string {
	if strings.TrimSpace(f.ECO) != "" {
		return strings.ToUpper(strings.TrimSpace(f.ECO))
	}
	return strings.TrimSpace(f.Opening)
}

func mostPlayedOpeningScore(counts map[Color]map[string]int, score map[Color]map[string]float64) (scoreSum float64, games int) {
	var totalScore float64
	var totalGames int
	colors := []Color{White, Black}
	for _, color := range colors {
		bestKey := ""
		bestCount := 0
		keys := make([]string, 0, len(counts[color]))
		for key := range counts[color] {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			count := counts[color][key]
			if count > bestCount {
				bestCount = count
				bestKey = key
			}
		}
		if bestKey == "" {
			continue
		}
		totalScore += score[color][bestKey]
		totalGames += bestCount
	}
	return totalScore, totalGames
}

func herfindahl(counts map[string]int, total int) float64 {
	if total <= 0 {
		return 0
	}
	keys := sortedKeys(counts)
	var sum float64
	for _, key := range keys {
		share := float64(counts[key]) / float64(total)
		sum += share * share
	}
	return sum
}

func normalizedEntropy(counts map[string]int, total int) float64 {
	if total <= 1 || len(counts) <= 1 {
		return 0
	}
	var entropy float64
	for _, key := range sortedKeys(counts) {
		p := float64(counts[key]) / float64(total)
		entropy -= p * math.Log2(p)
	}
	maxEntropy := math.Log2(float64(len(counts)))
	if maxEntropy <= 0 {
		return 0
	}
	return clamp(entropy/maxEntropy, 0, 1)
}

func sortedKeys(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func postLossScore(facts []Fact, sessionGap time.Duration) (score float64, n int, ok bool) {
	if len(facts) < 2 {
		return 0, 0, false
	}
	sorted := append([]Fact(nil), facts...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].EndTime.Equal(sorted[j].EndTime) {
			return sorted[i].GameURL < sorted[j].GameURL
		}
		return sorted[i].EndTime.Before(sorted[j].EndTime)
	})
	for i := 1; i < len(sorted); i++ {
		gap := sorted[i].EndTime.Sub(sorted[i-1].EndTime)
		if gap < 0 || gap >= sessionGap {
			continue
		}
		if sorted[i-1].Result != Loss {
			continue
		}
		score += resultScore(sorted[i].Result)
		n++
	}
	if n == 0 {
		return 0, 0, false
	}
	return score / float64(n), n, true
}

func monthlyConsistency(facts []Fact) (score float64, n int, ok bool) {
	if len(facts) == 0 {
		return 0, 0, false
	}
	months := make(map[string][2]float64)
	for i := range facts {
		key := facts[i].EndTime.UTC().Format("2006-01")
		bucket := months[key]
		bucket[0] += resultScore(facts[i].Result)
		bucket[1]++
		months[key] = bucket
	}
	if len(months) < 2 {
		return 0, 0, false
	}
	keys := make([]string, 0, len(months))
	for key := range months {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var mean float64
	for _, key := range keys {
		mean += months[key][0] / months[key][1]
	}
	mean /= float64(len(keys))
	var variance float64
	for _, key := range keys {
		diff := months[key][0]/months[key][1] - mean
		variance += diff * diff
	}
	variance /= float64(len(keys))
	return clamp(1-math.Sqrt(variance), 0, 1), len(keys), true
}

func average(sum, n int) float64 {
	if n == 0 {
		return 0
	}
	return float64(sum) / float64(n)
}

func isTimeoutCode(code string) bool {
	low := strings.ToLower(strings.TrimSpace(code))
	return strings.Contains(low, "timeout") || low == "timevsinsufficient"
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
