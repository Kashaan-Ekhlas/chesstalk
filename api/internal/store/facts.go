package store

import (
	"context"
	"fmt"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store/db"
)

// UpsertFacts inserts or updates game facts by game URL. It is idempotent so
// retried jobs never duplicate games.
func (s *Store) UpsertFacts(ctx context.Context, playerID int64, facts []analysis.Fact) error {
	for i := range facts {
		f := &facts[i]
		err := s.q.UpsertGameFact(ctx, db.UpsertGameFactParams{
			PlayerID:            playerID,
			GameUrl:             f.GameURL,
			EndTime:             f.EndTime,
			TimeClass:           f.TimeClass,
			Color:               string(f.Color),
			Result:              string(f.Result),
			OwnResultCode:       f.OwnResultCode,
			OppResultCode:       f.OppResultCode,
			OwnRating:           intPtr32(f.OwnRating),
			OppRating:           intPtr32(f.OppRating),
			Plies:               safeInt32(f.Plies),
			Eco:                 nullableString(f.ECO),
			Opening:             nullableString(f.Opening),
			Accuracy:            f.Accuracy,
			ClockAvailable:      f.ClockAvailable,
			TimeTrouble:         f.TimeTrouble,
			MinClockRatio:       f.MinClockRatio,
			Captures30:          safeInt32(f.Captures30),
			Checks30:            safeInt32(f.Checks30),
			CastledSide:         f.CastledSide,
			OpponentCastledSide: f.OpponentCastledSide,
			OppositeCastling:    f.OppositeCastling,
			MaxDeficit:          safeInt32(f.MaxDeficit),
			MaxAdvantage:        safeInt32(f.MaxAdvantage),
			EndgameReached:      f.EndgameReached,
			EndgameEntryBalance: safeInt32(f.EndgameEntryBalance),
			WonByMate:           f.WonByMate,
			Comeback:            f.Comeback,
			BlownWin:            f.BlownWin,
			TimeControl:         nullableString(f.TimeControl),
			BalanceAt20:         intPtr32(f.BalanceAt20),
			FeaturesVersion:     safeInt32(f.FeaturesVersion),
		})
		if err != nil {
			return fmt.Errorf("upsert game fact %s: %w", f.GameURL, err)
		}
	}
	return nil
}

// ListFacts returns all facts for a player, newest first, optionally filtered
// by time class.
func (s *Store) ListFacts(ctx context.Context, playerID int64, timeClass string) ([]analysis.Fact, error) {
	if timeClass == "" {
		rows, err := s.q.ListGameFactsByPlayer(ctx, playerID)
		if err != nil {
			return nil, fmt.Errorf("list game facts: %w", err)
		}
		return toFacts(rows), nil
	}
	rows, err := s.q.ListGameFactsByPlayerAndClass(ctx, db.ListGameFactsByPlayerAndClassParams{
		PlayerID: playerID, TimeClass: timeClass,
	})
	if err != nil {
		return nil, fmt.Errorf("list game facts by class: %w", err)
	}
	return toFacts(rows), nil
}

// CountFacts returns the number of stored facts for a player.
func (s *Store) CountFacts(ctx context.Context, playerID int64) (int, error) {
	n, err := s.q.CountGameFactsByPlayer(ctx, playerID)
	if err != nil {
		return 0, fmt.Errorf("count game facts: %w", err)
	}
	return int(n), nil
}

// KnownGameURLs returns the set of game URLs already stored for a player.
func (s *Store) KnownGameURLs(ctx context.Context, playerID int64) (map[string]struct{}, error) {
	urls, err := s.q.ListGameURLsByPlayer(ctx, playerID)
	if err != nil {
		return nil, fmt.Errorf("list game urls: %w", err)
	}
	out := make(map[string]struct{}, len(urls))
	for _, url := range urls {
		out[url] = struct{}{}
	}
	return out, nil
}

// DistinctPlayerIDs lists player ids that have facts, for reanalysis.
func (s *Store) DistinctPlayerIDs(ctx context.Context) ([]int64, error) {
	ids, err := s.q.ListPlayersWithFacts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list players with facts: %w", err)
	}
	return ids, nil
}

func toFacts(rows []db.GameFact) []analysis.Fact {
	out := make([]analysis.Fact, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		out = append(out, analysis.Fact{
			GameURL:             r.GameUrl,
			EndTime:             r.EndTime.UTC(),
			TimeClass:           r.TimeClass,
			Color:               analysis.Color(r.Color),
			Result:              analysis.Result(r.Result),
			OwnResultCode:       r.OwnResultCode,
			OppResultCode:       r.OppResultCode,
			OwnRating:           int32Ptr(r.OwnRating),
			OppRating:           int32Ptr(r.OppRating),
			Plies:               int(r.Plies),
			ECO:                 derefString(r.Eco),
			Opening:             derefString(r.Opening),
			Accuracy:            r.Accuracy,
			ClockAvailable:      r.ClockAvailable,
			TimeTrouble:         r.TimeTrouble,
			MinClockRatio:       r.MinClockRatio,
			Captures30:          int(r.Captures30),
			Checks30:            int(r.Checks30),
			CastledSide:         r.CastledSide,
			OpponentCastledSide: r.OpponentCastledSide,
			OppositeCastling:    r.OppositeCastling,
			MaxDeficit:          int(r.MaxDeficit),
			MaxAdvantage:        int(r.MaxAdvantage),
			EndgameReached:      r.EndgameReached,
			EndgameEntryBalance: int(r.EndgameEntryBalance),
			WonByMate:           r.WonByMate,
			Comeback:            r.Comeback,
			BlownWin:            r.BlownWin,
			TimeControl:         derefString(r.TimeControl),
			BalanceAt20:         int32Ptr(r.BalanceAt20),
			FeaturesVersion:     int(r.FeaturesVersion),
		})
	}
	return out
}

func intPtr32(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := safeInt32(*v)
	return &n
}

func int32Ptr(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}
