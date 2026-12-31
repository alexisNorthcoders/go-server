package models

import (
	"database/sql"
	"encoding/json"
)

// BugReport is what a player sent from the game's "Report a bug" form.
type BugReport struct {
	ID int64 `json:"id"`
	// ReportID is the client's own id for the report, empty when it sent none.
	ReportID string `json:"reportId,omitempty"`
	// AccountID and Username are empty when the reporter was not logged in.
	AccountID  string          `json:"accountId,omitempty"`
	Username   string          `json:"username,omitempty"`
	Text       string          `json:"text"`
	Version    string          `json:"version"`
	Platform   string          `json:"platform"`
	Context    json.RawMessage `json:"context"`
	Log        string          `json:"log"`
	ReceivedAt string          `json:"receivedAt"`
}

func createBugReportsTable() error {
	_, err := DB.Exec(`
	CREATE TABLE IF NOT EXISTS bug_reports (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		report_id TEXT UNIQUE,
		user_id TEXT,
		text TEXT NOT NULL,
		version TEXT NOT NULL,
		platform TEXT NOT NULL,
		context TEXT NOT NULL,
		log TEXT NOT NULL,
		received_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(user_id) REFERENCES users(id)
	);`)
	return err
}

func nullIfEmpty(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

// AddBugReport stores a report. One whose ReportID is already stored is
// ignored, and that is not an error.
func AddBugReport(r BugReport) error {
	_, err := DB.Exec(`
		INSERT INTO bug_reports (report_id, user_id, text, version, platform, context, log)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(report_id) DO NOTHING`,
		nullIfEmpty(r.ReportID), nullIfEmpty(r.AccountID), r.Text, r.Version, r.Platform, string(r.Context), r.Log,
	)
	return err
}

// GetBugReports returns the newest limit reports, newest first.
func GetBugReports(limit int) ([]BugReport, error) {
	rows, err := DB.Query(`
		SELECT b.id, COALESCE(b.report_id, ''), COALESCE(b.user_id, ''), COALESCE(u.username, ''),
			b.text, b.version, b.platform, b.context, b.log, b.received_at
		FROM bug_reports b LEFT JOIN users u ON u.id = b.user_id
		ORDER BY b.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reports := []BugReport{}
	for rows.Next() {
		var r BugReport
		var context string
		if err := rows.Scan(&r.ID, &r.ReportID, &r.AccountID, &r.Username,
			&r.Text, &r.Version, &r.Platform, &context, &r.Log, &r.ReceivedAt); err != nil {
			return nil, err
		}
		r.Context = json.RawMessage(context)
		reports = append(reports, r)
	}
	return reports, rows.Err()
}
