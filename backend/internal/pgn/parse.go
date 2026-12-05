package pgn

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	chess "github.com/corentings/chess/v2"
)

// Piece values used for material tracking: pawn 1, knight 3, bishop 3,
// rook 5, queen 9. Kings are not counted.
var pieceValue = map[chess.PieceType]int{
	chess.Pawn:   1,
	chess.Knight: 3,
	chess.Bishop: 3,
	chess.Rook:   5,
	chess.Queen:  9,
}

var pieceLetter = map[chess.PieceType]string{
	chess.Pawn:   "P",
	chess.Knight: "N",
	chess.Bishop: "B",
	chess.Rook:   "R",
	chess.Queen:  "Q",
	chess.King:   "K",
}

// ErrEmptyGame is returned when a PGN contains no replayable moves.
var ErrEmptyGame = errors.New("pgn contains no moves")

// Parse replays one PGN game and records the annotations the engine needs.
// Clock comments are optional; missing clocks are normal and never an error.
func Parse(text string) (replay Replay, err error) {
	// The upstream scanner panics on a few malformed inputs, so untrusted PGN
	// text must never escape Parse as a panic.
	defer func() {
		if r := recover(); r != nil {
			replay = Replay{}
			err = fmt.Errorf("parse pgn: malformed input: %v", r)
		}
	}()
	text = strings.TrimLeft(text, "\ufeff \t\r\n")
	if strings.TrimSpace(text) == "" {
		return Replay{}, ErrEmptyGame
	}
	option, err := chess.PGN(strings.NewReader(text))
	if err != nil {
		return Replay{}, fmt.Errorf("parse pgn: %w", err)
	}

	tags := headerTags(text)
	options := make([]func(*chess.Game), 0, 2)
	if fen := tags["FEN"]; fen != "" {
		fenOption, fenErr := chess.FEN(fen)
		if fenErr != nil {
			return Replay{}, fmt.Errorf("parse FEN %q: %w", fen, fenErr)
		}
		options = append(options, fenOption)
	}
	options = append(options, option)
	game := chess.NewGame(options...)

	positions := game.Positions()
	moves := game.Moves()
	if len(moves) == 0 {
		return Replay{}, ErrEmptyGame
	}
	if len(positions) != len(moves)+1 {
		return Replay{}, fmt.Errorf("pgn replay produced %d positions for %d moves", len(positions), len(moves))
	}

	replay = Replay{
		Tags:             tags,
		Moves:            make([]Move, 0, len(moves)),
		MaterialAfter:    make([]int, 0, len(moves)),
		QueensOffAfter:   make([]bool, 0, len(moves)),
		NonPawnAfter:     make([]int, 0, len(moves)),
		Result:           parseResult(tags["Result"]),
		StartingPosition: positions[0].String(),
		StartingMaterial: materialBalance(positions[0].Board()),
		MoveText:         strings.TrimSpace(text),
	}

	for i, mv := range moves {
		before := positions[i]
		after := positions[i+1]

		clock, hasClock := clockForMove(mv)
		castle := ""
		piece := before.Board().Piece(mv.S1())
		pieceType := piece.Type()
		fileDelta := int(mv.S2().File()) - int(mv.S1().File())
		if pieceType == chess.King && (fileDelta == 2 || fileDelta == -2) {
			if fileDelta > 0 {
				castle = "king"
			} else {
				castle = "queen"
			}
		}

		move := Move{
			Ply:      i + 1,
			SAN:      chess.AlgebraicNotation{}.Encode(before, mv),
			Clock:    clock,
			HasClock: hasClock,
			Capture:  isCapture(before, mv, pieceType),
			Check:    kingAttacked(after.Board(), after.Turn(), after.Turn().Other()),
			Mate:     after.Status() == chess.Checkmate,
			Castle:   castle,
			Piece:    pieceLetter[pieceType],
		}
		replay.Moves = append(replay.Moves, move)
		replay.MaterialAfter = append(replay.MaterialAfter, materialBalance(after.Board()))
		replay.QueensOffAfter = append(replay.QueensOffAfter, queensOff(after.Board()))
		replay.NonPawnAfter = append(replay.NonPawnAfter, nonPawnMaterial(after.Board()))
	}

	final := positions[len(positions)-1]
	replay.Checkmate = final.Status() == chess.Checkmate
	replay.Stalemate = final.Status() == chess.Stalemate
	return replay, nil
}

// ParseClock parses a PGN clock command such as 0:05:00, 1:02:03.4 or 0:03.
func ParseClock(value string) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	parts := strings.Split(value, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	seconds, err := strconv.ParseFloat(parts[len(parts)-1], 64)
	if err != nil || seconds < 0 {
		return 0, false
	}
	minutes, err := strconv.Atoi(parts[len(parts)-2])
	if err != nil || minutes < 0 {
		return 0, false
	}
	hours := 0
	if len(parts) == 3 {
		hours, err = strconv.Atoi(parts[0])
		if err != nil || hours < 0 {
			return 0, false
		}
	}
	d := time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute + time.Duration(seconds*float64(time.Second))
	return d, true
}

func clockForMove(mv *chess.Move) (time.Duration, bool) {
	if mv == nil {
		return 0, false
	}
	value, ok := mv.GetCommand("clk")
	if !ok {
		return 0, false
	}
	return ParseClock(value)
}

func isCapture(before *chess.Position, mv *chess.Move, pieceType chess.PieceType) bool {
	if before.Board().Piece(mv.S2()) != chess.NoPiece {
		return true
	}
	// En passant: a pawn moves diagonally onto an empty square.
	return pieceType == chess.Pawn && mv.S1().File() != mv.S2().File()
}

// kingAttacked reports whether the king of colour is attacked by any piece of
// attacker. It is used for per-move check detection.
func kingAttacked(board *chess.Board, colour, attacker chess.Color) bool {
	squares := board.SquareMap()
	kingSquare := chess.NoSquare
	for sq, piece := range squares {
		if piece != chess.NoPiece && piece.Type() == chess.King && piece.Color() == colour {
			kingSquare = sq
			break
		}
	}
	if kingSquare == chess.NoSquare {
		return false
	}
	for sq, piece := range squares {
		if piece == chess.NoPiece || piece.Color() != attacker {
			continue
		}
		if attacksSquare(squares, sq, piece.Type(), attacker, kingSquare) {
			return true
		}
	}
	return false
}

type offset struct{ file, rank int }

var (
	knightOffsets = []offset{{1, 2}, {2, 1}, {2, -1}, {1, -2}, {-1, -2}, {-2, -1}, {-2, 1}, {-1, 2}}
	kingOffsets   = []offset{{1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}, {0, -1}, {1, -1}}
)

func attacksSquare(squares map[chess.Square]chess.Piece, from chess.Square, pieceType chess.PieceType, colour chess.Color, target chess.Square) bool {
	ff, fr := int(from.File()), int(from.Rank())
	tf, tr := int(target.File()), int(target.Rank())
	df, dr := tf-ff, tr-fr
	switch pieceType {
	case chess.Pawn:
		dir := 1
		if colour == chess.Black {
			dir = -1
		}
		return dr == dir && (df == 1 || df == -1)
	case chess.Knight:
		for _, o := range knightOffsets {
			if o.file == df && o.rank == dr {
				return true
			}
		}
		return false
	case chess.King:
		for _, o := range kingOffsets {
			if o.file == df && o.rank == dr {
				return true
			}
		}
		return false
	case chess.Bishop:
		if abs(df) != abs(dr) || df == 0 {
			return false
		}
		return rayClear(squares, ff, fr, sign(df), sign(dr), tf, tr)
	case chess.Rook:
		if (df != 0 && dr != 0) || (df == 0 && dr == 0) {
			return false
		}
		return rayClear(squares, ff, fr, sign(df), sign(dr), tf, tr)
	case chess.Queen:
		diagonal := abs(df) == abs(dr) && df != 0
		straight := (df == 0) != (dr == 0)
		if !diagonal && !straight {
			return false
		}
		return rayClear(squares, ff, fr, sign(df), sign(dr), tf, tr)
	default:
		return false
	}
}

func rayClear(squares map[chess.Square]chess.Piece, file, rank, df, dr, targetFile, targetRank int) bool {
	for file, rank = file+df, rank+dr; file >= 0 && file < 8 && rank >= 0 && rank < 8; file, rank = file+df, rank+dr {
		if file == targetFile && rank == targetRank {
			return true
		}
		sq := chess.NewSquare(chess.File(file), chess.Rank(rank))
		if squares[sq] != chess.NoPiece {
			return false
		}
	}
	return false
}

func materialBalance(board *chess.Board) int {
	white, black := 0, 0
	for _, piece := range board.SquareMap() {
		if piece == chess.NoPiece {
			continue
		}
		value := pieceValue[piece.Type()]
		if piece.Color() == chess.White {
			white += value
		} else if piece.Color() == chess.Black {
			black += value
		}
	}
	return white - black
}

func nonPawnMaterial(board *chess.Board) int {
	total := 0
	for _, piece := range board.SquareMap() {
		if piece == chess.NoPiece || piece.Type() == chess.Pawn || piece.Type() == chess.King {
			continue
		}
		total += pieceValue[piece.Type()]
	}
	return total
}

func queensOff(board *chess.Board) bool {
	for _, piece := range board.SquareMap() {
		if piece != chess.NoPiece && piece.Type() == chess.Queen {
			return false
		}
	}
	return true
}

func headerTags(text string) map[string]string {
	tags := make(map[string]string)
	lines := strings.Split(text, "\n")
	started := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !started {
			if line == "" {
				continue // tolerate blank lines before the header section
			}
			started = true
		} else if line == "" {
			break // header section ended
		}
		if !strings.HasPrefix(line, "[") || !strings.HasSuffix(line, "]") {
			continue
		}
		inner := strings.TrimSpace(line[1 : len(line)-1])
		key, rest, ok := strings.Cut(inner, " ")
		if !ok {
			continue
		}
		value := strings.TrimSpace(rest)
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		tags[key] = value
	}
	return tags
}

func parseResult(raw string) Result {
	switch raw {
	case "1-0":
		return ResultWhiteWin
	case "0-1":
		return ResultBlackWin
	case "1/2-1/2":
		return ResultDraw
	default:
		return ResultUnknown
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func sign(v int) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}
