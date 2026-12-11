package coach

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
)

const legacyTemplatePlaystyle = "Every sentence here is generated from the same deterministic metrics as the card, not from extra scouting."

// confidenceRestatement matches a sentence that restates the confidence level.
// The deterministic opening already names it, so repeating it reads as a bug.
var confidenceRestatement = regexp.MustCompile(`(?i)\bconfidence(?:\s+level)?\s+(?:is|was)\s+(?:low|medium|high|unknown)\b|\b(?:low|medium|high|unknown)\s+confidence\b`)

// SanitizePlaystyle removes the old template disclaimer and any sentence that
// repeats the confidence level already stated by the summary.
func SanitizePlaystyle(text, confidence string) string {
	text = strings.ReplaceAll(text, legacyTemplatePlaystyle, " ")
	if strings.TrimSpace(confidence) != "" {
		sentences := splitSentences(text)
		kept := sentences[:0]
		for _, sentence := range sentences {
			if confidenceRestatement.MatchString(sentence) {
				continue
			}
			kept = append(kept, sentence)
		}
		text = strings.Join(kept, " ")
	}
	return strings.TrimSpace(strings.Join(strings.Fields(text), " "))
}

// splitSentences splits on terminal punctuation followed by whitespace or the
// end of the text, so a decimal such as 0.72 is never mistaken for a boundary.
func splitSentences(text string) []string {
	var sentences []string
	start := 0
	for i := range len(text) {
		switch text[i] {
		case '.', '!', '?':
			if text[i] == '.' && i > start && i+1 < len(text) &&
				isASCIIDigit(text[i-1]) && isASCIIDigit(text[i+1]) {
				continue
			}
			end := i + 1
			if end == len(text) || text[end] == ' ' || text[end] == '\n' ||
				text[end] == '\t' || text[end] == '\r' {
				sentences = append(sentences, strings.TrimSpace(text[start:end]))
				start = end
			}
		}
	}
	if start < len(text) {
		sentences = append(sentences, strings.TrimSpace(text[start:]))
	}
	return sentences
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// TemplateInsights builds deterministic prose from the card alone. It is used
// when no LLM key is configured, when the provider fails, and when generated
// JSON does not validate.
func TemplateInsights(current analysis.PlayerAnalysis, generatedAt time.Time) analysis.Insights {
	strength := current.Card.Strength
	weakness := current.Card.Weakness

	return analysis.Insights{
		Summary: SummaryLine(current),
		Playstyle: fmt.Sprintf(
			"The card leans toward %s. The notes below pick out the clearest signals in this sample and turn the main weakness into practice.",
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

// SummaryLine is the one deterministic opening sentence of the scouting
// report. It is computed in Go so the confidence wording and sample size are
// always consistent with the card, whatever the LLM writes.
func SummaryLine(current analysis.PlayerAnalysis) string {
	display := displayName(current)
	class := strings.ToLower(strings.TrimSpace(current.Window.TimeClass))
	if class == "" {
		class = "recent"
	}
	confidence := strings.ToLower(strings.TrimSpace(current.Confidence.Level))
	if confidence == "" {
		confidence = "unknown"
	}
	return fmt.Sprintf(
		"We analysed %s %s games for the player %q with %s confidence.",
		formatCount(current.Window.GamesAnalyzed), class, display, confidence,
	)
}

// formatCount groups thousands so the sentence reads like the card.
func formatCount(n int) string {
	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}
	digits := fmt.Sprintf("%d", n)
	var out strings.Builder
	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteRune(digit)
	}
	return sign + out.String()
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

func titleCase(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "balanced"
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
