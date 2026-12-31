package models

import "time"

// RoundKind says how a round's players came together.
type RoundKind string

const (
	RoundPublic RoundKind = "public"
	RoundBot    RoundKind = "bot"
	RoundRanked RoundKind = "ranked"
	// RoundCampaign is a campaign game, which may have one player in it.
	RoundCampaign RoundKind = "campaign"
)

// ParseRoundKind returns the RoundKind named by s, and false if s is not known.
func ParseRoundKind(s string) (RoundKind, bool) {
	switch k := RoundKind(s); k {
	case RoundPublic, RoundBot, RoundRanked, RoundCampaign:
		return k, true
	}
	return "", false
}

// RoundPlayer is one snake of a round. It is an Account's or a bot's, or a
// Guest's when it has neither id.
type RoundPlayer struct {
	AccountID string
	BotID     string
	// Result is from this player's side.
	Result Outcome
	Place  int
	Score  int
	Length int
	Food   int
	// Death is how the snake died, empty when it was alive at the end.
	Death string
}

// Round is one finished round, as the game server saw it.
type Round struct {
	ID         string
	StartedAt  time.Time
	Mode       Mode
	Speed      int
	Kind       RoundKind
	DurationMs int64
	// Game and Stars are a campaign Round's: which game it was, and the stars won.
	Game    string
	Stars   int
	Players []RoundPlayer
}

func createRoundsTables() error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS rounds (
			id TEXT PRIMARY KEY,
			started_at DATETIME NOT NULL,
			mode TEXT NOT NULL,
			speed INTEGER NOT NULL,
			kind TEXT NOT NULL,
			duration_ms INTEGER NOT NULL,
			recorded_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS round_players (
			round_id TEXT NOT NULL,
			seat INTEGER NOT NULL,
			user_id TEXT,
			bot_id TEXT,
			result TEXT NOT NULL,
			place INTEGER NOT NULL,
			score INTEGER NOT NULL,
			length INTEGER NOT NULL,
			food INTEGER NOT NULL,
			death TEXT,
			PRIMARY KEY(round_id, seat),
			FOREIGN KEY(round_id) REFERENCES rounds(id),
			FOREIGN KEY(user_id) REFERENCES users(id)
		);`,
		`CREATE INDEX IF NOT EXISTS round_players_user ON round_players(user_id);`,
	} {
		if _, err := DB.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// AddRound stores a round with its players, and grants its Accounts the
// achievements it earns them, and a campaign round's stars. A round whose ID is already stored
// is ignored, and that is not an error. It returns ErrUnknownAccount, storing
// nothing, when a player's AccountID is no Account.
func AddRound(r Round) error {
	for _, p := range r.Players {
		if p.AccountID == "" {
			continue
		}
		ok, err := IsAccount(p.AccountID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrUnknownAccount
		}
	}

	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.Exec(
		"INSERT OR IGNORE INTO rounds (id, started_at, mode, speed, kind, duration_ms) VALUES (?, ?, ?, ?, ?, ?)",
		r.ID, r.StartedAt.UTC(), r.Mode, r.Speed, r.Kind, r.DurationMs,
	)
	if err != nil {
		return err
	}
	added, err := res.RowsAffected()
	if err != nil || added == 0 {
		return err
	}
	for seat, p := range r.Players {
		_, err := tx.Exec(`
			INSERT INTO round_players (round_id, seat, user_id, bot_id, result, place, score, length, food, death)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, seat, nullIfEmpty(p.AccountID), nullIfEmpty(p.BotID), p.Result, p.Place, p.Score, p.Length, p.Food, nullIfEmpty(p.Death),
		)
		if err != nil {
			return err
		}
	}
	if r.Kind == RoundCampaign {
		if _, err := tx.Exec("INSERT INTO campaign_rounds (round_id, game_id, stars) VALUES (?, ?, ?)", r.ID, r.Game, r.Stars); err != nil {
			return err
		}
	}
	for _, p := range r.Players {
		if p.AccountID != "" {
			if err := addStars(tx, p.AccountID, r.Game, r.Stars, false); err != nil {
				return err
			}
			if err := grantAchievements(tx, p.AccountID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Tally counts rounds from the Account's side.
type Tally struct {
	Played int `json:"played"`
	Won    int `json:"won"`
	Lost   int `json:"lost"`
	Drawn  int `json:"drawn"`
}

// AccountRecord is what an Account has played, in every mode and kind of round,
// except campaign games played alone: there was nobody to win against.
type AccountRecord struct {
	Tally
	BestScore    int `json:"bestScore"`
	LongestSnake int `json:"longestSnake"`
	// Bots is the rounds with each bot in them, by bot id. A round with the same bot in it twice counts once.
	Bots map[string]Tally `json:"bots"`
}

const tallyColumns = `COUNT(*),
	COALESCE(SUM(me.result = 'win'), 0),
	COALESCE(SUM(me.result = 'loss'), 0),
	COALESCE(SUM(me.result = 'draw'), 0)`

// GetAccountRecord totals an Account's rounds. Bots it never met are absent.
func GetAccountRecord(userID string) (AccountRecord, error) {
	ok, err := IsAccount(userID)
	if err != nil {
		return AccountRecord{}, err
	}
	if !ok {
		return AccountRecord{}, ErrUnknownAccount
	}

	rec := AccountRecord{Bots: map[string]Tally{}}
	// A snake can starve on a score below 0, which is nobody's best.
	err = DB.QueryRow(`SELECT `+tallyColumns+`,
		MAX(0, COALESCE(MAX(me.score), 0)), COALESCE(MAX(me.length), 0)
		FROM round_players me JOIN rounds r ON r.id = me.round_id
		WHERE me.user_id = ? AND NOT (r.kind = 'campaign' AND
			(SELECT COUNT(*) FROM round_players WHERE round_id = r.id) = 1)`, userID).
		Scan(&rec.Played, &rec.Won, &rec.Lost, &rec.Drawn, &rec.BestScore, &rec.LongestSnake)
	if err != nil {
		return AccountRecord{}, err
	}

	rows, err := DB.Query(`SELECT bot.bot_id, `+tallyColumns+`
		FROM round_players me
		JOIN round_players bot ON bot.round_id = me.round_id AND bot.bot_id IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM round_players twin WHERE twin.round_id = bot.round_id AND twin.bot_id = bot.bot_id AND twin.seat < bot.seat)
		WHERE me.user_id = ? GROUP BY bot.bot_id`, userID)
	if err != nil {
		return AccountRecord{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var t Tally
		if err := rows.Scan(&id, &t.Played, &t.Won, &t.Lost, &t.Drawn); err != nil {
			return AccountRecord{}, err
		}
		rec.Bots[id] = t
	}
	return rec, rows.Err()
}
