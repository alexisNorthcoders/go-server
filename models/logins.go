package models

import "time"

func createEndedLoginsTable() error {
	_, err := DB.Exec(`CREATE TABLE IF NOT EXISTS ended_logins (
		login_id TEXT PRIMARY KEY,
		ended_at INTEGER NOT NULL
	);`)
	return err
}

// EndLogin remembers that a log-in was logged out of, so that its tokens can't
// be swapped for new ones. It forgets those that ended more than keep ago, which
// are too old for that anyway.
func EndLogin(loginID string, keep time.Duration) error {
	now := time.Now()
	if _, err := DB.Exec("DELETE FROM ended_logins WHERE ended_at < ?", now.Add(-keep).Unix()); err != nil {
		return err
	}
	_, err := DB.Exec("INSERT OR IGNORE INTO ended_logins (login_id, ended_at) VALUES (?, ?)", loginID, now.Unix())
	return err
}

// LoginEnded reports whether a log-in was logged out of.
func LoginEnded(loginID string) (bool, error) {
	var ended bool
	err := DB.QueryRow("SELECT EXISTS(SELECT 1 FROM ended_logins WHERE login_id = ?)", loginID).Scan(&ended)
	return ended, err
}
