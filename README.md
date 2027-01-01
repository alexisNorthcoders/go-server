# Go Auth Server

A simple authentication server built with Go. It provides endpoints for user registration, login, token validation, anonymous access, and logout using JWT and SQLite.

## Features

- 📦 REST API for authentication
- 🔒 Password hashing using bcrypt
- 🔑 JWT-based authentication
- 💾 SQLite database
- 🧪 Anonymous login option
- ✅ Token validation endpoint
- 📚 Basic logging middleware

## Getting Started

### Prerequisites

- Go 1.20 or higher
- Git

### Installation

```bash
# Clone the repository
git clone https://github.com/yourusername/go-server.git
cd go-server

# Download dependencies
go mod tidy
```

### Running the Server

```bash
go run main.go
```

Server will start at `http://localhost:8080`, or at the port in `GO_SERVER_PORT`.

---

## API Endpoints

### `POST /register`

Registers a new user.

**Request Body:**

```json
{
  "username": "your_username",
  "password": "your_password"
}
```

**Response:**

```json
{
  "message": "User created successfully",
  "refreshToken": "jwt_token"
}
```

**Rules:**

- The body is capped at about 4 KB; unknown JSON fields are ignored.
- The username is trimmed of leading and trailing whitespace and stored trimmed. It must be 3-32 characters, contain no control characters, and not be `anonymous` in any letter case (Guest tokens use that name).
- The password must be 8-72 bytes and is not trimmed.
- Existing accounts that break these rules are unaffected.

**Responses:** `200` created. `400` for an empty, malformed or oversized body; a username that breaks a rule (`Username must be 3-32 characters`, no control characters, reserved); a password outside 8-72 bytes (`Password must be 8-72 bytes`); or a username already taken (`User already exists or error saving user`). `405` any method other than `POST`. `429` more than 5 requests per minute from one client IP, whether they succeed or not (generic JSON body).

---

### `POST /login`

Authenticates a user and returns an access token, which lasts an hour, and a refresh token, which gets new ones from [`/refresh-token`](#post-refresh-token) for 30 days.

**Request Body:**

```json
{
  "username": "your_username",
  "password": "your_password"
}
```

**Response:**

```json
{
  "message": "Login successful!",
  "accessToken": "jwt_token",
  "refreshToken": "jwt_token",
  "userId": "user_id"
}
```

**Responses:** `200` logged in, `400` unreadable body or empty username or password, `401` unknown username or wrong password (same body for both), `405` any method other than `POST`, `429` more than 10 requests per minute from one client IP, whether they succeed or not (generic JSON body).

---

### `GET /anonymous`

Generates a token for an anonymous user.

**Response:**

```json
{
  "message": "Anonymous login successful!",
  "accessToken": "jwt_token",
  "userId": "generated_uuid"
}
```

---

### `POST /logout`

Ends the log-in of the access token sent in `Authorization: Bearer <token>`: its refresh token is refused from then on. An access token can't be taken back, so it still works until its hour is up. Without a valid one there's nothing to end, and the answer is the same: a client whose access token has run out gets a new one first.

**Response:**

```json
{
  "message": "Logout successful!"
}
```

---

### `POST /refresh-token`

Gives an Account a new access token for its refresh token. An access token lasts an hour; the refresh token that `/login` and `/register` return is good for 30 days from then, also after the client was closed. It can be used again and again, and works here only: every other endpoint refuses it, and this one takes nothing else.

**Headers:**

```
Authorization: Bearer <your_refresh_token>
```

**Response:**

```json
{
  "accessToken": "jwt_token",
  "userId": "user_id"
}
```

**Responses:** `200`, `401` anything but a valid refresh token, its log-in was more than 30 days ago, or it was logged out of: log in again.

---

### `POST /verify-token`

Validates a JWT token.

**Headers (Optional):**

```
Authorization: Bearer <your_token>
```

**OR Request Body:**

```json
{
  "token": "your_token"
}
```

**Response:**

```json
{
  "message": "Token is valid",
  "user": "username",
  "userId": "user_id",
  "expiresIn": 1713457641
}
```

---

### `POST /bot-results`

Records the result of a finished vs-bot round. Called by the game server (snake-colyseus), never by a player. Requires the secret both servers share, set in the `BOT_RESULTS_SECRET` environment variable (passed through `ecosystem.config.cjs` in production). If the variable is not set, every report is refused and go-server logs that at start-up.

**Headers:**

```
Authorization: Bearer <BOT_RESULTS_SECRET>
```

**Request Body:**

```json
{
  "resultId": "unique-per-round",
  "botId": "rookie",
  "mode": "timed",
  "delay": 2,
  "outcome": "win"
}
```

- `resultId`: unique per round. Reporting it twice stores it once, and the second report still succeeds.
- `botId`: a short slug (lowercase letters, digits, `-`, `_`, up to 40 characters). Not checked against the roster.
- `mode`: `timed` or `endless`.
- `delay`: the bot's reaction delay, 0 to 4.
- `outcome`: `win`, `loss` or `draw`, from the **bot's** side.

**Responses:** `200` recorded, `400` bad body, `401` wrong, missing or unconfigured secret.

---

### `GET /bot-records`

Public. Returns each bot's record against humans, per mode. Bots and modes with no results are absent. `?botId=rookie` narrows it to one bot.

```json
{
  "rookie": {
    "timed": { "wins": 3, "losses": 5, "draws": 1 },
    "endless": { "wins": 0, "losses": 2, "draws": 0 }
  }
}
```

---

### `POST /rounds`

Stores a finished round and who played it. Called by the game server (snake-colyseus), never by a player, with the same `BOT_RESULTS_SECRET` as `/bot-results`. It's what an Account's record is counted from.

**Headers:**

```
Authorization: Bearer <BOT_RESULTS_SECRET>
```

**Request Body:**

```json
{
  "roundId": "unique-per-round",
  "startedAt": "2026-12-31T10:00:00.123Z",
  "mode": "timed",
  "speed": 8,
  "kind": "bot",
  "durationMs": 42000,
  "players": [
    { "accountId": "user_id", "result": "win", "place": 1, "score": 30, "length": 5, "food": 4 },
    { "botId": "rookie", "result": "loss", "place": 2, "score": 10, "length": 3, "food": 2, "death": "self" }
  ]
}
```

- `roundId`: up to 100 characters. A round sent twice is stored once, and the second report still succeeds.
- `startedAt`: when play began, in RFC 3339.
- `mode`: `timed` or `endless`. `speed`: ticks per second.
- `kind`: `public`, `bot` (a private match against a bot), `ranked` or `campaign` (a campaign game, which may have one player in it, and never two Accounts).
- `game` and `stars`: required in a `campaign` round, and refused in any other. `game` is a short slug, not checked against the campaign's games. `stars` is how many were won, 0 to 3.
- `players`: 1 to 16. Each has an `accountId`, a `botId`, or neither for a Guest. At least one is an Account, and an Account is in a round only once. A bot may be in it more than once.
- `result`: `win`, `loss` or `draw`, from that player's side. `place`: 1 is the best.
- `score` can be below 0 (a snake that starved). `length` is at least 1. `food` is how many pieces it ate.
- `death`: `self`, `body`, `head-on`, `starved`, `wall` (a map's wall) or `left`; left out when the snake was alive at the end.

**Responses:** `200` recorded, `400` bad body or an unknown Account, `401` wrong, missing or unconfigured secret.

---

### `GET /my-record`

What the logged-in Account has played, from the rounds the game server reported. Needs the Account's token.

```json
{
  "played": 4,
  "won": 2,
  "lost": 1,
  "drawn": 1,
  "bestScore": 90,
  "longestSnake": 12,
  "bots": {
    "rookie": { "played": 2, "won": 1, "lost": 1, "drawn": 0 }
  }
}
```

`bots` counts every round with that bot in it once, whatever its kind and however many of that bot played; bots the Account never met are absent. A campaign game played alone isn't in the record.

**Responses:** `200`, `401` missing, invalid or expired token, `403` a Guest's token.

---

### `GET /achievements`

Every achievement, in the order to show them, with the logged-in Account's progress. Without a token, or with a Guest's, it's the same list with no progress.

```json
[
  { "id": "first-round", "name": "Out of the Egg", "description": "Finish a round", "progress": 1, "goal": 1, "earnedAt": "2026-12-31T10:00:42.123Z" },
  { "id": "rounds-10", "name": "Regular", "description": "Play 10 rounds", "progress": 7, "goal": 10 }
]
```

- `earnedAt` is when the round that earned it ended. It's left out until then.
- They're granted from the rounds the game server reports, in the same transaction that stores the round, and each only once. Rounds stored before achievements existed count too: go-server grants what they earned when it starts.
- A round with only one player in it counts for nothing. Leaving a round alive is a loss, and nothing else about that round counts.
- The list is one table in code: `models/achievements.go`. An `id` never changes.

**Responses:** `200`, `401` a token that is invalid or has expired.

---

### `GET /campaign-progress`

The logged-in Account's best stars in each campaign game, by game id. Games it has no star in are absent. Which map is open is the client's to work out.

```json
{
  "games": [
    { "game": "doormat-1", "stars": 3, "claimed": 0 },
    { "game": "doormat-2", "stars": 2, "claimed": 1 }
  ]
}
```

- `claimed` is how many of the stars were claimed (below) and not won in a round the game server reported. Nothing may ever pay for those.
- Each star is stored once, the way it was first got: a claimed star stays claimed when it's won later.

**Responses:** `200`, `401` missing, invalid or expired token, `403` a Guest's token.

---

### `POST /campaign-progress/claim`

Gives the logged-in Account the stars its player won as a Guest, which only the game kept. They can't be checked, so they're for the first map alone (`doormat-1` to `doormat-6`), and marked as claimed. It never lowers a game's stars, and sending it again changes nothing.

```json
{ "stars": { "doormat-1": 3, "doormat-2": 1 } }
```

**Responses:** `200` with the progress as `GET /campaign-progress` gives it, `400` a bad body, more than 3 stars or a game that isn't on the first map (nothing is stored), `401` missing, invalid or expired token, `403` a Guest's token.

---

### `POST /bug-reports`

Stores a bug report from the game. Open to everyone; with a valid Account token the Account is stored too. A Guest, missing or expired token never refuses a report.

```json
{
  "reportId": "3f0c9a52-7c1e-4f0a-9d6b-2b1f6f1f8a11",
  "text": "The snake froze after eating",
  "version": "70a881e",
  "platform": "Linux",
  "context": { "screen": "result", "fps": 61 },
  "log": "the end of the client's log"
}
```

- `text`: required, up to 2,000 characters.
- `version`, `platform`: up to 100 characters each.
- `context`: any JSON object, up to 4 KB.
- `log`: up to 64 KB.
- `reportId`: letters, digits and `-`, up to 64 characters. A report sent again under the same id is stored once, and the second one still succeeds.

Only `text` is required.

**Responses:** `201` stored, `400` a field breaks a rule (the body says which), `413` body over 256 KB, `429` more than 10 reports per hour from one client IP.

---

### `GET /bug-reports`

Lists the newest reports, newest first: 50, or `?limit=` (1 to 200). Local only: the request must come straight from the machine itself, not through nginx.

```bash
curl -s localhost:8080/bug-reports | jq '.[] | {receivedAt, username, text, version, context}'
curl -s 'localhost:8080/bug-reports?limit=1' | jq -r '.[0].log'
```

---

## Raspberry Pi endpoints

These took over from the Pi's old Node webserver. They are off unless `PI_ENDPOINTS=true`, which only `go-server-dev` (the Pi's instance) sets in `ecosystem.config.cjs`, so the VPS never serves them. Their tables are created everywhere but stay empty elsewhere. Swagger UI for them is at `/api-docs/`.

| Endpoint | Who calls it | Notes |
|---|---|---|
| `GET /monitor/stream` | monitor-canvas | Server-sent events: the newest reading, the host and every service's state. See [Monitoring the Pi](#monitoring-the-pi). |
| `GET /monitor/history?range=` | monitor-canvas | Readings over `15m` … `2y`, in columns, from the finest tier that covers the range. |
| `GET /monitor/events?limit=` | monitor-canvas | Service status changes, newest first. |
| `GET /monitor/storage` | monitor-canvas | How many rows each tier holds against its capacity, and the file's size. |
| `GET /monitor/logs/pm2/{name}?stream=&lines=` | monitor-canvas | Server-sent events: a pm2 process's log, live. See [Streaming logs](#streaming-logs). |
| `GET /monitor/logs/docker/{name}?stream=&lines=` | monitor-canvas | Server-sent events: a Docker container's logs, live. See [Streaming logs](#streaming-logs). |
| `POST /amazon-prices` | amazon-scraper | Local only. |
| `GET /amazon-prices/last?url=` | amazon-scraper | Local only. `lastPrice` is `null` when nothing is recorded. |
| `POST /zigzag/score` | zigzag game | Only accepted from `http://raspberrypi.local` or `https://alexisraspberry.duckdns.org` (Origin or Referer). |
| `GET /zigzag/score` | zigzag game | The top 10 scores in ascending order: the last one is the high score. |

"Local only" means the request came straight from the machine itself (loopback or one of its own addresses), not through nginx.

The game pages are static files served by nginx. The Pi's nginx config, including the `/zigzag/score` proxy and its rate limit, lives in the [deployments](https://github.com/alexisNorthcoders/deployments) repo under `raspberrypi/nginx`.

`POST /zigzag/score` is also limited here: 6 scores a minute per player (by the address nginx passes in `X-Real-IP`), and scores must be between 1 and 1,000,000.

### Moving the old webserver's data

`cmd/import-webserver` copies the webserver's data into `users.db` once: `amazon_prices` from its SQLite database, and the zigzag scores from Redis on stdin. Running it again copies nothing twice.

```bash
redis-cli ZRANGE user:zigzag_highscore:scores 0 -1 WITHSCORES \
  | go run ./cmd/import-webserver -from ../clipboard/DB/database.sqlite
```

### Streaming logs

`GET /monitor/logs/pm2/{name}` streams a pm2 process's log file while the client is connected. It is a stream, not storage: nothing is copied, buffered to disk or kept once the client goes, and with nobody watching it does no work. Like the other monitor endpoints it is LAN-only, which matters more here because logs are more sensitive than metrics.

- `{name}` must be a pm2 process from the monitor's latest check, or the response is a JSON 404. The file path comes from `pm2 jlist` when the request arrives, never from the request.
- `stream=out` (default) follows `pm_out_log_path`, `stream=err` follows `pm_err_log_path`. Anything else is a 400.
- `lines` is how many lines the first event carries: 200 by default, 1000 at most; a bad value gives the default.

Events:

```
data: {"lines": ["...", "..."]}

event: gone
data: {"message": "..."}
```

The first `data` event holds the last `lines` lines (read by seeking from the end of the file). After that the file is checked about once a second and any new complete lines are sent in one event of the same shape; nothing is sent when nothing is new. `pm2 flush` (truncation) restarts from the top of the file and log rotation reopens the path. Lines over 8 KiB are cut, invalid UTF-8 is replaced with U+FFFD, and ANSI colour codes are left in. If the file cannot be read (missing, `/dev/null`, permission) a `gone` event is sent and the response ends.

```bash
curl -N 'localhost:8080/monitor/logs/pm2/go-server-dev?stream=err'
```

`GET /monitor/logs/docker/{name}` does the same for a Docker container, with the same `stream`, `lines`, events, line cap and UTF-8 handling. It runs `docker logs --follow --tail <lines> -- <name>` while the client is connected and kills it when the client goes, so nothing is kept and no process is left behind.

- `{name}` must be a container from the monitor's latest check, or the response is a JSON 404. It is passed after `--`, so it is never read as a flag.
- `stream=out` sends the container's stdout, `stream=err` its stderr. A container started with a TTY sends everything to stdout, so its `err` stream stays empty.
- Lines that arrive close together are sent in one event, about once a second.
- If `docker logs` exits (the container was removed, or Docker restarted) a `gone` event carries the reason and the response ends.

```bash
curl -N 'localhost:8080/monitor/logs/docker/joplin_server'
```

### Monitoring the Pi

The `monitor` package watches the Pi go-server runs on, for [monitor-canvas](https://github.com/alexisNorthcoders/monitor-canvas). It starts with the Pi endpoints, and if it cannot start, go-server logs that and carries on without it. It replaced pi_health, which posted a reading to `POST /system-info` every minute.

- **Readings**, every 5 seconds, straight from `/proc` and `/sys`: CPU, temperature, load, memory, swap, disk space on `/`, disk I/O and network traffic (physical disks and interfaces only).
- **Services**, every 30 seconds: the systemd units in `MONITOR_UNITS`, every pm2 process (from `pm2 jlist`, reading only status, CPU, memory, restarts and uptime, never the environment), every Docker container, Redis (`INFO` at `REDIS_ADDR`) and the size of each SQLite database (`users.db`, `metrics.db` and any in `MONITOR_SQLITE`).

History is kept in its own file, `metrics.db` (`METRICS_DB`), so it never bloats or locks `users.db`. Each tier is pruned to its retention every hour, and the freed space is handed back (incremental auto-vacuum), so the file levels off at about 3–4 MB:

| Tier | Table | Kept for | Rows when full |
|---|---|---|---|
| 5-second readings | in memory | 15 minutes | – |
| Per-minute average | `samples` | 48 hours | 2,880 |
| 5-minute average and peak | `rollup_5m` | 30 days | 8,640 |
| Hourly average and peak | `rollup_1h` | 2 years | 17,520 |
| Service status changes | `service_events` | 90 days | – |

A service's status is stored only when it changes, and only once the new status has held for two checks in a row, so one slow check does not record an outage. "Stopped" (a pm2 process or container turned off on purpose, or exited with code 0) is not counted as down.

| Variable | Default |
|---|---|
| `METRICS_DB` | `./metrics.db` |
| `MONITOR_UNITS` | `nginx,redis-server,docker,ssh,cron,NetworkManager` |
| `REDIS_ADDR` | `127.0.0.1:6379` |
| `MONITOR_SQLITE` | none; extra SQLite files to report the size of, comma-separated |

`cmd/migrate-system-info` moves pi_health's old readings out of `users.db` once: it rolls them up into the tiers, keeping what is within their retention, then drops `system_info` and vacuums `users.db`. Pass `-keep` to leave the table in place.

```bash
go run ./cmd/migrate-system-info
```

---

## Project Structure

```bash
go-server/
├── handlers/       # HTTP handler functions
├── models/         # DB schema and operations
├── utils/          # JWT token generation and validation
├── users.db        # SQLite database file
├── main.go         # Server entry point
```

---

## License

MIT License

---