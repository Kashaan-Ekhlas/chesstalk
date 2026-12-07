package jobs

import (
	"testing"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
)

func boolPtr(v bool) *bool { return &v }

func game(url, class, rules, result string, endTime int64, rated bool) chesscom.Game {
	return chesscom.Game{
		URL: url, TimeClass: class, Rules: rules, PGN: "1. e4 *",
		EndTime: endTime, Rated: boolPtr(rated),
		White: chesscom.Side{Username: "erik", Result: result, Rating: 1700},
		Black: chesscom.Side{Username: "opp", Result: "resigned", Rating: 1600},
	}
}

func TestFilterGames(t *testing.T) {
	games := []chesscom.Game{
		game("https://c/1", "blitz", "chess", "win", 300, true),
		game("https://c/2", "blitz", "chess", "win", 400, false),   // unrated
		game("https://c/3", "blitz", "chess960", "win", 500, true), // variant
		game("https://c/4", "blitz", "chess", "win", 600, true),    // no PGN
		game("https://c/5", "bullet", "chess", "win", 700, true),   // newer
		game("https://c/1", "blitz", "chess", "win", 300, true),    // duplicate URL
		game("https://c/6", "blitz", "chess", "win", 200, true),    // older
	}
	games[3].PGN = ""

	got := filterGames(games, 0)
	if len(got) != 3 {
		t.Fatalf("filterGames() = %d games, want 3", len(got))
	}
	if got[0].URL != "https://c/5" || got[1].URL != "https://c/1" || got[2].URL != "https://c/6" {
		t.Errorf("order = %q, %q, %q", got[0].URL, got[1].URL, got[2].URL)
	}
	if limited := filterGames(games, 2); len(limited) != 2 || limited[0].URL != "https://c/5" {
		t.Errorf("limit = %+v", limited)
	}
}

func TestChooseTimeClass(t *testing.T) {
	games := []chesscom.Game{
		{TimeClass: "blitz"}, {TimeClass: "blitz"}, {TimeClass: "bullet"},
	}
	class, counts, err := chooseTimeClass(games, "")
	if err != nil || class != "blitz" || counts["blitz"] != 2 {
		t.Fatalf("chooseTimeClass() = %q, %v, %v", class, counts, err)
	}
	class, _, err = chooseTimeClass(games, "bullet")
	if err != nil || class != "bullet" {
		t.Fatalf("override = %q, %v", class, err)
	}
	if _, _, err := chooseTimeClass(games, "rapid"); err == nil {
		t.Fatal("expected error for missing override class")
	}
	if _, _, err := chooseTimeClass(nil, ""); err == nil {
		t.Fatal("expected error for empty input")
	}
}

func TestChooseTimeClassTieOrder(t *testing.T) {
	// Equal counts resolve in bullet, blitz, rapid, daily order.
	games := []chesscom.Game{{TimeClass: "daily"}, {TimeClass: "bullet"}}
	class, _, err := chooseTimeClass(games, "")
	if err != nil {
		t.Fatalf("chooseTimeClass() error = %v", err)
	}
	if class != "bullet" {
		t.Fatalf("class = %q, want bullet", class)
	}
}

func TestArchiveYearMonth(t *testing.T) {
	tests := []struct {
		in          string
		year, month int
		ok          bool
	}{
		{"https://api.chess.com/pub/player/erik/games/2024/05", 2024, 5, true},
		{"https://api.chess.com/pub/player/erik/games/2024/05/", 2024, 5, true},
		{"https://api.chess.com/pub/player/erik/games/nope/05", 0, 0, false},
		{"https://api.chess.com/pub/player/erik/games/2024/13", 0, 0, false},
		{"not a url", 0, 0, false},
	}
	for _, tc := range tests {
		year, month, err := archiveYearMonth(tc.in)
		if tc.ok != (err == nil) {
			t.Errorf("archiveYearMonth(%q) error = %v", tc.in, err)
			continue
		}
		if tc.ok && (year != tc.year || month != tc.month) {
			t.Errorf("archiveYearMonth(%q) = %d,%d want %d,%d", tc.in, year, month, tc.year, tc.month)
		}
	}
}

func TestResultFromCode(t *testing.T) {
	tests := map[string]string{
		"win": "win", "agreed": "draw", "repetition": "draw", "stalemate": "draw",
		"insufficient": "draw", "50move": "draw", "timevsinsufficient": "draw",
		"checkmated": "loss", "resigned": "loss", "timeout": "loss", "abandoned": "loss",
	}
	for code, want := range tests {
		got, ok := resultFromCode(code)
		if !ok || string(got) != want {
			t.Errorf("resultFromCode(%q) = %q,%v want %q", code, got, ok, want)
		}
	}
	if _, ok := resultFromCode("something-new"); ok {
		t.Error("unknown result code was accepted")
	}
}

func TestGameMeta(t *testing.T) {
	oppRating := 1500
	g := chesscom.Game{
		URL: "https://c/1", EndTime: 100, TimeClass: "blitz",
		White: chesscom.Side{Username: "Erik", Result: "win", Rating: 1700},
		Black: chesscom.Side{Username: "opp", Result: "resigned", Rating: oppRating},
		ECO:   "https://www.chess.com/openings/Pirc-Defense",
	}
	meta, ok, err := gameMeta(g, "erik")
	if err != nil || !ok {
		t.Fatalf("gameMeta() = %v, %v", ok, err)
	}
	if meta.Color != "white" || meta.Result != "win" || meta.OppRating == nil || *meta.OppRating != 1500 {
		t.Errorf("meta = %+v", meta)
	}
	if got, ok, err := gameMeta(g, "erik"); !ok || err != nil || got.OwnRating == nil {
		t.Errorf("own rating missing: %+v, %v, %v", got, ok, err)
	}

	// Player not in the game is skipped, not an error.
	if _, ok, err := gameMeta(g, "someone-else"); ok || err != nil {
		t.Errorf("unrelated game = %v, %v", ok, err)
	}
	// Missing end time is an error so the caller can log and skip.
	g.EndTime = 0
	if _, _, err := gameMeta(g, "erik"); err == nil {
		t.Error("missing end time accepted")
	}
}

func TestBackoff(t *testing.T) {
	tests := []struct {
		attempt int
		min     int64
	}{
		{1, 2000}, {2, 4000}, {3, 8000}, {99, 300000},
	}
	for _, tc := range tests {
		if got := Backoff(tc.attempt, 0).Milliseconds(); got != tc.min {
			t.Errorf("Backoff(%d) = %d ms, want %d", tc.attempt, got, tc.min)
		}
		if jittered := Backoff(tc.attempt, 0.999); jittered < Backoff(tc.attempt, 0) {
			t.Errorf("jitter moved Backoff(%d) backwards", tc.attempt)
		}
	}
}
