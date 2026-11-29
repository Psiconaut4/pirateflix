-- Esquema inicial do Pirateflix (plan.md, seção 11.5).
-- Cada instrução termina com ponto e vírgula no fim da linha; nenhum literal contém ";".
-- Dados pessoais: só um nome de usuário livre. Nada de e-mail, CPF ou telefone.

CREATE TABLE profiles (
    id             BIGSERIAL PRIMARY KEY,
    username       TEXT        NOT NULL,
    password_hash  TEXT        NOT NULL,
    is_admin       BOOLEAN     NOT NULL DEFAULT FALSE,
    audio_lang     TEXT        NOT NULL DEFAULT 'pt-br',
    subtitle_lang  TEXT        NOT NULL DEFAULT 'pt-br',
    auto_subtitle  BOOLEAN     NOT NULL DEFAULT TRUE,
    subtitle_size  TEXT        NOT NULL DEFAULT 'medium',
    quality        TEXT        NOT NULL DEFAULT 'auto',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX profiles_username_lower_uq ON profiles (lower(username));

-- Login persistente por aparelho. Só o hash SHA-256 do token fica aqui. Sem expiração por tempo:
-- só deixa de valer quando revoked_at é preenchido (derrubar) ou o perfil é excluído.
CREATE TABLE sessions (
    id            BIGSERIAL PRIMARY KEY,
    profile_id    BIGINT      NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    token_hash    BYTEA       NOT NULL UNIQUE,
    device_name   TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at    TIMESTAMPTZ
);

CREATE INDEX sessions_profile_idx ON sessions (profile_id) WHERE revoked_at IS NULL;

-- season e episode valem 0 para filmes.
CREATE TABLE watch_progress (
    profile_id    BIGINT      NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    type          TEXT        NOT NULL CHECK (type IN ('movie', 'tv')),
    tmdb_id       INTEGER     NOT NULL,
    season        INTEGER     NOT NULL DEFAULT 0,
    episode       INTEGER     NOT NULL DEFAULT 0,
    position_sec  INTEGER     NOT NULL DEFAULT 0,
    duration_sec  INTEGER     NOT NULL DEFAULT 0,
    completed     BOOLEAN     NOT NULL DEFAULT FALSE,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (profile_id, type, tmdb_id, season, episode)
);

CREATE INDEX watch_progress_recent_idx ON watch_progress (profile_id, updated_at DESC);

CREATE TABLE my_list (
    profile_id  BIGINT      NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    type        TEXT        NOT NULL CHECK (type IN ('movie', 'tv')),
    tmdb_id     INTEGER     NOT NULL,
    added_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (profile_id, type, tmdb_id)
);

-- Versão escolhida pelo usuário. Filme: o próprio filme (season = 0). Série: a TEMPORADA inteira.
-- infohash e magnet são internos: nunca vão para o cliente.
CREATE TABLE chosen_source (
    profile_id   BIGINT      NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    type         TEXT        NOT NULL CHECK (type IN ('movie', 'tv')),
    tmdb_id      INTEGER     NOT NULL,
    season       INTEGER     NOT NULL DEFAULT 0,
    infohash     TEXT        NOT NULL,
    magnet       TEXT        NOT NULL,
    quality      TEXT        NOT NULL DEFAULT '',
    audio_langs  TEXT        NOT NULL DEFAULT '',
    file_index   INTEGER,
    verified_at  TIMESTAMPTZ,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (profile_id, type, tmdb_id, season)
);

CREATE TABLE subtitle_offset (
    profile_id  BIGINT      NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    type        TEXT        NOT NULL CHECK (type IN ('movie', 'tv')),
    tmdb_id     INTEGER     NOT NULL,
    season      INTEGER     NOT NULL DEFAULT 0,
    episode     INTEGER     NOT NULL DEFAULT 0,
    offset_ms   INTEGER     NOT NULL DEFAULT 0,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (profile_id, type, tmdb_id, season, episode)
);
