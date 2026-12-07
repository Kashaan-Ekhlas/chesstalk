package pgn

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const matePGN = `[Event "Test"]
[Site "Chess.com"]
[Result "1-0"]
[TimeControl "600"]

1. e4 e5 2. Qh5 Nc6 3. Bc4 Nf6 4. Qxf7# 1-0
`

const castlePGN = `[Event "Test"]
[Site "Chess.com"]
[Result "*"]

1. e4 e5 2. Nf3 Nc6 3. Bc4 Bc5 4. O-O Nf6 5. d3 d6 6. Nc3 O-O 7. Bg5 Be6 8. Nd5 Bxd5 9. Bxd5 Nd4 10. Nxd4 Bxd4 11. c3 Bb6 12. Qd2 c6 13. Bb3 Qe7 14. Rae1 Rad8 *
`

type testHelper interface {
	Helper()
	Fatalf(format string, args ...any)
	Fatal(args ...any)
}

func fixtureGame(t testHelper) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "month_erik_2014_01.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var month struct {
		Games []struct {
			PGN string `json:"pgn"`
		} `json:"games"`
	}
	if err := json.Unmarshal(b, &month); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	for _, g := range month.Games {
		if strings.Contains(g.PGN, "[%clk") {
			return g.PGN
		}
	}
	t.Fatal("fixture has no game with clocks")
	return ""
}

func TestParseClock(t *testing.T) {
	tests := []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"0:05:00", 5 * time.Minute, true},
		{"1:02:03.4", time.Hour + 2*time.Minute + 3400*time.Millisecond, true},
		{"0:03", 3 * time.Second, true},
		{" 0:00:01.5 ", 1500 * time.Millisecond, true},
		{"", 0, false},
		{"banana", 0, false},
		{"1:2:3:4", 0, false},
		{"-1:00", 0, false},
		{"0:-1", 0, false},
	}
	for _, tc := range tests {
		got, ok := ParseClock(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("ParseClock(%q) = %v,%v want %v,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseCheckmate(t *testing.T) {
	r, err := Parse(matePGN)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if !r.Checkmate {
		t.Error("checkmate not detected")
	}
	last := r.Moves[len(r.Moves)-1]
	if !last.Mate || !last.Check || !last.Capture {
		t.Errorf("last move = %+v, want mate/check/capture", last)
	}
	if r.Result != ResultWhiteWin {
		t.Errorf("result = %v", r.Result)
	}
	if len(r.MaterialAfter) != len(r.Moves) {
		t.Errorf("material snapshots = %d, moves = %d", len(r.MaterialAfter), len(r.Moves))
	}
}

func TestParseCastlingSides(t *testing.T) {
	r, err := Parse(castlePGN)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	var white, black string
	for _, m := range r.Moves {
		if m.Castle == "" {
			continue
		}
		if m.Ply%2 == 1 {
			white = m.Castle
		} else {
			black = m.Castle
		}
	}
	if white != "king" || black != "king" {
		t.Errorf("castling white=%q black=%q, want king/king", white, black)
	}
}

func TestParseClockCommentsFromRealGame(t *testing.T) {
	r, err := Parse(fixtureGame(t))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(r.Moves) == 0 {
		t.Fatal("no moves")
	}
	withClock := 0
	for _, m := range r.Moves {
		if m.HasClock {
			withClock++
		}
	}
	if withClock == 0 {
		t.Error("no clock comments parsed from real PGN")
	}
	if r.Tags["ECO"] == "" {
		t.Error("ECO tag missing")
	}
	if len(r.MaterialAfter) != len(r.Moves) || len(r.QueensOffAfter) != len(r.Moves) || len(r.NonPawnAfter) != len(r.Moves) {
		t.Error("material snapshot lengths do not match moves")
	}
}

func TestParseRejectsEmpty(t *testing.T) {
	if _, err := Parse(""); err == nil {
		t.Error("Parse(empty) = nil error")
	}
	if _, err := Parse(`[Event "x"]`); err == nil {
		t.Error("Parse(header only) = nil error")
	}
}

func TestParseLeadingBlankLines(t *testing.T) {
	r, err := Parse("\n\n" + matePGN)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if r.Result != ResultWhiteWin {
		t.Errorf("result = %v, want white win", r.Result)
	}
	if r.Tags["TimeControl"] != "600" {
		t.Errorf("TimeControl = %q, want 600", r.Tags["TimeControl"])
	}
	if !r.Checkmate {
		t.Error("checkmate not detected")
	}
}

func TestParseUsesSAN(t *testing.T) {
	r, err := Parse(matePGN)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want := []string{"e4", "e5", "Qh5", "Nc6", "Bc4", "Nf6", "Qxf7#"}
	if len(r.Moves) != len(want) {
		t.Fatalf("moves = %d, want %d", len(r.Moves), len(want))
	}
	for i, san := range want {
		if r.Moves[i].SAN != san {
			t.Errorf("move %d SAN = %q, want %q", i+1, r.Moves[i].SAN, san)
		}
	}
}

func TestParseMalformedInputDoesNotPanic(t *testing.T) {
	for _, text := range []string{"21", "1", "[Event", "\x00\x01"} {
		if _, err := Parse(text); err == nil {
			t.Errorf("Parse(%q) = nil error, want error", text)
		}
	}
}

func FuzzParseClock(f *testing.F) {
	for _, seed := range []string{"0:05:00", "1:02:03.4", "0:03", "", "banana", "::::", "999999:999999:999999"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		// Must never panic; duration may be clamped by overflow but the bool is
		// the only contract callers use.
		_, _ = ParseClock(value)
	})
}

func FuzzParse(f *testing.F) {
	f.Add(matePGN)
	f.Add(castlePGN)
	f.Add("\n\n" + matePGN)
	f.Add("21")
	f.Add("not a pgn at all")
	if pgn := fixtureGame(f); pgn != "" {
		f.Add(pgn)
	}
	f.Fuzz(func(t *testing.T, text string) {
		_, _ = Parse(text)
	})
}

func BenchmarkParseFixture(b *testing.B) {
	text, err := os.ReadFile(filepath.Join("..", "..", "testdata", "month_erik_2014_01.json"))
	if err != nil {
		b.Fatal(err)
	}
	var month struct {
		Games []struct {
			PGN string `json:"pgn"`
		} `json:"games"`
	}
	if err := json.Unmarshal(text, &month); err != nil {
		b.Fatal(err)
	}
	if len(month.Games) == 0 {
		b.Fatal("no games")
	}
	pgn := month.Games[0].PGN
	b.SetBytes(int64(len(pgn)))
	b.ResetTimer()
	for range b.N {
		if _, err := Parse(pgn); err != nil {
			b.Fatal(err)
		}
	}
}
