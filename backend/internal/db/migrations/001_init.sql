CREATE TABLE users (
    id              BIGSERIAL PRIMARY KEY,
    email           TEXT UNIQUE,            -- lower-cased; NULL for members created without email
    password_hash   TEXT,                   -- NULL until the member claims the account
    first_name      TEXT NOT NULL,
    last_name       TEXT NOT NULL,
    phone           TEXT NOT NULL DEFAULT '',
    rating          INT  NOT NULL DEFAULT 0,
    fide_id         TEXT NOT NULL DEFAULT '',
    birth_year      INT,
    email_opt_in    BOOLEAN NOT NULL DEFAULT TRUE,
    whatsapp_opt_in BOOLEAN NOT NULL DEFAULT FALSE,
    deleted_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE clubs (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE memberships (
    club_id   BIGINT NOT NULL REFERENCES clubs(id) ON DELETE CASCADE,
    user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role      TEXT   NOT NULL CHECK (role IN ('admin', 'member')),
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (club_id, user_id)
);
CREATE INDEX memberships_user_idx ON memberships(user_id);

CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE invites (
    id         BIGSERIAL PRIMARY KEY,
    token_hash TEXT   NOT NULL UNIQUE,
    club_id    BIGINT NOT NULL REFERENCES clubs(id) ON DELETE CASCADE,
    email      TEXT,                                          -- bound to an email (single use)
    user_id    BIGINT REFERENCES users(id) ON DELETE CASCADE, -- claims an admin-created member
    role       TEXT   NOT NULL DEFAULT 'member' CHECK (role IN ('admin', 'member')),
    max_uses   INT    NOT NULL DEFAULT 1,                     -- 0 = unlimited
    uses       INT    NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE tournaments (
    id            BIGSERIAL PRIMARY KEY,
    club_id       BIGINT NOT NULL REFERENCES clubs(id) ON DELETE CASCADE,
    name          TEXT   NOT NULL,
    location      TEXT   NOT NULL DEFAULT '',
    start_date    DATE,
    time_control  TEXT   NOT NULL DEFAULT '',
    system        TEXT   NOT NULL DEFAULT 'swiss' CHECK (system IN ('swiss')),
    rounds        INT    NOT NULL CHECK (rounds > 0),
    bye_points    INT    NOT NULL DEFAULT 2 CHECK (bye_points IN (0, 1, 2)), -- half-points
    status        TEXT   NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'running', 'finished')),
    current_round INT    NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX tournaments_club_idx ON tournaments(club_id);

CREATE TABLE tournament_players (
    tournament_id BIGINT NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    user_id       BIGINT NOT NULL REFERENCES users(id),
    start_rating  INT    NOT NULL DEFAULT 0,
    withdrawn     BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (tournament_id, user_id)
);
CREATE INDEX tournament_players_user_idx ON tournament_players(user_id);

CREATE TABLE games (
    id            BIGSERIAL PRIMARY KEY,
    tournament_id BIGINT NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    round         INT    NOT NULL,
    board         INT    NOT NULL,
    white_id      BIGINT NOT NULL REFERENCES users(id),
    black_id      BIGINT REFERENCES users(id),               -- NULL = bye
    result        TEXT   NOT NULL DEFAULT ''
                  CHECK (result IN ('', '1-0', '0-1', '1/2-1/2', '+-', '-+', '0-0', 'bye')),
    UNIQUE (tournament_id, round, board)
);
CREATE INDEX games_white_idx ON games(white_id);
CREATE INDEX games_black_idx ON games(black_id);

CREATE TABLE messages (
    id         BIGSERIAL PRIMARY KEY,
    club_id    BIGINT NOT NULL REFERENCES clubs(id) ON DELETE CASCADE,
    channel    TEXT   NOT NULL CHECK (channel IN ('email', 'whatsapp')),
    subject    TEXT   NOT NULL DEFAULT '',
    body       TEXT   NOT NULL,
    sent_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    status     TEXT   NOT NULL DEFAULT 'sending' CHECK (status IN ('sending', 'done')),
    recipients INT    NOT NULL DEFAULT 0,
    delivered  INT    NOT NULL DEFAULT 0,
    failed     INT    NOT NULL DEFAULT 0,
    skipped    INT    NOT NULL DEFAULT 0,  -- no address / no opt-in
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
