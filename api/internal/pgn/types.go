// Package pgn parses Chess.com PGN exports into compact, replayable facts.
// It is the only package that knows about chess-move validation; analysis
// consumes the neutral Replay/Move types defined here.
package pgn

import "time"

// Result is the outcome of a game from the scoreboard's perspective.
type Result string

// PGN scoreboard results.
const (
	ResultWhiteWin Result = "1-0"
	ResultBlackWin Result = "0-1"
	ResultDraw     Result = "1/2-1/2"
	ResultUnknown  Result = "*"
)

// Move is a single half-move with the annotations the analysis engine needs.
type Move struct {
	Ply      int
	SAN      string
	Clock    time.Duration
	HasClock bool
	Capture  bool
	Check    bool
	Mate     bool
	// Castle is "king", "queen" or "" when the move is not castling.
	Castle string
	// Piece is the moving piece in algebraic letters (K, Q, R, B, N, P).
	Piece string
}

// Replay is a parsed game with per-ply material snapshots. Material values use
// pawn 1, knight 3, bishop 3, rook 5, queen 9. Balances are white-positive.
type Replay struct {
	Tags             map[string]string
	Moves            []Move
	StartingMaterial int
	MaterialAfter    []int
	QueensOffAfter   []bool
	NonPawnAfter     []int
	Checkmate        bool
	Stalemate        bool
	Result           Result
	StartingPosition string
	MoveText         string
}

// PlyCount returns the number of half-moves successfully replayed.
func (r Replay) PlyCount() int { return len(r.Moves) }
