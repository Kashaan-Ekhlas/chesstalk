// Command calibrate samples real Chess.com players, runs the deterministic
// analysis pipeline without persisting anything, and writes a calibration
// report for scoring.json. Upstream requests remain serial and polite.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/jobs"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

type options struct {
	players   int
	window    int
	maxGames  int
	minGames  int
	seed      uint64
	out       string
	jsonOut   string
	fromJSON  string
	rescore   bool
	countries string
	titles    string
	delay     time.Duration
	timeout   time.Duration
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "calibrate failed:", err)
		os.Exit(1)
	}
}

func run() error {
	var opts options
	flag.IntVar(&opts.players, "players", 150, "number of analysed players to collect")
	flag.IntVar(&opts.window, "window", 6, "analysis window in months")
	flag.IntVar(&opts.maxGames, "max-games", 300, "maximum games per player")
	flag.IntVar(&opts.minGames, "min-games", 30, "minimum analysed games for a player to count")
	flag.Uint64Var(&opts.seed, "seed", 20261206, "sampling seed for reproducibility")
	flag.StringVar(&opts.out, "out", "../reports/calibration.md", "markdown report output")
	flag.StringVar(&opts.jsonOut, "json", "../reports/calibration.json", "machine-readable sample output")
	flag.StringVar(&opts.countries, "countries", "US,IN,DE,FR,BR,GB,PH,NG,ID,MX,TR,PL,ES,AR", "countries to sample")
	flag.StringVar(&opts.titles, "titles", "GM,IM,FM,CM,WGM,WIM", "titles to sample")
	flag.DurationVar(&opts.delay, "delay", 200*time.Millisecond, "pause between players")
	flag.DurationVar(&opts.timeout, "timeout", 45*time.Minute, "overall deadline")
	flag.StringVar(&opts.fromJSON, "from-json", "", "rebuild reports from a previous calibration JSON without fetching")
	flag.BoolVar(&opts.rescore, "rescore", false, "with -from-json, recompute cards with the current scoring rules")
	flag.Parse()

	scorer, err := analysis.DefaultScorer()
	if err != nil {
		return err
	}
	if opts.fromJSON != "" {
		return replay(opts, scorer)
	}

	userAgent := strings.TrimSpace(os.Getenv("CHESSCOM_USER_AGENT"))
	if userAgent == "" {
		return fmt.Errorf("set CHESSCOM_USER_AGENT with contact information")
	}
	base := strings.TrimSpace(os.Getenv("CHESSCOM_BASE_URL"))
	if base == "" {
		base = "https://api.chess.com/pub"
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	client, err := chesscom.New(chesscom.Config{
		BaseURL: base, UserAgent: userAgent, Cache: chesscom.NewMemoryCache(), Log: log,
	})
	if err != nil {
		return err
	}
	cfg := config.Config{
		AnalysisWindowMonths: opts.window,
		AnalysisMaxGames:     opts.maxGames,
		AnalysisTimeClass:    "",
	}
	repo := &captureRepo{}
	pipeline := jobs.NewPipeline(cfg, repo, client, scorer, log, nil)

	ctx, cancel := context.WithTimeout(context.Background(), opts.timeout)
	defer cancel()

	fmt.Printf("discovering candidates (seed %d)...\n", opts.seed)
	candidates, err := discover(ctx, client, opts)
	if err != nil {
		return err
	}
	fmt.Printf("discovered %d unique candidates\n", len(candidates))

	rng := rand.New(rand.NewPCG(opts.seed, opts.seed^0x9e3779b97f4a7c15))
	shuffle(candidates, rng)

	samples := make([]sample, 0, opts.players)
	attempted, failed := 0, 0
	started := time.Now()
	for _, candidate := range candidates {
		if len(samples) >= opts.players || ctx.Err() != nil {
			break
		}
		attempted++
		result, err := pipeline.Analyze(ctx, candidate, "", nil)
		if err != nil {
			failed++
			if attempted%10 == 0 || failed%5 == 0 {
				fmt.Printf("  ... %d/%d analysed, %d attempted, last error: %v\n",
					len(samples), opts.players, attempted, err)
			}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				break
			}
			if opts.delay > 0 {
				sleep(ctx, opts.delay)
			}
			continue
		}
		var parsed analysis.PlayerAnalysis
		if err := json.Unmarshal(repo.lastResult, &parsed); err != nil {
			failed++
			continue
		}
		if parsed.Window.GamesAnalyzed < opts.minGames || parsed.Ratings.Current <= 0 {
			failed++
			continue
		}
		samples = append(samples, newSample(result.Username, parsed))
		if len(samples)%10 == 0 {
			fmt.Printf("  ... %d/%d analysed (%d attempted, %.1fs)\n",
				len(samples), opts.players, attempted, time.Since(started).Seconds())
		}
		if opts.delay > 0 {
			sleep(ctx, opts.delay)
		}
	}
	if len(samples) == 0 {
		return fmt.Errorf("no usable samples collected (%d attempted)", attempted)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].Username < samples[j].Username })

	report := buildReport(samples, scorer.Config(), opts, len(candidates), attempted, failed)
	if err := writeReport(opts.out, report); err != nil {
		return err
	}
	if opts.jsonOut != "" {
		if err := writeJSON(opts.jsonOut, report); err != nil {
			return err
		}
	}
	fmt.Printf("wrote %s (%d samples from %d attempted)\n", opts.out, len(samples), attempted)
	return nil
}

// replay rebuilds both reports from a previously captured calibration JSON.
// It never touches the network, so bounds can be refined without another
// sampling pass. With rescore, the stored metrics are run through the current
// scoring rules to verify the tuned bounds on the identical sample.
func replay(opts options, scorer *analysis.Scorer) error {
	data, err := os.ReadFile(opts.fromJSON)
	if err != nil {
		return fmt.Errorf("read %s: %w", opts.fromJSON, err)
	}
	var rep report
	if err := json.Unmarshal(data, &rep); err != nil {
		return fmt.Errorf("decode %s: %w", opts.fromJSON, err)
	}
	if len(rep.Samples) == 0 {
		return fmt.Errorf("%s contains no samples", opts.fromJSON)
	}
	sort.Slice(rep.Samples, func(i, j int) bool { return rep.Samples[i].Username < rep.Samples[j].Username })
	if opts.rescore {
		for i := range rep.Samples {
			s := &rep.Samples[i]
			card, radar := scorer.Rescore(s.Metrics, s.Rating, s.Games)
			s.OVR, s.ATK, s.DEF, s.MNT = card.OVR, card.ATK, card.DEF, card.MNT
			s.Tier, s.Archetype = card.Tier, card.Archetype
			s.Axes = make(map[string]int, len(radar))
			for _, axis := range radar {
				s.Axes[axis.Axis] = axis.Value
			}
		}
	}
	cfg := scorer.Config()
	rep.RebuiltAt = time.Now().UTC().Format(time.RFC3339)
	rep.Rescored = opts.rescore
	rep.aggregate()
	rep.Components = componentStatsFor(rep.Samples, cfg)
	rep.Insights = insightStatsFor(rep.Samples, cfg)
	if err := writeReport(opts.out, rep); err != nil {
		return err
	}
	if opts.jsonOut != "" {
		if err := writeJSON(opts.jsonOut, rep); err != nil {
			return err
		}
	}
	fmt.Printf("rebuilt %s from %s (%d samples, rescore=%v, no network)\n",
		opts.out, opts.fromJSON, len(rep.Samples), opts.rescore)
	return nil
}

type captureRepo struct {
	lastResult []byte
}

func (c *captureRepo) UpsertPlayer(_ context.Context, in store.PlayerInput) (store.Player, error) {
	return store.Player{
		ID: 1, Username: in.Username, PlayerID: in.PlayerID,
		DisplayUsername: in.DisplayUsername, AvatarURL: in.AvatarURL,
		CountryCode: in.CountryCode, Title: in.Title, Status: in.Status,
	}, nil
}

func (c *captureRepo) UpsertFacts(context.Context, int64, []analysis.Fact) error { return nil }

// ListFacts is intentionally empty: calibration always wants a fresh fetch and
// extraction. An empty result only disables reuse, so every game is extracted
// and scored for that run.
func (c *captureRepo) ListFacts(context.Context, int64, string) ([]analysis.Fact, error) {
	return nil, nil
}

func (c *captureRepo) InsertAnalysis(_ context.Context, in store.AnalysisInput) (store.AnalysisRecord, error) {
	c.lastResult = append([]byte(nil), in.Result...)
	return store.AnalysisRecord{ID: 1}, nil
}

func discover(ctx context.Context, client *chesscom.Client, opts options) ([]string, error) {
	seen := make(map[string]bool)
	out := make([]string, 0, opts.players*4)
	add := func(names []string, limit int) {
		rng := rand.New(rand.NewPCG(opts.seed, uint64(len(names))+1))
		shuffle(names, rng)
		if limit > 0 && len(names) > limit {
			names = names[:limit]
		}
		for _, name := range names {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, name)
		}
	}

	fmt.Println("  fetching leaderboards...")
	if boards, err := client.Leaderboards(ctx); err == nil {
		keys := make([]string, 0, len(boards))
		for key := range boards {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		names := make([]string, 0)
		for _, key := range keys {
			for _, entry := range boards[key] {
				names = append(names, entry.Username)
			}
		}
		add(names, 0)
	} else {
		fmt.Printf("  leaderboards unavailable: %v\n", err)
	}

	for _, title := range splitCSV(opts.titles) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		fmt.Printf("  fetching titled/%s...\n", title)
		players, err := client.TitledPlayers(ctx, strings.ToUpper(title))
		if err != nil {
			continue
		}
		add(players.Players, 120)
	}

	for _, country := range splitCSV(opts.countries) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		fmt.Printf("  fetching country/%s...\n", country)
		players, err := client.CountryPlayers(ctx, strings.ToUpper(country))
		if err != nil {
			continue
		}
		add(players.Players, 300)
	}
	return out, nil
}

type sample struct {
	Username  string                     `json:"username"`
	Rating    int                        `json:"rating"`
	TimeClass string                     `json:"time_class"`
	Games     int                        `json:"games"`
	OVR       int                        `json:"ovr"`
	ATK       int                        `json:"atk"`
	DEF       int                        `json:"def"`
	MNT       int                        `json:"mnt"`
	Tier      string                     `json:"tier"`
	Archetype string                     `json:"archetype"`
	Axes      map[string]int             `json:"axes"`
	Metrics   map[string]analysis.Metric `json:"metrics"`
}

func newSample(username string, parsed analysis.PlayerAnalysis) sample {
	axes := make(map[string]int, len(parsed.Radar))
	for _, axis := range parsed.Radar {
		axes[axis.Axis] = axis.Value
	}
	return sample{
		Username: username, Rating: parsed.Ratings.Current,
		TimeClass: parsed.Window.TimeClass, Games: parsed.Window.GamesAnalyzed,
		OVR: parsed.Card.OVR, ATK: parsed.Card.ATK, DEF: parsed.Card.DEF, MNT: parsed.Card.MNT,
		Tier: parsed.Card.Tier, Archetype: parsed.Card.Archetype,
		Axes: axes, Metrics: parsed.Metrics,
	}
}

var bands = []struct {
	label string
	low   int
	high  int
}{
	{"< 800", 0, 799},
	{"800-1199", 800, 1199},
	{"1200-1599", 1200, 1599},
	{"1600-1999", 1600, 1999},
	{"2000-2399", 2000, 2399},
	{"2400+", 2400, 1 << 20},
}

func bandFor(rating int) string {
	for _, band := range bands {
		if rating >= band.low && rating <= band.high {
			return band.label
		}
	}
	return bands[len(bands)-1].label
}

type componentStats struct {
	Metric      string   `json:"metric"`
	UsedBy      []string `json:"used_by"`
	MinN        int      `json:"min_n"`
	HigherIsOK  bool     `json:"higher_better"`
	CurrentLo   float64  `json:"current_lo"`
	CurrentHi   float64  `json:"current_hi"`
	Samples     int      `json:"samples"`
	P05         float64  `json:"p05"`
	P50         float64  `json:"p50"`
	P95         float64  `json:"p95"`
	SuggestedLo float64  `json:"suggested_lo"`
	SuggestedHi float64  `json:"suggested_hi"`
}

type report struct {
	GeneratedAt  string           `json:"generated_at"`
	Seed         uint64           `json:"seed"`
	WindowMonths int              `json:"window_months"`
	MaxGames     int              `json:"max_games"`
	MinGames     int              `json:"min_games"`
	Candidates   int              `json:"candidates"`
	Attempted    int              `json:"attempted"`
	Failed       int              `json:"failed"`
	SampleCount  int              `json:"sample_count"`
	RebuiltAt    string           `json:"rebuilt_at,omitempty"`
	Rescored     bool             `json:"rescored,omitempty"`
	Bands        []bandStats      `json:"bands"`
	Correlation  float64          `json:"rating_ovr_correlation"`
	Monotonic    bool             `json:"ovr_monotonic_by_band"`
	OVRP05       float64          `json:"ovr_p05"`
	OVRP50       float64          `json:"ovr_p50"`
	OVRP95       float64          `json:"ovr_p95"`
	Tiers        map[string]int   `json:"tiers"`
	Archetypes   map[string]int   `json:"archetypes"`
	Components   []componentStats `json:"components"`
	Insights     []componentStats `json:"insight_components"`
	Samples      []sample         `json:"samples"`
}

type bandStats struct {
	Band    string  `json:"band"`
	Players int     `json:"players"`
	MeanOVR float64 `json:"mean_ovr"`
	MeanATK float64 `json:"mean_atk"`
	MeanDEF float64 `json:"mean_def"`
	MeanMNT float64 `json:"mean_mnt"`
}

func buildReport(samples []sample, cfg analysis.ScorerConfig, opts options, candidates, attempted, failed int) report {
	rep := report{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Seed:        opts.seed, WindowMonths: opts.window, MaxGames: opts.maxGames, MinGames: opts.minGames,
		Candidates: candidates, Attempted: attempted, Failed: failed,
		Samples: samples,
	}
	rep.aggregate()
	rep.Components = componentStatsFor(samples, cfg)
	rep.Insights = insightStatsFor(samples, cfg)
	return rep
}

// aggregate recomputes every sample-derived statistic. It is shared by the
// live pass and the offline replay so both report exactly the same metrics.
func (rep *report) aggregate() {
	samples := rep.Samples
	rep.SampleCount = len(samples)
	rep.Bands = nil
	rep.Tiers = make(map[string]int)
	rep.Archetypes = make(map[string]int)
	ratings := make([]float64, 0, len(samples))
	ovrs := make([]float64, 0, len(samples))
	for _, s := range samples {
		ratings = append(ratings, float64(s.Rating))
		ovrs = append(ovrs, float64(s.OVR))
		rep.Tiers[s.Tier]++
		rep.Archetypes[s.Archetype]++
	}
	rep.Correlation = correlation(ratings, ovrs)
	if len(ovrs) > 0 {
		sorted := append([]float64(nil), ovrs...)
		rep.OVRP05 = percentile(sorted, 0.05)
		rep.OVRP50 = percentile(sorted, 0.50)
		rep.OVRP95 = percentile(sorted, 0.95)
	}

	byBand := make(map[string][]sample)
	for _, s := range samples {
		byBand[bandFor(s.Rating)] = append(byBand[bandFor(s.Rating)], s)
	}
	last := math.Inf(-1)
	rep.Monotonic = true
	for _, band := range bands {
		group := byBand[band.label]
		stat := bandStats{Band: band.label, Players: len(group)}
		for _, s := range group {
			stat.MeanOVR += float64(s.OVR)
			stat.MeanATK += float64(s.ATK)
			stat.MeanDEF += float64(s.DEF)
			stat.MeanMNT += float64(s.MNT)
		}
		if len(group) > 0 {
			n := float64(len(group))
			stat.MeanOVR /= n
			stat.MeanATK /= n
			stat.MeanDEF /= n
			stat.MeanMNT /= n
			if stat.MeanOVR < last {
				rep.Monotonic = false
			}
			last = stat.MeanOVR
		}
		rep.Bands = append(rep.Bands, stat)
	}
}

// metricValues returns the values of one metric for samples that meet minN.
func metricValues(samples []sample, key string, minN int) []float64 {
	values := make([]float64, 0, len(samples))
	for _, s := range samples {
		metric, ok := s.Metrics[key]
		if !ok || metric.N < minN {
			continue
		}
		values = append(values, metric.Value)
	}
	return values
}

// applyPercentiles fills the observed and suggested bounds from values.
func applyPercentiles(stat *componentStats, key string, values []float64) {
	stat.Samples = len(values)
	if len(values) >= 10 {
		stat.P05 = round(percentile(values, 0.05), precisionFor(key))
		stat.P50 = round(percentile(values, 0.50), precisionFor(key))
		stat.P95 = round(percentile(values, 0.95), precisionFor(key))
		stat.SuggestedLo = stat.P05
		stat.SuggestedHi = stat.P95
		return
	}
	stat.SuggestedLo = stat.CurrentLo
	stat.SuggestedHi = stat.CurrentHi
}

// insightStatsFor reports the distributions behind the insight rules. They
// share metrics with the axes but often use different sample minimums.
func insightStatsFor(samples []sample, cfg analysis.ScorerConfig) []componentStats {
	out := make([]componentStats, 0, len(cfg.Insights))
	for _, rule := range cfg.Insights {
		stat := componentStats{
			Metric: rule.Metric, UsedBy: []string{rule.Key}, MinN: rule.MinN,
			HigherIsOK: rule.HigherBetter, CurrentLo: rule.Lo, CurrentHi: rule.Hi,
		}
		applyPercentiles(&stat, rule.Metric, metricValues(samples, rule.Metric, rule.MinN))
		out = append(out, stat)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Metric == out[j].Metric {
			return out[i].UsedBy[0] < out[j].UsedBy[0]
		}
		return out[i].Metric < out[j].Metric
	})
	return out
}

func componentStatsFor(samples []sample, cfg analysis.ScorerConfig) []componentStats {
	seen := make(map[string]*componentStats)
	for _, axis := range cfg.Axes {
		for _, comp := range axis.Components {
			key := comp.Metric
			existing, ok := seen[key]
			if !ok {
				existing = &componentStats{
					Metric: comp.Metric, MinN: comp.MinN,
					HigherIsOK: comp.HigherBetter, CurrentLo: comp.Lo, CurrentHi: comp.Hi,
				}
				seen[key] = existing
			}
			if comp.MinN > existing.MinN {
				existing.MinN = comp.MinN
			}
			existing.UsedBy = append(existing.UsedBy, axis.Name)
		}
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	out := make([]componentStats, 0, len(keys))
	for _, key := range keys {
		stat := seen[key]
		applyPercentiles(stat, key, metricValues(samples, key, stat.MinN))
		out = append(out, *stat)
	}
	return out
}

func precisionFor(metric string) int {
	switch metric {
	case "aggression_index":
		return 2
	case "avg_loss_length":
		return 1
	default:
		return 3
	}
}

func round(value float64, digits int) float64 {
	scale := math.Pow(10, float64(digits))
	return math.Round(value*scale) / scale
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	values := append([]float64(nil), sorted...)
	sort.Float64s(values)
	if p <= 0 {
		return values[0]
	}
	if p >= 1 {
		return values[len(values)-1]
	}
	pos := p * float64(len(values)-1)
	lower := int(math.Floor(pos))
	upper := int(math.Ceil(pos))
	if lower == upper {
		return values[lower]
	}
	weight := pos - float64(lower)
	return values[lower]*(1-weight) + values[upper]*weight
}

func correlation(x, y []float64) float64 {
	if len(x) != len(y) || len(x) < 2 {
		return 0
	}
	var sumX, sumY float64
	for i := range x {
		sumX += x[i]
		sumY += y[i]
	}
	meanX := sumX / float64(len(x))
	meanY := sumY / float64(len(y))
	var cov, varX, varY float64
	for i := range x {
		dx, dy := x[i]-meanX, y[i]-meanY
		cov += dx * dy
		varX += dx * dx
		varY += dy * dy
	}
	if varX == 0 || varY == 0 {
		return 0
	}
	return cov / math.Sqrt(varX*varY)
}

func writeReport(path string, rep report) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Scoring Calibration\n\n")
	fmt.Fprintf(&b, "Generated: %s  \n", rep.GeneratedAt)
	if rep.RebuiltAt != "" {
		fmt.Fprintf(&b, "Rebuilt: %s from the captured sample", rep.RebuiltAt)
		if rep.Rescored {
			fmt.Fprintf(&b, ", rescored with the current `scoring.json`")
		}
		fmt.Fprintf(&b, "  \n")
	}
	fmt.Fprintf(&b, "Command: `go run ./cmd/calibrate -seed %d -window %d -max-games %d -min-games %d`\n\n",
		rep.Seed, rep.WindowMonths, rep.MaxGames, rep.MinGames)
	fmt.Fprintf(&b, "Sampled from Chess.com leaderboards, titled lists and country player lists.\n")
	fmt.Fprintf(&b, "Every score below comes from the deterministic Go engine over real published games.\n")
	fmt.Fprintf(&b, "Upstream calls were serial and used the configured contact User-Agent.\n\n")
	fmt.Fprintf(&b, "- candidates discovered: %d\n", rep.Candidates)
	fmt.Fprintf(&b, "- players attempted: %d\n", rep.Attempted)
	fmt.Fprintf(&b, "- players skipped (inactive, too few games, errors): %d\n", rep.Failed)
	fmt.Fprintf(&b, "- players analysed: %d\n", rep.SampleCount)
	fmt.Fprintf(&b, "- window: %d months, max %d games per player, minimum %d analysed games\n\n",
		rep.WindowMonths, rep.MaxGames, rep.MinGames)

	fmt.Fprintf(&b, "## Rating bands and OVR\n\n")
	fmt.Fprintf(&b, "| Band | Players | Mean OVR | Mean ATK | Mean DEF | Mean MNT |\n")
	fmt.Fprintf(&b, "| --- | ---: | ---: | ---: | ---: | ---: |\n")
	for _, band := range rep.Bands {
		fmt.Fprintf(&b, "| %s | %d | %.1f | %.1f | %.1f | %.1f |\n",
			band.Band, band.Players, band.MeanOVR, band.MeanATK, band.MeanDEF, band.MeanMNT)
	}
	fmt.Fprintf(&b, "\nOVR percentile 5/50/95: %.0f / %.0f / %.0f. ",
		rep.OVRP05, rep.OVRP50, rep.OVRP95)
	fmt.Fprintf(&b, "Pearson correlation between rating and OVR: %.3f. ", rep.Correlation)
	if rep.Monotonic {
		fmt.Fprintf(&b, "Mean OVR is monotonically non-decreasing across populated bands.\n\n")
	} else {
		fmt.Fprintf(&b, "**Mean OVR is not monotonically increasing across bands.**\n\n")
	}

	fmt.Fprintf(&b, "### Tier and archetype mix\n\n")
	fmt.Fprintf(&b, "| Tier | Count |\n| --- | ---: |\n")
	for _, tier := range sortedKeys(rep.Tiers) {
		fmt.Fprintf(&b, "| %s | %d |\n", tier, rep.Tiers[tier])
	}
	fmt.Fprintf(&b, "\n| Archetype | Count |\n| --- | ---: |\n")
	for _, arch := range sortedKeys(rep.Archetypes) {
		fmt.Fprintf(&b, "| %s | %d |\n", arch, rep.Archetypes[arch])
	}
	fmt.Fprintf(&b, "\n")

	fmt.Fprintf(&b, "## Component bounds\n\n")
	fmt.Fprintf(&b, "Suggested bounds are the 5th and 95th percentiles of the observed distribution ")
	fmt.Fprintf(&b, "for players meeting the component's `min_n`; a metric with fewer than 10 usable ")
	fmt.Fprintf(&b, "players keeps its current bounds. `higher_better` is unchanged.\n\n")
	fmt.Fprintf(&b, "| Metric | Used by | n | Current [lo, hi] | Observed p05 / p50 / p95 | Suggested [lo, hi] |\n")
	fmt.Fprintf(&b, "| --- | --- | ---: | --- | --- | --- |\n")
	for _, comp := range rep.Components {
		fmt.Fprintf(&b, "| `%s` | %s | %d | [%g, %g] | %g / %g / %g | [%g, %g] |\n",
			comp.Metric, strings.Join(comp.UsedBy, ", "), comp.Samples,
			comp.CurrentLo, comp.CurrentHi, comp.P05, comp.P50, comp.P95,
			comp.SuggestedLo, comp.SuggestedHi)
	}
	fmt.Fprintf(&b, "\n")

	fmt.Fprintf(&b, "## Insight rule bounds\n\n")
	fmt.Fprintf(&b, "Strength/weakness rules reuse these metrics with their own `min_n`, so their ")
	fmt.Fprintf(&b, "distributions can differ from the radar components above.\n\n")
	fmt.Fprintf(&b, "| Rule | Metric | n | Current [lo, hi] | Observed p05 / p50 / p95 | Suggested [lo, hi] |\n")
	fmt.Fprintf(&b, "| --- | --- | ---: | --- | --- | --- |\n")
	for _, comp := range rep.Insights {
		fmt.Fprintf(&b, "| `%s` | `%s` | %d | [%g, %g] | %g / %g / %g | [%g, %g] |\n",
			strings.Join(comp.UsedBy, ", "), comp.Metric, comp.Samples,
			comp.CurrentLo, comp.CurrentHi, comp.P05, comp.P50, comp.P95,
			comp.SuggestedLo, comp.SuggestedHi)
	}
	fmt.Fprintf(&b, "\n")

	fmt.Fprintf(&b, "## Method notes\n\n")
	fmt.Fprintf(&b, "- Each candidate is analysed with the same pure engine used by the API; no LLM is involved.\n")
	fmt.Fprintf(&b, "- Players with fewer than %d analysed games in the window are skipped.\n", rep.MinGames)
	fmt.Fprintf(&b, "- Rating bands use the primary time-class current rating at analysis time.\n")
	fmt.Fprintf(&b, "- Percentiles use linear interpolation between the two nearest order statistics.\n")
	fmt.Fprintf(&b, "- Scores are heuristics for insight and fun, not engine-grade evaluations.\n")
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func writeJSON(path string, rep report) error {
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func shuffle[T any](values []T, rng *rand.Rand) {
	rng.Shuffle(len(values), func(i, j int) { values[i], values[j] = values[j], values[i] })
}

func sleep(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
