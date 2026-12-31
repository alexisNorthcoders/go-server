package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go-server/models"
	"go-server/utils"
)

const (
	maxBugTextChars    = 2000
	maxBugLabelChars   = 100
	maxBugContextBytes = 4 << 10
	maxBugLogBytes     = 64 << 10
	// Room for a full log and text once JSON has escaped their quotes and newlines.
	maxBugBodyBytes = 256 << 10

	defaultBugReports = 50
	maxBugReports     = 200
)

var bugReportLimiter = utils.NewRateLimiter(10, time.Hour)

var bugReportID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

type bugReportRequest struct {
	ReportID string          `json:"reportId"`
	Text     string          `json:"text"`
	Version  string          `json:"version"`
	Platform string          `json:"platform"`
	Context  json.RawMessage `json:"context"`
	Log      string          `json:"log"`
}

// validate trims the text and compacts the context, and returns a message
// naming the first rule that failed.
func (req *bugReportRequest) validate() string {
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		return "Text is required"
	}
	if utf8.RuneCountInString(req.Text) > maxBugTextChars {
		return "Text must be at most 2000 characters"
	}
	if utf8.RuneCountInString(req.Version) > maxBugLabelChars || utf8.RuneCountInString(req.Platform) > maxBugLabelChars {
		return "Version and platform must be at most 100 characters"
	}
	if req.ReportID != "" && !bugReportID.MatchString(req.ReportID) {
		return "Invalid reportId"
	}
	if len(req.Log) > maxBugLogBytes {
		return "Log must be at most 64 KB"
	}
	if len(req.Context) == 0 || string(req.Context) == "null" {
		req.Context = json.RawMessage("{}")
	}
	var compact bytes.Buffer
	if json.Compact(&compact, req.Context) != nil || compact.Bytes()[0] != '{' {
		return "Context must be an object"
	}
	if compact.Len() > maxBugContextBytes {
		return "Context must be at most 4 KB"
	}
	req.Context = compact.Bytes()
	return ""
}

// reporterAccount is the Account behind the request's token. It is empty for
// a Guest, and for a missing or expired token: neither refuses a report.
func reporterAccount(r *http.Request) string {
	userID, err := utils.GetUserIDFromToken(r)
	if err != nil {
		return ""
	}
	isAccount, err := models.IsAccount(userID)
	if err != nil {
		log.Printf("IsAccount failed: %v", err)
	}
	if !isAccount {
		return ""
	}
	return userID
}

// PostBugReportHandler stores a report from the game. Anyone may send one.
func PostBugReportHandler(w http.ResponseWriter, r *http.Request) {
	if rejectIfRateLimited(w, r, bugReportLimiter) {
		return
	}

	var req bugReportRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBugBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Report is too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if problem := req.validate(); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}

	err := models.AddBugReport(models.BugReport{
		ReportID: req.ReportID, AccountID: reporterAccount(r), Text: req.Text,
		Version: req.Version, Platform: req.Platform, Context: req.Context, Log: req.Log,
	})
	if err != nil {
		log.Printf("AddBugReport failed: %v", err)
		http.Error(w, "Failed to store the report", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"message": "Report received"})
}

// BugReportsHandler lists the newest reports, ?limit= of them.
func BugReportsHandler(w http.ResponseWriter, r *http.Request) {
	limit := defaultBugReports
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxBugReports {
			http.Error(w, "Invalid limit: must be 1 to 200", http.StatusBadRequest)
			return
		}
		limit = n
	}
	reports, err := models.GetBugReports(limit)
	if err != nil {
		log.Printf("GetBugReports failed: %v", err)
		http.Error(w, "Failed to get bug reports", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, reports)
}
