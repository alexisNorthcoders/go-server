package models

import (
	"slices"
	"strings"
)

// MaxStars is how many stars a campaign game has.
const MaxStars = 3

// openingMap is the campaign's first map, the only one a Guest may play, and so
// the only one whose stars can be claimed.
var openingMap = []string{"doormat-1", "doormat-2", "doormat-3", "doormat-4", "doormat-5", "doormat-6"}

// OnOpeningMap reports whether game is one of the first map's.
func OnOpeningMap(game string) bool { return slices.Contains(openingMap, game) }

// ValidGameID reports whether s is a short slug. go-server does not know the
// campaign's games, so this is the only check made on a reported one.
func ValidGameID(s string) bool { return ValidBotID(s) }

// createCampaignTables makes one row per star an Account has. The first way a
// star was got is the one that stays: a star that was claimed stays claimed when
// it's won later, and the other way round, so that whatever pays for stars pays
// for each of them at most once, and never for a claimed one.
func createCampaignTables() error {
	for _, stmt := range []string{
		// Which game a campaign Round was, and what came of it.
		`CREATE TABLE IF NOT EXISTS campaign_rounds (
			round_id TEXT PRIMARY KEY,
			game_id TEXT NOT NULL,
			stars INTEGER NOT NULL,
			FOREIGN KEY(round_id) REFERENCES rounds(id)
		);`,
		`CREATE TABLE IF NOT EXISTS campaign_stars (
			user_id TEXT NOT NULL,
			game_id TEXT NOT NULL,
			star INTEGER NOT NULL,
			claimed BOOLEAN NOT NULL,
			got_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(user_id, game_id, star),
			FOREIGN KEY(user_id) REFERENCES users(id)
		);`,
	} {
		if _, err := DB.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// addStars gives an Account a game's first stars, leaving those it has alone.
func addStars(q dbtx, userID, game string, stars int, claimed bool) error {
	for star := 1; star <= stars; star++ {
		if _, err := q.Exec("INSERT OR IGNORE INTO campaign_stars (user_id, game_id, star, claimed) VALUES (?, ?, ?, ?)",
			userID, game, star, claimed); err != nil {
			return err
		}
	}
	return nil
}

// ClaimStars gives an Account the stars its player won as a Guest, by game id.
func ClaimStars(userID string, stars map[string]int) error {
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for game, n := range stars {
		if err := addStars(tx, userID, game, n, true); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GameProgress is the best an Account has done in one campaign game.
type GameProgress struct {
	Game  string `json:"game"`
	Stars int    `json:"stars"`
	// Claimed is how many of the stars were claimed rather than won.
	Claimed int `json:"claimed"`
}

// GetCampaignProgress lists the games an Account has stars in, by id. It returns
// ErrUnknownAccount for anyone else.
func GetCampaignProgress(userID string) ([]GameProgress, error) {
	ok, err := IsAccount(userID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrUnknownAccount
	}
	rows, err := DB.Query("SELECT game_id, COUNT(*), SUM(claimed) FROM campaign_stars WHERE user_id = ? GROUP BY game_id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []GameProgress{}
	for rows.Next() {
		var p GameProgress
		if err := rows.Scan(&p.Game, &p.Stars, &p.Claimed); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b GameProgress) int { return strings.Compare(a.Game, b.Game) })
	return list, rows.Err()
}
