package jobs

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
)

// timeClasses is the deterministic priority order used for ties when selecting
// the primary time class by game count.
var timeClasses = []string{"bullet", "blitz", "rapid", "daily"}

func isTimeClass(class string) bool {
	for _, candidate := range timeClasses {
		if class == candidate {
			return true
		}
	}
	return false
}

// eligibleGame reports whether a game can become an analysis fact.
func eligibleGame(game *chesscom.Game) bool {
	if !strings.EqualFold(strings.TrimSpace(game.Rules), "chess") {
		return false
	}
	if game.Rated != nil && !*game.Rated {
		return false
	}
	if strings.TrimSpace(game.PGN) == "" {
		return false
	}
	return isTimeClass(game.TimeClass)
}

// filterGames keeps only rated standard-chess games with a replayable PGN and
// de-duplicates by URL. A non-positive maxGames keeps every eligible game; a
// positive cap truncates to the newest entries.
func filterGames(games []chesscom.Game, maxGames int) []chesscom.Game {
	out := make([]chesscom.Game, 0, len(games))
	seen := make(map[string]bool, len(games))
	for i := range games {
		game := games[i]
		if !eligibleGame(&game) {
			continue
		}
		if seen[game.URL] {
			continue
		}
		seen[game.URL] = true
		out = append(out, game)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].EndTime == out[j].EndTime {
			return out[i].URL > out[j].URL
		}
		return out[i].EndTime > out[j].EndTime
	})
	if maxGames > 0 && len(out) > maxGames {
		out = out[:maxGames]
	}
	return out
}

// chooseTimeClass returns the most common time class, honouring an explicit
// override. Ties use the documented priority order.
func chooseTimeClass(games []chesscom.Game, override string) (chosen string, counts map[string]int, err error) {
	counts = make(map[string]int, len(timeClasses))
	for i := range games {
		counts[games[i].TimeClass]++
	}
	if override != "" {
		if counts[override] == 0 {
			return "", counts, fmt.Errorf("no %s games in the selected window: %w", override, ErrNoGames)
		}
		return override, counts, nil
	}
	best := ""
	for _, candidate := range timeClasses {
		if counts[candidate] > counts[best] {
			best = candidate
		}
	}
	if best == "" {
		return "", counts, ErrNoGames
	}
	return best, counts, nil
}

// archiveYearMonth extracts the year and month from an archive URL such as
// https://api.chess.com/pub/player/erik/games/2024/05.
func archiveYearMonth(raw string) (year, month int, err error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return 0, 0, fmt.Errorf("parse archive URL %q: %w", raw, err)
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 2 {
		return 0, 0, fmt.Errorf("archive URL %q has no year/month", raw)
	}
	year, err = strconv.Atoi(parts[len(parts)-2])
	if err != nil || year < 2007 || year > 3000 {
		return 0, 0, fmt.Errorf("archive URL %q has invalid year", raw)
	}
	month, err = strconv.Atoi(parts[len(parts)-1])
	if err != nil || month < 1 || month > 12 {
		return 0, 0, fmt.Errorf("archive URL %q has invalid month", raw)
	}
	return year, month, nil
}
