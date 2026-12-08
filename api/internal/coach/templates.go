package coach

import (
	"fmt"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
)

// TemplateInsights builds deterministic prose from the card alone. It is used
// when no LLM key is configured, when the provider fails, and when generated
// JSON does not validate.
func TemplateInsights(current analysis.PlayerAnalysis, generatedAt time.Time) analysis.Insights {
	strength := current.Card.Strength
	weakness := current.Card.Weakness
	display := displayName(current)
	games := current.Window.GamesAnalyzed
	timeClass := current.Window.TimeClass
	if timeClass == "" {
		timeClass = "analysed"
	}

	summary := fmt.Sprintf(
		"%s is a %s player with an OVR of %d from %d %s games. "+
			"The card reads %d attack, %d defence and %d mental, with %s as the standout strength and %s as the clearest room to improve.",
		display, titleCase(current.Card.Archetype), current.Card.OVR, games, timeClass,
		current.Card.ATK, current.Card.DEF, current.Card.MNT,
		lowerLabel(strength.Label), lowerLabel(weakness.Label),
	)
	if current.Card.Provisional || strings.EqualFold(current.Confidence.Level, "low") {
		summary += " This sample is small, so treat the read as provisional."
	}

	return analysis.Insights{
		Summary: summary,
		Playstyle: fmt.Sprintf(
			"The profile leans toward %s. Every sentence here is generated from the same deterministic metrics as the card, not from extra scouting.",
			titleCase(current.Card.Archetype),
		),
		Strengths:     []analysis.InsightItem{templateItem(strength, "strength")},
		Weaknesses:    []analysis.InsightItem{templateItem(weakness, "weakness")},
		TrainingTips:  []analysis.InsightItem{trainingTip(weakness)},
		AIGenerated:   false,
		PromptVersion: TemplatePromptVersion,
		GeneratedAt:   generatedAt.UTC().Format(time.RFC3339),
	}
}

func templateItem(insight analysis.Insight, kind string) analysis.InsightItem {
	label := strings.TrimSpace(insight.Label)
	if label == "" {
		label = "The measured profile"
	}
	keys := sortedKeys(insight.Evidence)
	if insight.Key == "not_enough_data" || len(keys) == 0 {
		return analysis.InsightItem{
			Text:       "There is not enough data for a confident " + kind + " yet.",
			MetricKeys: []string{},
		}
	}
	evidence := make([]string, 0, len(keys))
	for _, key := range keys {
		evidence = append(evidence, fmt.Sprintf("%s %.2f", humaniseKey(key), insight.Evidence[key]))
	}
	return analysis.InsightItem{
		Text:       fmt.Sprintf("%s. Supporting evidence: %s.", label, strings.Join(evidence, "; ")),
		MetricKeys: keys,
	}
}

var trainingTips = map[string]string{
	"endgame_conversion": "Practise converting small material edges: play out king-and-pawn and rook endings against a training partner or engine from a saved position.",
	"opening_prep":       "Tighten a small opening repertoire. Pick one line as White and one reply as Black, then review the first ten moves of your losses for repeated plans.",
	"time_management":    "Train with a clock: solve short tactics in the time control you play most, and set a visible move-time budget for the middlegame.",
	"tilt_resistance":    "Add a short reset ritual between games. After a loss, review one position before queueing again instead of playing on autopilot.",
	"black_score":        "Spend a study block on Black repertoire and defensive structures, since results with the black pieces trail your white results.",
	"sharp_finishing":    "Practise finishing positions: convert an extra pawn or piece against the engine, and calculate forcing lines before trading down.",
	"comeback_ability":   "When you fall behind, look for active counterplay before simplifying. Save a few lost positions and replay them as training puzzles.",
	"early_resilience":   "Review your earliest collapses and name the pattern: loose piece, missed tactic or premature attack. Drill that motif in short sets.",
	"defensive_saves":    "Build a saving habit: in worse positions, list the opponent's threats and choose the most stubborn defence before calculating your own ideas.",
	"consistency":        "Keep sessions short and regular. Review one game per session and note one recurring error instead of chasing volume.",
	"aggression":         "Channel activity into sound targets. Before a sacrifice or pawn push, check that it creates a concrete threat rather than just an attack.",
	"mate_finishing":     "Finish every winning position against the engine, and drill common mating nets so a winning attack converts into a mate.",
	"not_enough_data":    "Play a few more rated games in one time class so the profile has enough evidence to identify a reliable training focus.",
}

func trainingTip(weakness analysis.Insight) analysis.InsightItem {
	tip, ok := trainingTips[weakness.Key]
	if !ok {
		tip = "Pick one weakness from the card and turn it into a weekly drill. Track one measurable target and review the games where it appears."
	}
	keys := sortedKeys(weakness.Evidence)
	if len(keys) == 0 {
		return analysis.InsightItem{Text: tip, MetricKeys: []string{}}
	}
	return analysis.InsightItem{Text: tip, MetricKeys: keys}
}

func displayName(current analysis.PlayerAnalysis) string {
	display := strings.TrimSpace(current.Player.DisplayUsername)
	if display == "" {
		display = strings.TrimSpace(current.Player.Username)
	}
	if display == "" {
		display = "This player"
	}
	return display
}

func humaniseKey(key string) string {
	return strings.ReplaceAll(key, "_", " ")
}

func lowerLabel(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return "the measured profile"
	}
	return strings.ToLower(label[:1]) + label[1:]
}

func titleCase(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "balanced"
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
