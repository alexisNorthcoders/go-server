package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"

	"go-server/handlers"
	"go-server/models"
	"go-server/monitor"
)

var version = "dev"

func main() {
	log.Printf("go-server version %s", version)

	if err := models.InitDB(); err != nil {
		log.Fatalf("Failed to init DB: %v", err)
	}
	defer models.DB.Close()

	if !handlers.BotResultsSecretConfigured() {
		log.Println("BOT_RESULTS_SECRET is not set: POST /bot-results, /ranked-results and /rounds will refuse every report")
	}

	registerAccountRoutes(http.DefaultServeMux)
	registerBugReportRoutes(http.DefaultServeMux)
	registerRoundRoutes(http.DefaultServeMux)
	http.HandleFunc("/anonymous", logRequest(handlers.AnonymousHandler, "/anonymous"))
	http.HandleFunc("/logout", logRequest(handlers.LogoutHandler, "/logout"))
	http.HandleFunc("/verify-token", logRequest(handlers.ValidateHandler, "/verify-token"))
	http.HandleFunc("/add-score", logRequest(handlers.AddScoreHandler, "/add-score"))
	http.HandleFunc("/user-scores", logRequest(handlers.GetUserScoresHandler, "/user-scores"))
	http.HandleFunc("/high-scores", logRequest(handlers.HighScoresHandler, "/high-scores"))
	http.HandleFunc("/leaderboard", logRequest(handlers.LeaderboardHandler, "/leaderboard"))
	http.HandleFunc("/bot-results", logRequest(handlers.PostBotResultHandler, "/bot-results"))
	http.HandleFunc("/bot-records", logRequest(handlers.BotRecordsHandler, "/bot-records"))
	http.HandleFunc("/ranked-results", logRequest(handlers.PostRankedResultHandler, "/ranked-results"))
	http.HandleFunc("/rating", logRequest(handlers.RatingHandler, "/rating"))
	http.HandleFunc("/rating-leaderboard", logRequest(handlers.RatingLeaderboardHandler, "/rating-leaderboard"))
	http.HandleFunc("/appearance", logRequest(handlers.AppearanceHandler, "/appearance"))
	http.HandleFunc("/scores/migrate/", logRequest(migrateScoresRouter, "/scores/migrate"))
	http.HandleFunc("/scores/", logRequest(handlers.ScoresHandler, "/scores"))
	http.HandleFunc("/scores", logRequest(handlers.ScoresHandler, "/scores"))
	if os.Getenv("PI_ENDPOINTS") == "true" {
		// Monitoring failing to start must not take the games down with it.
		mon, err := monitor.New(monitor.ConfigFromEnv())
		if err != nil {
			log.Printf("Monitor disabled: %v", err)
		} else {
			go mon.Run(context.Background())
		}
		registerPiRoutes(mon)
		log.Println("Pi endpoints enabled")
	}

	addr := listenAddr()
	log.Printf("Server running on %s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

// listenAddr is :8080, or the port in GO_SERVER_PORT, for a second instance
// next to a running one.
func listenAddr() string {
	if port := os.Getenv("GO_SERVER_PORT"); port != "" {
		return ":" + port
	}
	return ":8080"
}

// registerAccountRoutes adds /register, /login and /refresh-token. All take only POST; the mux
// answers any other method with 405 and an Allow header.
func registerAccountRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /register", logRequest(handlers.RegisterHandler, "/register"))
	mux.HandleFunc("POST /login", logRequest(handlers.LoginHandler, "/login"))
	mux.HandleFunc("POST /refresh-token", logRequest(handlers.RefreshTokenHandler, "/refresh-token"))
}

// registerBugReportRoutes adds /bug-reports: anyone may send a report, and only
// this machine may read them.
func registerBugReportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /bug-reports", logRequest(handlers.PostBugReportHandler, "/bug-reports"))
	mux.HandleFunc("GET /bug-reports", logRequest(handlers.LocalOnly(handlers.BugReportsHandler), "/bug-reports"))
}

// registerRoundRoutes adds /rounds, for the game server, and what an Account
// gets from them: /my-record, /achievements and /campaign-progress.
func registerRoundRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /rounds", logRequest(handlers.PostRoundHandler, "/rounds"))
	mux.HandleFunc("GET /my-record", logRequest(handlers.MyRecordHandler, "/my-record"))
	mux.HandleFunc("GET /achievements", logRequest(handlers.AchievementsHandler, "/achievements"))
	mux.HandleFunc("GET /campaign-progress", logRequest(handlers.CampaignProgressHandler, "/campaign-progress"))
	mux.HandleFunc("POST /campaign-progress/claim", logRequest(handlers.ClaimCampaignProgressHandler, "/campaign-progress/claim"))
}

// registerPiRoutes adds the endpoints taken over from the Raspberry Pi's old
// Node webserver. Only the Pi sets PI_ENDPOINTS, so the VPS never serves them.
// The static game pages are served by nginx. mon, which watches the Pi for
// monitor-canvas, is nil when it could not start.
func registerPiRoutes(mon *monitor.Monitor) {
	if mon != nil {
		mon.Register(http.DefaultServeMux, logRequest)
	}
	http.HandleFunc("POST /amazon-prices", logRequest(handlers.LocalOnly(handlers.PostAmazonPriceHandler), "/amazon-prices"))
	http.HandleFunc("GET /amazon-prices/last", logRequest(handlers.LocalOnly(handlers.LastAmazonPriceHandler), "/amazon-prices/last"))
	http.HandleFunc("POST /zigzag/score", logRequest(handlers.PostZigzagScoreHandler, "/zigzag/score"))
	http.HandleFunc("GET /zigzag/score", logRequest(handlers.ZigzagScoresHandler, "/zigzag/score"))
	http.Handle("GET /api-docs/", handlers.APIDocsHandler())
	registerDecisionRoutes(os.Getenv("REDDIT_BOT_NODE"), os.Getenv("REDDIT_BOT_DIR"))
}

// registerDecisionRoutes adds the Claude Practice Decision endpoints, which run
// reddit-bot's Decision command. They need both paths to be set.
func registerDecisionRoutes(node, dir string) {
	if node == "" || dir == "" {
		log.Println("Warning: REDDIT_BOT_NODE or REDDIT_BOT_DIR is not set; Claude Practice Decision endpoints disabled")
		return
	}
	d := handlers.DecisionHandlers{Run: handlers.ExecDecisionRunner(node, dir)}
	http.HandleFunc("GET /claude-techniques/api/decisions", logRequest(handlers.ProxiedLoopbackOnly(d.List), "/claude-techniques/api/decisions"))
	http.HandleFunc("POST /claude-techniques/api/decisions/{id}", logRequest(handlers.ProxiedLoopbackOnly(d.Post), "/claude-techniques/api/decisions/{id}"))
}

func migrateScoresRouter(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	parts := strings.Split(strings.TrimSuffix(path, "/"), "/")
	if len(parts) < 4 || parts[3] == "" {
		w.Header().Set("Content-Type", "application/json")
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	clientID := parts[3]
	handlers.MigrateScoresHandler(w, r, clientID)
}

func logRequest(handler http.HandlerFunc, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log.Printf("Endpoint called: %s | Method: %s | RemoteAddr: %s", name, r.Method, r.RemoteAddr)
		handler(w, r)
	}
}
