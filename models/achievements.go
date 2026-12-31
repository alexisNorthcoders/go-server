package models

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Achievement is something an Account earns once, by playing.
type Achievement struct {
	ID          string
	Name        string
	Description string
	// Goal is what progress has to reach.
	Goal     int
	progress func(*played) int
}

// played is what an Account's Rounds add up to so far.
type played struct {
	rounds, food, longest, streak, rankedWins int
	// beaten is the bots it has won a Round against.
	beaten map[string]bool
}

func (p *played) beat(botID string) int {
	if p.beaten[botID] {
		return 1
	}
	return 0
}

// botsToBeat has an achievement for each bot, and beat-all is for all of them.
var botsToBeat = []struct{ id, name, title string }{
	{"rookie", "the Rookie", "Rookie No More"},
	{"dummy", "Dummy", "No Dummy"},
	{"greedy-gus", "Greedy Gus", "Greed Doesn't Pay"},
	{"munch-max", "Munch Max", "Maxed Out"},
	{"gobble-goliath", "Gobble Goliath", "Giant Slayer"},
}

// Achievements is every achievement, in the order they are shown. An id is
// stored with whoever earned it, so it never changes. One added here is granted
// at the next start to the Accounts that have already earned it.
//
// The numbers come from 1,500 simulated rounds of the bots against the Rookie:
// half reach a length of 20, one in five reaches 40, and a round has about 25 food.
var Achievements = achievements()

func achievements() []Achievement {
	rounds := func(p *played) int { return p.rounds }
	list := []Achievement{
		{"first-round", "Out of the Egg", "Finish a round", 1, rounds},
		{"rounds-10", "Regular", "Play 10 rounds", 10, rounds},
		{"rounds-100", "Cave Dweller", "Play 100 rounds", 100, rounds},
	}
	for _, bot := range botsToBeat {
		list = append(list, Achievement{"beat-" + bot.id, bot.title, "Beat " + bot.name, 1, func(p *played) int { return p.beat(bot.id) }})
	}
	return append(list,
		Achievement{"beat-all", "Snake Charmer", "Beat every one of the bots", len(botsToBeat), func(p *played) int {
			n := 0
			for _, bot := range botsToBeat {
				n += p.beat(bot.id)
			}
			return n
		}},
		Achievement{"win-streak-3", "On a Roll", "Win 3 rounds in a row", 3, func(p *played) int { return p.streak }},
		Achievement{"long-40", "Long Enough", "Reach a length of 40", 40, func(p *played) int { return p.longest }},
		Achievement{"food-1000", "Hoarder", "Eat 1,000 coins in all", 1000, func(p *played) int { return p.food }},
		Achievement{"ranked-win", "Contender", "Win a Ranked match", 1, func(p *played) int { return p.rankedWins }},
	)
}

// AchievementState is an achievement as one Account has it.
type AchievementState struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Progress is never above Goal, and is Goal once earned.
	Progress int `json:"progress"`
	Goal     int `json:"goal"`
	// EarnedAt is when the Round that earned it ended, nil until then.
	EarnedAt *time.Time `json:"earnedAt,omitempty"`
}

func createAchievementsTable() error {
	_, err := DB.Exec(`CREATE TABLE IF NOT EXISTS account_achievements (
		user_id TEXT NOT NULL,
		achievement_id TEXT NOT NULL,
		earned_at DATETIME NOT NULL,
		PRIMARY KEY(user_id, achievement_id),
		FOREIGN KEY(user_id) REFERENCES users(id)
	);`)
	return err
}

// dbtx is the database, or a transaction on it.
type dbtx interface {
	Query(query string, args ...any) (*sql.Rows, error)
	Exec(query string, args ...any) (sql.Result, error)
}

// replay goes through an Account's Rounds in the order they were played. It
// returns what they add up to, and when each achievement they earn was reached.
//
// A Round with one player in it counts for nothing: anyone can win that. Leaving
// one alive is a loss, and nothing else about the Round counts.
func replay(q dbtx, userID string) (played, map[string]time.Time, error) {
	p := played{beaten: map[string]bool{}}
	reached := map[string]time.Time{}
	rows, err := q.Query(`
		SELECT r.kind, r.started_at, r.duration_ms, me.result, me.length, me.food, COALESCE(me.death, ''),
			COALESCE((SELECT GROUP_CONCAT(bot_id) FROM round_players WHERE round_id = r.id), '')
		FROM round_players me JOIN rounds r ON r.id = me.round_id
		WHERE me.user_id = ? AND (SELECT COUNT(*) FROM round_players WHERE round_id = r.id) > 1
		ORDER BY r.started_at, r.rowid`, userID)
	if err != nil {
		return p, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind RoundKind
		var startedAt time.Time
		var durationMs int64
		var result Outcome
		var length, food int
		var death, bots string
		if err := rows.Scan(&kind, &startedAt, &durationMs, &result, &length, &food, &death, &bots); err != nil {
			return p, nil, err
		}
		if result == OutcomeWin {
			p.streak++
			if kind == RoundRanked {
				p.rankedWins++
			}
			for _, bot := range strings.Split(bots, ",") {
				p.beaten[bot] = true
			}
		} else {
			p.streak = 0
		}
		if death != "left" {
			p.rounds++
			p.food += food
			p.longest = max(p.longest, length)
		}
		for _, a := range Achievements {
			if _, ok := reached[a.ID]; !ok && a.progress(&p) >= a.Goal {
				reached[a.ID] = startedAt.Add(time.Duration(durationMs) * time.Millisecond).UTC()
			}
		}
	}
	return p, reached, rows.Err()
}

// grantAchievements stores what an Account's Rounds have earned it. What it
// already has stays as it is, whatever its Rounds say now.
func grantAchievements(q dbtx, userID string) error {
	_, reached, err := replay(q, userID)
	if err != nil {
		return err
	}
	for id, at := range reached {
		if _, err := q.Exec("INSERT OR IGNORE INTO account_achievements (user_id, achievement_id, earned_at) VALUES (?, ?, ?)", userID, id, at); err != nil {
			return err
		}
	}
	return nil
}

// grantStoredAchievements grants every Account what its stored Rounds have
// earned: those from before achievements, or before one was added to the list.
func grantStoredAchievements() error {
	rows, err := DB.Query("SELECT DISTINCT user_id FROM round_players WHERE user_id IS NOT NULL")
	if err != nil {
		return err
	}
	defer rows.Close()
	var users []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		users = append(users, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range users {
		if err := grantAchievements(DB, id); err != nil {
			return err
		}
	}
	return nil
}

// GetAchievements lists every achievement as this Account has it. For anyone
// else, a Guest or nobody (""), none has any progress.
func GetAchievements(userID string) ([]AchievementState, error) {
	p, _, err := replay(DB, userID)
	if err != nil {
		return nil, err
	}
	list := make([]AchievementState, 0, len(Achievements))
	for _, a := range Achievements {
		state := AchievementState{ID: a.ID, Name: a.Name, Description: a.Description, Progress: min(a.progress(&p), a.Goal), Goal: a.Goal}
		var at time.Time
		err := DB.QueryRow("SELECT earned_at FROM account_achievements WHERE user_id = ? AND achievement_id = ?", userID, a.ID).Scan(&at)
		if err == nil {
			state.EarnedAt, state.Progress = &at, a.Goal
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		list = append(list, state)
	}
	return list, nil
}
