package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"go-server/models"
	"go-server/utils"
)

func bugReportBody(over map[string]any) map[string]any {
	body := map[string]any{"text": "The snake froze"}
	for k, v := range over {
		if v == nil {
			delete(body, k)
		} else {
			body[k] = v
		}
	}
	return body
}

func postBugReport(body map[string]any, token string) *httptest.ResponseRecorder {
	r := postJSON("/bug-reports", body, token)
	r.RemoteAddr = freshIP()
	w := httptest.NewRecorder()
	PostBugReportHandler(w, r)
	return w
}

func listBugReports(t *testing.T, query string) []models.BugReport {
	t.Helper()
	w := httptest.NewRecorder()
	BugReportsHandler(w, httptest.NewRequest("GET", "/bug-reports"+query, nil))
	assert.Equal(t, http.StatusOK, w.Code)
	var reports []models.BugReport
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &reports))
	return reports
}

func TestBugReportFromNobodyIsStoredWithEverything(t *testing.T) {
	freshDB(t)
	assert.Empty(t, listBugReports(t, ""))

	w := postBugReport(map[string]any{
		"reportId": "8c1e-1", "text": "  It froze\nafter eating  ", "version": "70a881e", "platform": "Linux",
		"context": map[string]any{"screen": "result", "fps": 61}, "log": "line 1\nline \"2\"",
	}, "")
	assert.Equal(t, http.StatusCreated, w.Code)

	reports := listBugReports(t, "")
	assert.Len(t, reports, 1)
	got := reports[0]
	assert.Equal(t, "It froze\nafter eating", got.Text)
	assert.Equal(t, "8c1e-1", got.ReportID)
	assert.Equal(t, "70a881e", got.Version)
	assert.Equal(t, "Linux", got.Platform)
	assert.JSONEq(t, `{"screen":"result","fps":61}`, string(got.Context))
	assert.Equal(t, "line 1\nline \"2\"", got.Log)
	assert.NotEmpty(t, got.ReceivedAt)
	assert.Empty(t, got.AccountID)
	assert.Empty(t, got.Username)
}

func TestBugReportNeedsOnlyText(t *testing.T) {
	freshDB(t)
	assert.Equal(t, http.StatusCreated, postBugReport(bugReportBody(nil), "").Code)
	assert.Equal(t, http.StatusCreated, postBugReport(bugReportBody(map[string]any{"context": json.RawMessage("null")}), "").Code)
	for _, report := range listBugReports(t, "") {
		assert.JSONEq(t, `{}`, string(report.Context))
	}
}

func TestBugReportStoresTheAccountOnlyForAnAccountsToken(t *testing.T) {
	freshDB(t)
	assert.Equal(t, http.StatusOK, register("grizzle", "password123").Code)
	user, err := models.FindByUsername("grizzle")
	assert.NoError(t, err)
	account, _ := utils.GenerateToken("grizzle", user.ID)
	guest, _ := utils.GenerateToken("anonymous", "some-guest-id")

	for _, token := range []string{account, guest, "expired-or-nonsense"} {
		assert.Equal(t, http.StatusCreated, postBugReport(bugReportBody(nil), token).Code)
	}
	reports := listBugReports(t, "")
	assert.Len(t, reports, 3)
	assert.Empty(t, reports[0].AccountID)
	assert.Empty(t, reports[1].AccountID)
	assert.Equal(t, user.ID, reports[2].AccountID)
	assert.Equal(t, "grizzle", reports[2].Username)
}

func TestBugReportSentAgainIsStoredOnce(t *testing.T) {
	freshDB(t)
	again := bugReportBody(map[string]any{"reportId": "same"})
	assert.Equal(t, http.StatusCreated, postBugReport(again, "").Code)
	assert.Equal(t, http.StatusCreated, postBugReport(again, "").Code)
	assert.Len(t, listBugReports(t, ""), 1)

	// Without an id each one counts.
	postBugReport(bugReportBody(nil), "")
	postBugReport(bugReportBody(nil), "")
	assert.Len(t, listBugReports(t, ""), 3)
}

func TestBugReportLimits(t *testing.T) {
	freshDB(t)
	for name, over := range map[string]map[string]any{
		"longest text, in characters": {"text": strings.Repeat("é", 2000)},
		"longest log":                 {"log": strings.Repeat("\n", 64<<10)},
	} {
		assert.Equal(t, http.StatusCreated, postBugReport(bugReportBody(over), "").Code, name)
	}
	stored := len(listBugReports(t, ""))

	for name, over := range map[string]map[string]any{
		"no text":           {"text": nil},
		"blank text":        {"text": " \n "},
		"text too long":     {"text": strings.Repeat("a", 2001)},
		"text not a string": {"text": 5},
		"version too long":  {"version": strings.Repeat("a", 101)},
		"platform too long": {"platform": strings.Repeat("a", 101)},
		"context a list":    {"context": []int{1}},
		"context a string":  {"context": "screen"},
		"context too big":   {"context": map[string]string{"a": strings.Repeat("a", 4<<10)}},
		"log too long":      {"log": strings.Repeat("a", 64<<10+1)},
		"bad reportId":      {"reportId": "a b"},
	} {
		assert.Equal(t, http.StatusBadRequest, postBugReport(bugReportBody(over), "").Code, name)
	}
	huge := bugReportBody(map[string]any{"log": strings.Repeat("a", 256<<10)})
	assert.Equal(t, http.StatusRequestEntityTooLarge, postBugReport(huge, "").Code)
	assert.Len(t, listBugReports(t, ""), stored)
}

func TestBugReportRateLimitedPerAddress(t *testing.T) {
	freshDB(t)
	assertRateLimited(t, "203.0.113.50", 10, func(realIP, xff string) *httptest.ResponseRecorder {
		r := postJSON("/bug-reports", bugReportBody(nil), "")
		fromNginx(r, realIP, xff)
		w := httptest.NewRecorder()
		PostBugReportHandler(w, r)
		return w
	})
}

func TestBugReportsAreListedNewestFirst(t *testing.T) {
	freshDB(t)
	for _, text := range []string{"first", "second", "third"} {
		postBugReport(bugReportBody(map[string]any{"text": text}), "")
	}
	reports := listBugReports(t, "?limit=2")
	assert.Len(t, reports, 2)
	assert.Equal(t, "third", reports[0].Text)
	assert.Equal(t, "second", reports[1].Text)

	for _, bad := range []string{"0", "201", "many"} {
		w := httptest.NewRecorder()
		BugReportsHandler(w, httptest.NewRequest("GET", "/bug-reports?limit="+bad, nil))
		assert.Equal(t, http.StatusBadRequest, w.Code, bad)
	}
}
