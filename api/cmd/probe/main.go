// Command probe performs a manual, read-only live fetch against the Chess.com
// Public API and prints what the analysis pipeline will see. It never writes
// to the database.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "probe failed:", err)
		os.Exit(1)
	}
}

func run() error {
	username := flag.String("username", "erik", "Chess.com username")
	month := flag.String("month", "", "month to fetch as YYYY-MM (default: newest archive)")
	base := flag.String("base", envOr("CHESSCOM_BASE_URL", "https://api.chess.com/pub"), "PubAPI base URL")
	flag.Parse()

	userAgent := strings.TrimSpace(os.Getenv("CHESSCOM_USER_AGENT"))
	if userAgent == "" {
		return fmt.Errorf("set CHESSCOM_USER_AGENT with contact information, e.g. 'chesstalk/0.1 (contact: you@example.com)'")
	}
	if err := chesscom.ValidateUsername(*username); err != nil {
		return err
	}

	client, err := chesscom.New(chesscom.Config{
		BaseURL:   *base,
		UserAgent: userAgent,
		Cache:     chesscom.NewMemoryCache(),
	})
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	profile, err := client.Player(ctx, *username)
	if err != nil {
		return fmt.Errorf("profile: %w", err)
	}
	fmt.Printf("player: %s (%s) id=%d status=%s country=%s title=%q\n",
		profile.Username, profile.Name, profile.PlayerID, profile.Status, profile.CountryCode(), profile.Title)

	stats, err := client.Stats(ctx, *username)
	if err != nil {
		return fmt.Errorf("stats: %w", err)
	}
	for _, class := range []string{"bullet", "blitz", "rapid", "daily"} {
		tc := stats.ByTimeClass(class)
		if tc == nil || tc.Last == nil {
			continue
		}
		fmt.Printf("  %-6s rating=%d best=%d record=%d/%d/%d\n", class, tc.Last.Rating, bestRating(tc), tc.Record.Win, tc.Record.Loss, tc.Record.Draw)
	}

	archives, err := client.Archives(ctx, *username)
	if err != nil {
		return fmt.Errorf("archives: %w", err)
	}
	fmt.Printf("archives: %d months (%s .. %s)\n", len(archives.Archives), firstArchive(archives.Archives), lastArchive(archives.Archives))

	year, monthNum, err := chooseMonth(client, archives.Archives, *month)
	if err != nil {
		return err
	}

	games, err := client.MonthGames(ctx, *username, year, monthNum)
	if err != nil {
		return fmt.Errorf("month %04d/%02d: %w", year, monthNum, err)
	}
	withClock, rated, chess := 0, 0, 0
	classes := map[string]int{}
	for i := range games.Games {
		g := &games.Games[i]
		if strings.Contains(g.PGN, "[%clk") {
			withClock++
		}
		if g.Rated != nil && *g.Rated {
			rated++
		}
		if g.Rules == "chess" {
			chess++
		}
		classes[g.TimeClass]++
	}
	fmt.Printf("month %04d/%02d: games=%d chess=%d rated=%d with_clocks=%d classes=%v\n",
		year, monthNum, len(games.Games), chess, rated, withClock, classes)
	if len(games.Games) > 0 {
		g := games.Games[0]
		fmt.Printf("first game: %s %s vs %s pgn_bytes=%d\n", g.TimeClass, g.White.Username, g.Black.Username, len(g.PGN))
	}
	return nil
}

func chooseMonth(client *chesscom.Client, archives []string, month string) (year, monthNum int, err error) {
	if month != "" {
		t, err := time.Parse("2006-01", month)
		if err != nil {
			return 0, 0, fmt.Errorf("parse -month: %w", err)
		}
		return t.Year(), int(t.Month()), nil
	}
	if len(archives) == 0 {
		return 0, 0, fmt.Errorf("no game archives")
	}
	return client.ParseArchive(archives[len(archives)-1])
}

func bestRating(tc *chesscom.TimeClassStats) int {
	if tc.Best == nil {
		return 0
	}
	return tc.Best.Rating
}

func firstArchive(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func lastArchive(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
