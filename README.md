# ♞ Chesser

Web application for chess clubs: member management, invitations, Swiss tournaments with
automatic pairing, results, and club-wide messaging by email or WhatsApp.

- **Backend:** Go (standard library HTTP router, PostgreSQL via pgx), `backend/`
- **Frontend:** React + TypeScript + Vite, `frontend/`
- **Deployment:** one Docker image (API + static frontend) + PostgreSQL, e.g. on an Infomaniak VPS

## Features

| Club admins | Members |
|---|---|
| Invite members by shareable link or by email | View / edit / delete own profile, reset a forgotten password by email |
| Create members (with optional invitation to claim the account) | See own tournament results, download as CSV |
| Create Swiss tournaments, register players, pair rounds, enter results | See tournament pairings and standings |
| Send emails / WhatsApp messages to all or selected members | Opt in/out of email and WhatsApp |

Several clubs can use one installation; a user can belong to several clubs.

### Swiss pairing (`backend/internal/swiss`)

Dutch-system style: ranking by score then rating; within a score group the upper half plays
the lower half; no repeat pairings; absolute colour rules (no colour difference > 2, never the
same colour three times in a row); colour alternation; one bye per player to the lowest-ranked
eligible player; down-floaters to the next group. A complete backtracking search guarantees a
legal pairing if one exists; otherwise colour rules, then the no-rematch rule, are relaxed.
Tie-breaks: Buchholz, Sonneborn-Berger, wins, rating.

It is *not* a certified FIDE Dutch implementation (e.g. float history and some optimisation
criteria are simplified). That is fine for club play. For FIDE-rated events, add a JaVaFo/bbpPairings
adapter later behind the same `Pair()` interface.

## Development

Requirements: Go 1.27 (see `backend/go.mod`), Node ≥ 18, PostgreSQL (or Docker).

```bash
docker compose up -d db                 # PostgreSQL on localhost:5432

cd backend
go run ./cmd/server                     # API on :8080, migrations run automatically
go test ./...

cd frontend
npm install
npm run dev                             # http://localhost:5173 (proxies /api to :8080)
```

Open http://localhost:5173/register to create a club. Without SMTP settings, emails (incl.
invitation links) are written to the backend log.

## Configuration (environment variables)

| Variable | Default | Purpose |
|---|---|---|
| `DATABASE_URL` | `postgres://chesser:chesser@localhost:5432/chesser?sslmode=disable` | PostgreSQL |
| `LISTEN_ADDR` | `:8080` | HTTP listen address |
| `BASE_URL` | `http://localhost:5173` | Public URL, used in invitation links |
| `STATIC_DIR` | – | Directory with the built frontend (set in the Docker image) |
| `COOKIE_SECURE` | `false` | Set `true` behind HTTPS |
| `ALLOW_CLUB_REGISTRATION` | `true` | Whether anyone may register a new club |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | – | Outgoing email |
| `WHATSAPP_TOKEN`, `WHATSAPP_PHONE_NUMBER_ID`, `WHATSAPP_TEMPLATE`, `WHATSAPP_TEMPLATE_LANG`, `WHATSAPP_API_VERSION` | – | WhatsApp Cloud API |
| `DEFAULT_COUNTRY_CODE` | `41` | For phone numbers entered without country code |

## Deployment on Infomaniak

The simplest setup is a **VPS Lite** (an entry-level plan is enough for a few clubs) or **VPS Cloud**
running Docker Compose with Caddy for automatic HTTPS:

1. Order a VPS with Ubuntu, open ports 80/443 in the Infomaniak Manager firewall, and point
   a DNS `A` record (e.g. `chess.yourclub.ch`) to the VPS IP.
2. On the server: install Docker (`curl -fsSL https://get.docker.com | sh`), clone this repo.
3. `cp deploy/.env.example deploy/.env` and fill in the values (domain, DB password, SMTP).
4. `cd deploy && docker compose -f docker-compose.prod.yml --env-file .env up -d --build`
5. Open `https://<your domain>/register`, create your club, then set
   `ALLOW_CLUB_REGISTRATION=false` if the installation is only for your club(s).

**Email:** create a mailbox such as `noreply@yourclub.ch` with Infomaniak Mail and use
`mail.infomaniak.com`, port 587. Set SPF/DKIM for the domain so mails don't land in spam.

**Backups:** e.g. a daily cron job:
`docker compose -f docker-compose.prod.yml exec -T db pg_dump -U chesser chesser | gzip > backup-$(date +%F).sql.gz`,
copied off the server (e.g. to Infomaniak Swiss Backup or kDrive).

## WhatsApp

Bulk messages go through the official **WhatsApp Business Cloud API** (Meta). Requirements:
a Meta Business account, a phone number registered for WhatsApp Business, and a **message
template approved by Meta** with one body variable, e.g. *"News from your chess club: {{1}}"*.
Meta charges per message (marketing/utility rates by country). Only members who opted in and
have a mobile number receive messages.

For zero cost and no setup, admins can instead share the invitation link or announcements
in an existing WhatsApp group.

## API overview

All endpoints are under `/api`. State-changing requests need the header `X-Requested-With: chesser`
(CSRF protection); authentication uses an HttpOnly session cookie.

```
POST /auth/register | /auth/login | /auth/logout | /auth/forgot-password | /auth/reset-password
GET|PUT|DELETE /me     PUT /me/password     GET /me/results(.csv)
GET /invites/{token}   POST /invites/{token}/accept
/clubs/{id}: members, invites, tournaments (+ players, rounds, games, finish, standings.csv), messages
```

See `backend/internal/api/server.go` for the full route list.

## Next steps / ideas

- Email verification for self-registered accounts
- More tournament systems (round robin, knockout), FIDE-certified pairing engine adapter
- PDF exports, crosstable view, rating calculation / Swiss Chess Federation (SSB) rating import
- Translations (de/fr/it), mobile-friendly result entry by players
- Integration tests for the API (the smoke test used during development covers the main flows)
