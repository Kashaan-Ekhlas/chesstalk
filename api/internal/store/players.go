package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/store/db"
)

// Player is a cached Chess.com identity record.
type Player struct {
	ID              int64
	Username        string
	PlayerID        *int64
	DisplayUsername string
	Profile         json.RawMessage
	AvatarURL       *string
	CountryCode     *string
	Title           *string
	Status          string
	JoinedAt        *time.Time
	FetchedAt       time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// PlayerInput is the upsert payload for a player.
type PlayerInput struct {
	Username        string
	PlayerID        *int64
	DisplayUsername string
	Profile         json.RawMessage
	AvatarURL       *string
	CountryCode     *string
	Title           *string
	Status          string
	JoinedAt        *time.Time
	FetchedAt       time.Time
}

// UpsertPlayer inserts or updates a player by lowercase username.
func (s *Store) UpsertPlayer(ctx context.Context, in PlayerInput) (Player, error) {
	profile := in.Profile
	if len(profile) == 0 {
		profile = json.RawMessage(`{}`)
	}
	p, err := s.q.UpsertPlayer(ctx, db.UpsertPlayerParams{
		Username:        in.Username,
		PlayerID:        in.PlayerID,
		DisplayUsername: in.DisplayUsername,
		Profile:         []byte(profile),
		AvatarUrl:       in.AvatarURL,
		CountryCode:     in.CountryCode,
		Title:           in.Title,
		Status:          in.Status,
		JoinedAt:        in.JoinedAt,
		FetchedAt:       in.FetchedAt,
	})
	if err != nil {
		return Player{}, fmt.Errorf("upsert player %q: %w", in.Username, err)
	}
	return toPlayer(p), nil
}

// GetPlayerByUsername returns a player by lowercase username.
func (s *Store) GetPlayerByUsername(ctx context.Context, username string) (Player, error) {
	p, err := s.q.GetPlayerByUsername(ctx, username)
	if err != nil {
		return Player{}, fmt.Errorf("get player %q: %w", username, mapErr(err))
	}
	return toPlayer(p), nil
}

// GetPlayerByID returns a player by database id.
func (s *Store) GetPlayerByID(ctx context.Context, id int64) (Player, error) {
	p, err := s.q.GetPlayerByID(ctx, id)
	if err != nil {
		return Player{}, fmt.Errorf("get player %d: %w", id, mapErr(err))
	}
	return toPlayer(p), nil
}

// SearchPlayers returns players whose username starts with prefix.
func (s *Store) SearchPlayers(ctx context.Context, prefix string, limit int) ([]Player, error) {
	rows, err := s.q.SearchPlayers(ctx, db.SearchPlayersParams{Prefix: &prefix, Lim: safeInt32(limit)})
	if err != nil {
		return nil, fmt.Errorf("search players: %w", err)
	}
	return toPlayers(rows), nil
}

// FeaturedPlayers returns recently updated players.
func (s *Store) FeaturedPlayers(ctx context.Context, limit int) ([]Player, error) {
	rows, err := s.q.FeaturedPlayers(ctx, safeInt32(limit))
	if err != nil {
		return nil, fmt.Errorf("featured players: %w", err)
	}
	return toPlayers(rows), nil
}

// DeletePlayerByUsername removes a player and, by cascade, their facts and
// analyses. Used by the purge command for data-removal requests.
func (s *Store) DeletePlayerByUsername(ctx context.Context, username string) (int64, error) {
	n, err := s.q.DeletePlayerByUsername(ctx, username)
	if err != nil {
		return 0, fmt.Errorf("delete player %q: %w", username, err)
	}
	return n, nil
}

func toPlayer(p db.Player) Player {
	return Player{
		ID: p.ID, Username: p.Username, PlayerID: p.PlayerID,
		DisplayUsername: p.DisplayUsername, Profile: json.RawMessage(p.Profile),
		AvatarURL: p.AvatarUrl, CountryCode: p.CountryCode, Title: p.Title,
		Status: p.Status, JoinedAt: p.JoinedAt, FetchedAt: p.FetchedAt,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func toPlayers(rows []db.Player) []Player {
	out := make([]Player, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPlayer(row))
	}
	return out
}
