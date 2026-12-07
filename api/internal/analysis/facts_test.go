package analysis

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/pgn"
)

const mateFactPGN = `[Event "Test"]
[Site "Chess.com"]
[Result "1-0"]
[TimeControl "600"]

1. e4 e5 2. Qh5 Nc6 3. Bc4 Nf6 4. Qxf7# 1-0
`

const oppositeCastlePGN = `[Event "Test"]
[Site "Chess.com"]
[Result "1/2-1/2"]
[TimeControl "300+2"]

1. e4 e5 2. Nf3 Nc6 3. Bc4 Bc5 4. O-O d6 5. d3 Bg4 6. Nc3 Qd7 7. Be3 O-O-O 8. h3 1/2-1/2
`

const clockFactPGN = `[Event "Test"]
[Site "Chess.com"]
[Result "*"]
[TimeControl "300+0"]

1. e4 {[%clk 0:04:00]} e5 {[%clk 0:04:30]} 2. Nf3 {[%clk 0:00:20]} Nc6 {[%clk 0:04:00]} *
`

func TestDefaultFactConfigComesFromScoringJSON(t *testing.T) {
	cfg, err := DefaultScoringConfig()
	if err != nil {
		t.Fatal(err)
	}
	got := DefaultFactConfig()
	if got != cfg.Facts {
		t.Errorf("DefaultFactConfig() = %+v, want %+v", got, cfg.Facts)
	}
	if (FactConfig{}).withDefaults() != got {
		t.Errorf("zero config did not fall back to embedded defaults")
	}
	partial := FactConfig{EarlyPlies: 12}
	filled := partial.withDefaults()
	if filled.EarlyPlies != 12 {
		t.Errorf("EarlyPlies = %d, want 12", filled.EarlyPlies)
	}
	if filled.SwingThreshold != got.SwingThreshold || filled.EndgameNonPawnMaterial != got.EndgameNonPawnMaterial || filled.TimeTroubleRatio != got.TimeTroubleRatio {
		t.Errorf("partial config = %+v, want other fields from %+v", filled, got)
	}
}

func TestExtractFactPrefersPGNECOAndOpening(t *testing.T) {
	replay := pgn.Replay{
		Moves: []pgn.Move{{Ply: 1, SAN: "e4"}},
		Tags: map[string]string{
			"ECO":    "B08",
			"ECOUrl": "https://www.chess.com/openings/Pirc-Defense-Classical-Variation",
		},
	}
	fact, err := ExtractFact(GameMeta{
		URL:       "https://www.chess.com/game/live/9",
		EndTime:   time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		TimeClass: "blitz",
		Color:     White,
		Result:    Win,
		ECO:       "https://www.chess.com/openings/Pirc-Defense-Classical-Variation",
	}, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if fact.ECO != "B08" {
		t.Errorf("ECO = %q, want B08", fact.ECO)
	}
	if fact.Opening != "Pirc Defense Classical Variation" {
		t.Errorf("Opening = %q", fact.Opening)
	}
}

func TestExtractFactIgnoresDailyClockForTimeTrouble(t *testing.T) {
	replay, err := pgn.Parse(`[Event "Daily"]
[White "Erik"]
[Black "Opp"]
[Result "1-0"]
[TimeClass "daily"]
[TimeControl "1/86400"]

1. e4 {[%clk 0:00:05]} e5 {[%clk 0:00:05]} 1-0
`)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	// TimeClass is intentionally absent from the upstream metadata so the PGN
	// tag is what resolves it.
	fact, err := ExtractFact(GameMeta{
		URL:         "https://www.chess.com/game/daily/1",
		EndTime:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Color:       White,
		Result:      Win,
		TimeControl: "1/86400",
	}, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if fact.TimeClass != "daily" {
		t.Errorf("TimeClass = %q, want daily", fact.TimeClass)
	}
	if fact.ClockAvailable || fact.TimeTrouble || fact.MinClockRatio != nil {
		t.Errorf("daily clock metrics = available %v, trouble %v, ratio %v",
			fact.ClockAvailable, fact.TimeTrouble, fact.MinClockRatio)
	}
}

func TestExtractFactRejectsInvalidPGNECOAndCollectionURL(t *testing.T) {
	replay := pgn.Replay{
		Moves: []pgn.Move{{Ply: 1, SAN: "e4"}},
		Tags: map[string]string{
			"ECO":    "?",
			"ECOUrl": "https://www.chess.com/openings/",
		},
	}
	fact, err := ExtractFact(GameMeta{
		URL:       "https://www.chess.com/game/live/10",
		EndTime:   time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		TimeClass: "blitz",
		Color:     White,
		Result:    Win,
		ECO:       "B08",
	}, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if fact.ECO != "B08" {
		t.Errorf("ECO = %q, want valid metadata B08", fact.ECO)
	}
	if fact.Opening != "" {
		t.Errorf("Opening = %q, want empty", fact.Opening)
	}
}

func TestExtractFactMateWin(t *testing.T) {
	replay, err := pgn.Parse(mateFactPGN)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	own, opp := 1500, 1520
	fact, err := ExtractFact(GameMeta{
		URL:           "https://www.chess.com/game/live/1",
		EndTime:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		TimeClass:     "blitz",
		Color:         White,
		Result:        Win,
		OwnResultCode: "win",
		OppResultCode: "checkmated",
		OwnRating:     &own,
		OppRating:     &opp,
		TimeControl:   "600",
	}, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if !fact.WonByMate {
		t.Error("WonByMate = false, want true")
	}
	if fact.Captures30 != 1 || fact.Checks30 != 1 {
		t.Errorf("captures/checks = %d/%d, want 1/1", fact.Captures30, fact.Checks30)
	}
	if fact.MaxAdvantage != 1 || fact.MaxDeficit != 0 {
		t.Errorf("material swing = +%d/-%d, want +1/0", fact.MaxAdvantage, fact.MaxDeficit)
	}
	if fact.ClockAvailable {
		t.Error("ClockAvailable = true for PGN without clocks")
	}
	if fact.FeaturesVersion != FeaturesVersion {
		t.Errorf("FeaturesVersion = %d, want %d", fact.FeaturesVersion, FeaturesVersion)
	}
	if fact.EndTime.Location() != time.UTC {
		t.Errorf("EndTime location = %v, want UTC", fact.EndTime.Location())
	}
}

func TestExtractFactOppositeCastling(t *testing.T) {
	replay, err := pgn.Parse(oppositeCastlePGN)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	fact, err := ExtractFact(GameMeta{
		URL:           "https://www.chess.com/game/live/2",
		EndTime:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		TimeClass:     "blitz",
		Color:         White,
		Result:        Draw,
		OwnResultCode: "agreed",
		OppResultCode: "agreed",
		TimeControl:   "300+2",
	}, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if fact.CastledSide != "king" {
		t.Errorf("CastledSide = %q, want king", fact.CastledSide)
	}
	if fact.OpponentCastledSide != "queen" {
		t.Errorf("OpponentCastledSide = %q, want queen", fact.OpponentCastledSide)
	}
	if !fact.OppositeCastling {
		t.Error("OppositeCastling = false, want true")
	}
}

func TestExtractFactTimeTrouble(t *testing.T) {
	replay, err := pgn.Parse(clockFactPGN)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	fact, err := ExtractFact(GameMeta{
		URL:           "https://www.chess.com/game/live/3",
		EndTime:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		TimeClass:     "blitz",
		Color:         White,
		Result:        Draw,
		OwnResultCode: "agreed",
		OppResultCode: "agreed",
		TimeControl:   "300+0",
	}, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if !fact.ClockAvailable {
		t.Fatal("ClockAvailable = false, want true")
	}
	if fact.MinClockRatio == nil {
		t.Fatal("MinClockRatio = nil")
	}
	if math.Abs(*fact.MinClockRatio-20.0/300.0) > 1e-9 {
		t.Errorf("MinClockRatio = %v, want %v", *fact.MinClockRatio, 20.0/300.0)
	}
	if !fact.TimeTrouble {
		t.Error("TimeTrouble = false, want true")
	}
}

func TestExtractFactMaterialAndEndgame(t *testing.T) {
	replay := pgn.Replay{
		Moves: []pgn.Move{
			{Ply: 1, SAN: "e4"},
			{Ply: 2, SAN: "d5"},
			{Ply: 3, SAN: "exd5"},
			{Ply: 4, SAN: "Qxd5"},
			{Ply: 5, SAN: "Nc3"},
		},
		StartingMaterial: 0,
		MaterialAfter:    []int{-3, -3, -2, -9, 0},
		QueensOffAfter:   []bool{false, false, false, false, false},
		NonPawnAfter:     []int{40, 40, 40, 40, 19},
	}
	fact, err := ExtractFact(GameMeta{
		URL:           "https://www.chess.com/game/live/4",
		EndTime:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		TimeClass:     "rapid",
		Color:         White,
		Result:        Win,
		OwnResultCode: "win",
		OppResultCode: "resigned",
	}, replay, FactConfig{EndgameNonPawnMaterial: 20})
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if fact.MaxDeficit != 9 {
		t.Errorf("MaxDeficit = %d, want 9", fact.MaxDeficit)
	}
	if fact.MaxAdvantage != 0 {
		t.Errorf("MaxAdvantage = %d, want 0", fact.MaxAdvantage)
	}
	if !fact.Comeback {
		t.Error("Comeback = false, want true")
	}
	if fact.BlownWin {
		t.Error("BlownWin = true, want false")
	}
	if !fact.EndgameReached {
		t.Fatal("EndgameReached = false, want true")
	}
	if fact.EndgameEntryBalance != 0 {
		t.Errorf("EndgameEntryBalance = %d, want 0", fact.EndgameEntryBalance)
	}
}

func TestExtractFactBlackPerspectiveAndBlownWin(t *testing.T) {
	replay := pgn.Replay{
		Moves:            []pgn.Move{{Ply: 1}, {Ply: 2}, {Ply: 3}},
		MaterialAfter:    []int{-3, -3, 0},
		QueensOffAfter:   []bool{false, false, false},
		NonPawnAfter:     []int{30, 30, 30},
		StartingMaterial: 0,
	}
	fact, err := ExtractFact(GameMeta{
		URL:           "https://www.chess.com/game/live/5",
		EndTime:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		TimeClass:     "blitz",
		Color:         Black,
		Result:        Loss,
		OwnResultCode: "resigned",
		OppResultCode: "win",
	}, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if fact.MaxDeficit != 0 {
		t.Errorf("MaxDeficit = %d, want 0", fact.MaxDeficit)
	}
	if fact.MaxAdvantage != 3 {
		t.Errorf("MaxAdvantage = %d, want 3 (black was three points up)", fact.MaxAdvantage)
	}
	if !fact.BlownWin {
		t.Error("BlownWin = false, want true")
	}
	if fact.Comeback {
		t.Error("Comeback = true, want false")
	}
}

func TestExtractFactEarlyCountsOnlyPlayerMoves(t *testing.T) {
	moves := make([]pgn.Move, 32)
	for i := range moves {
		moves[i] = pgn.Move{Ply: i + 1}
	}
	moves[0].Capture = true  // own ply 1
	moves[1].Capture = true  // opponent ply 2
	moves[2].Check = true    // own ply 3
	moves[3].Check = true    // opponent ply 4
	moves[30].Capture = true // own ply 31, outside window
	replay := pgn.Replay{
		Moves:          moves,
		MaterialAfter:  make([]int, len(moves)),
		QueensOffAfter: make([]bool, len(moves)),
		NonPawnAfter:   make([]int, len(moves)),
	}
	fact, err := ExtractFact(GameMeta{
		URL:           "https://www.chess.com/game/live/6",
		EndTime:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		TimeClass:     "blitz",
		Color:         White,
		Result:        Draw,
		OwnResultCode: "agreed",
		OppResultCode: "agreed",
	}, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	if fact.Captures30 != 1 || fact.Checks30 != 1 {
		t.Errorf("captures/checks = %d/%d, want 1/1", fact.Captures30, fact.Checks30)
	}
}

func TestExtractFactRejectsInvalidMeta(t *testing.T) {
	replay := pgn.Replay{Moves: []pgn.Move{{Ply: 1}}}
	tests := []struct {
		name string
		meta GameMeta
	}{
		{"missing URL", GameMeta{Color: White, Result: Win}},
		{"bad colour", GameMeta{URL: "https://www.chess.com/game/live/7", Color: "green", Result: Win}},
		{"bad result", GameMeta{URL: "https://www.chess.com/game/live/7", Color: White, Result: "maybe"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ExtractFact(tc.meta, replay, DefaultFactConfig()); err == nil {
				t.Fatal("ExtractFact() error = nil, want validation error")
			}
		})
	}
}

func TestExtractFactGoldenRealGame(t *testing.T) {
	month := readMonthFixture(t, filepath.Join("..", "..", "testdata", "month_erik_2014_01.json"))
	var selected *monthGame
	for i := range month.Games {
		if month.Games[i].URL == "https://www.chess.com/game/live/691695821" {
			selected = &month.Games[i]
			break
		}
	}
	if selected == nil {
		t.Fatal("golden game not found in fixture")
	}
	replay, err := pgn.Parse(selected.PGN)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	meta := GameMeta{
		URL:           selected.URL,
		EndTime:       time.Unix(selected.EndTime, 0).UTC(),
		TimeClass:     selected.TimeClass,
		Color:         Black,
		Result:        Win,
		OwnResultCode: selected.Black.Result,
		OppResultCode: selected.White.Result,
		OwnRating:     &selected.Black.Rating,
		OppRating:     &selected.White.Rating,
		ECO:           "B08",
		TimeControl:   selected.TimeControl,
	}
	fact, err := ExtractFact(meta, replay, DefaultFactConfig())
	if err != nil {
		t.Fatalf("ExtractFact() error = %v", err)
	}
	got, err := json.MarshalIndent(fact, "", "  ")
	if err != nil {
		t.Fatalf("marshal fact: %v", err)
	}
	golden := filepath.Join("testdata", "erik_2014_01_05_fact.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, append(got, '\n'), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if string(got) != strings.TrimSpace(string(want)) {
		t.Errorf("fact mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func BenchmarkExtractFact(b *testing.B) {
	month := readMonthFixture(b, filepath.Join("..", "..", "testdata", "month_erik_2014_01.json"))
	var selected *monthGame
	for i := range month.Games {
		if month.Games[i].URL == "https://www.chess.com/game/live/691695821" {
			selected = &month.Games[i]
			break
		}
	}
	if selected == nil {
		b.Fatal("benchmark game not found")
	}
	replay, err := pgn.Parse(selected.PGN)
	if err != nil {
		b.Fatal(err)
	}
	meta := GameMeta{
		URL:           selected.URL,
		EndTime:       time.Unix(selected.EndTime, 0).UTC(),
		TimeClass:     selected.TimeClass,
		Color:         Black,
		Result:        Win,
		OwnResultCode: selected.Black.Result,
		OppResultCode: selected.White.Result,
		TimeControl:   selected.TimeControl,
	}
	cfg := DefaultFactConfig()
	b.ResetTimer()
	for range b.N {
		if _, err := ExtractFact(meta, replay, cfg); err != nil {
			b.Fatal(err)
		}
	}
}

type monthFixture struct {
	Games []monthGame `json:"games"`
}

type monthGame struct {
	URL         string `json:"url"`
	PGN         string `json:"pgn"`
	TimeControl string `json:"time_control"`
	EndTime     int64  `json:"end_time"`
	TimeClass   string `json:"time_class"`
	White       struct {
		Rating int    `json:"rating"`
		Result string `json:"result"`
	} `json:"white"`
	Black struct {
		Rating int    `json:"rating"`
		Result string `json:"result"`
	} `json:"black"`
}

type fixtureTB interface {
	Helper()
	Fatalf(format string, args ...any)
	Fatal(args ...any)
}

func readMonthFixture(t fixtureTB, path string) monthFixture {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read month fixture: %v", err)
	}
	var month monthFixture
	if err := json.Unmarshal(b, &month); err != nil {
		t.Fatalf("decode month fixture: %v", err)
	}
	if len(month.Games) == 0 {
		t.Fatal("month fixture has no games")
	}
	return month
}
