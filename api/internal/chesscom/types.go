package chesscom

import "encoding/json"

// Player is the documented /player/{username} response. Unknown fields are
// ignored because the Public API gains fields without notice.
type Player struct {
	PlayerID   int64           `json:"player_id"`
	ID         string          `json:"@id"`
	URL        string          `json:"url"`
	Username   string          `json:"username"`
	Name       string          `json:"name"`
	Title      string          `json:"title"`
	Avatar     string          `json:"avatar"`
	Country    string          `json:"country"`
	Location   string          `json:"location"`
	Joined     int64           `json:"joined"`
	LastOnline int64           `json:"last_online"`
	Status     string          `json:"status"`
	Followers  int             `json:"followers"`
	IsStreamer bool            `json:"is_streamer"`
	Verified   bool            `json:"verified"`
	League     json.RawMessage `json:"league"`
	Fide       int             `json:"fide"`
	TwitchURL  string          `json:"twitch_url"`
}

// CountryCode extracts the ISO code from the country URL's last path segment.
// It returns an empty string when no country is set.
func (p Player) CountryCode() string {
	return lastPathSegment(p.Country)
}

// Rating is a dated rating sample.
type Rating struct {
	Rating int   `json:"rating"`
	Date   int64 `json:"date"`
	RD     int   `json:"rd"`
}

// Record is a win/loss/draw tally.
type Record struct {
	Win  int `json:"win"`
	Loss int `json:"loss"`
	Draw int `json:"draw"`
}

// TimeClassStats is one chess_* block in /stats.
type TimeClassStats struct {
	Last   *Rating `json:"last"`
	Best   *Rating `json:"best"`
	Record Record  `json:"record"`
}

// Stats is the documented /player/{username}/stats response.
type Stats struct {
	ChessDaily     *TimeClassStats `json:"chess_daily"`
	ChessRapid     *TimeClassStats `json:"chess_rapid"`
	ChessBlitz     *TimeClassStats `json:"chess_blitz"`
	ChessBullet    *TimeClassStats `json:"chess_bullet"`
	Chess960Daily  *TimeClassStats `json:"chess960_daily"`
	Chess960Rapid  *TimeClassStats `json:"chess960_rapid"`
	Chess960Blitz  *TimeClassStats `json:"chess960_blitz"`
	Chess960Bullet *TimeClassStats `json:"chess960_bullet"`
	FIDE           int             `json:"fide"`
	Tactics        *Tactics        `json:"tactics"`
	PuzzleRush     *PuzzleRush     `json:"puzzle_rush"`
}

// Tactics is the optional tactics stats block.
type Tactics struct {
	Highest *Rating `json:"highest"`
	Lowest  *Rating `json:"lowest"`
}

// PuzzleRush is the optional puzzle rush block.
type PuzzleRush struct {
	Best *PuzzleRushBest `json:"best"`
}

// PuzzleRushBest is a puzzle rush score.
type PuzzleRushBest struct {
	TotalAttempts int `json:"total_attempts"`
	Score         int `json:"score"`
}

// ByTimeClass returns the stats block for a primary time class.
func (s Stats) ByTimeClass(class string) *TimeClassStats {
	switch class {
	case "bullet":
		return s.ChessBullet
	case "blitz":
		return s.ChessBlitz
	case "rapid":
		return s.ChessRapid
	case "daily":
		return s.ChessDaily
	default:
		return nil
	}
}

// Archives is the documented /games/archives response.
type Archives struct {
	Archives []string `json:"archives"`
}

// MonthGames is the documented /games/{YYYY}/{MM} response.
type MonthGames struct {
	Games []Game `json:"games"`
}

// Side is one player's result in a game.
type Side struct {
	Rating   int    `json:"rating"`
	Result   string `json:"result"`
	ID       int64  `json:"id"`
	Username string `json:"username"`
	UUID     string `json:"uuid"`
}

// Accuracies is optional per-side accuracy data.
type Accuracies struct {
	White float64 `json:"white"`
	Black float64 `json:"black"`
}

// Game is one game in a monthly archive. PGN is kept only long enough to
// extract facts and is never persisted.
type Game struct {
	URL          string          `json:"url"`
	PGN          string          `json:"pgn"`
	TimeControl  string          `json:"time_control"`
	EndTime      int64           `json:"end_time"`
	StartTime    int64           `json:"start_time"`
	Rated        *bool           `json:"rated"`
	TCN          string          `json:"tcn"`
	UUID         string          `json:"uuid"`
	InitialSetup string          `json:"initial_setup"`
	FEN          string          `json:"fen"`
	TimeClass    string          `json:"time_class"`
	Rules        string          `json:"rules"`
	ECO          string          `json:"eco"`
	White        Side            `json:"white"`
	Black        Side            `json:"black"`
	Accuracies   *Accuracies     `json:"accuracies"`
	Tournament   string          `json:"tournament"`
	Match        string          `json:"match"`
	League       json.RawMessage `json:"league"`
}

// TitledPlayers is the /titled/{title} response.
type TitledPlayers struct {
	Players []string `json:"players"`
}

// CountryPlayers is the /country/{iso}/players response.
type CountryPlayers struct {
	Players []string `json:"players"`
}

func lastPathSegment(raw string) string {
	if raw == "" {
		return ""
	}
	for i := len(raw) - 1; i >= 0; i-- {
		if raw[i] == '/' {
			return raw[i+1:]
		}
	}
	return raw
}
