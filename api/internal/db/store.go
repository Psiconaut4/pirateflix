package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound      = errors.New("não encontrado")
	ErrUsernameTaken = errors.New("nome de usuário já existe")
	ErrLastAdmin     = errors.New("não é possível excluir o último administrador")
)

// Store reúne todas as consultas. Nada aqui monta SQL por concatenação de texto do usuário.
type Store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// ---- perfis ---------------------------------------------------------------------------------

type Prefs struct {
	AudioLang    string `json:"audio_lang"`
	SubtitleLang string `json:"subtitle_lang"`
	AutoSubtitle bool   `json:"auto_subtitle"`
	SubtitleSize string `json:"subtitle_size"`
	Quality      string `json:"quality"`
}

type Profile struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"is_admin"`
	Prefs    Prefs  `json:"prefs"`
}

type AdminProfile struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	IsAdmin   bool      `json:"is_admin"`
	CreatedAt time.Time `json:"created_at"`
	Devices   int       `json:"devices"`
}

const profileCols = "id, username, is_admin, audio_lang, subtitle_lang, auto_subtitle, subtitle_size, quality"

func scanProfile(row pgx.Row, p *Profile) error {
	return row.Scan(&p.ID, &p.Username, &p.IsAdmin, &p.Prefs.AudioLang, &p.Prefs.SubtitleLang,
		&p.Prefs.AutoSubtitle, &p.Prefs.SubtitleSize, &p.Prefs.Quality)
}

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func (s *Store) CountProfiles(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, "SELECT count(*) FROM profiles").Scan(&n)
	return n, err
}

func (s *Store) CreateProfile(ctx context.Context, username, passHash string, isAdmin bool) (Profile, error) {
	var p Profile
	err := scanProfile(s.pool.QueryRow(ctx,
		"INSERT INTO profiles (username, password_hash, is_admin) VALUES ($1, $2, $3) RETURNING "+profileCols,
		username, passHash, isAdmin), &p)
	if isUniqueViolation(err) {
		return Profile{}, ErrUsernameTaken
	}
	return p, err
}

// ProfileByUsername devolve também o hash da senha (uso interno do login).
func (s *Store) ProfileByUsername(ctx context.Context, username string) (Profile, string, error) {
	var p Profile
	var hash string
	err := s.pool.QueryRow(ctx,
		"SELECT "+profileCols+", password_hash FROM profiles WHERE lower(username) = lower($1)", username).
		Scan(&p.ID, &p.Username, &p.IsAdmin, &p.Prefs.AudioLang, &p.Prefs.SubtitleLang,
			&p.Prefs.AutoSubtitle, &p.Prefs.SubtitleSize, &p.Prefs.Quality, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, "", ErrNotFound
	}
	return p, hash, err
}

func (s *Store) ProfilePasswordHash(ctx context.Context, id int64) (string, error) {
	var h string
	err := s.pool.QueryRow(ctx, "SELECT password_hash FROM profiles WHERE id = $1", id).Scan(&h)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return h, err
}

func (s *Store) GetProfile(ctx context.Context, id int64) (Profile, error) {
	var p Profile
	err := scanProfile(s.pool.QueryRow(ctx, "SELECT "+profileCols+" FROM profiles WHERE id = $1", id), &p)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	return p, err
}

func (s *Store) ListAdminProfiles(ctx context.Context) ([]AdminProfile, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.username, p.is_admin, p.created_at,
		       (SELECT count(*) FROM sessions s WHERE s.profile_id = p.id AND s.revoked_at IS NULL)
		FROM profiles p ORDER BY p.created_at, p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminProfile{}
	for rows.Next() {
		var a AdminProfile
		if err := rows.Scan(&a.ID, &a.Username, &a.IsAdmin, &a.CreatedAt, &a.Devices); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteProfile exclui o perfil (e, por CASCADE, sessões, progresso, lista e escolhas), mas nunca
// o último administrador.
func (s *Store) DeleteProfile(ctx context.Context, id int64) error {
	var gone int64
	err := s.pool.QueryRow(ctx, `
		DELETE FROM profiles
		WHERE id = $1 AND (NOT is_admin OR (SELECT count(*) FROM profiles WHERE is_admin) > 1)
		RETURNING id`, id).Scan(&gone)
	if err == nil {
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := s.GetProfile(ctx, id); err != nil {
		return err // ErrNotFound
	}
	return ErrLastAdmin
}

func (s *Store) SetPassword(ctx context.Context, id int64, hash string) error {
	tag, err := s.pool.Exec(ctx, "UPDATE profiles SET password_hash = $2 WHERE id = $1", id, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdatePrefs(ctx context.Context, id int64, p Prefs) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE profiles SET audio_lang = $2, subtitle_lang = $3, auto_subtitle = $4, subtitle_size = $5, quality = $6
		WHERE id = $1`, id, p.AudioLang, p.SubtitleLang, p.AutoSubtitle, p.SubtitleSize, p.Quality)
	return err
}

// ---- sessões --------------------------------------------------------------------------------

type Session struct {
	ID         int64
	ProfileID  int64
	DeviceName string
	LastUsedAt time.Time
	Profile    Profile
}

type AdminSession struct {
	ID         int64     `json:"id"`
	ProfileID  int64     `json:"profile_id"`
	Username   string    `json:"username"`
	DeviceName string    `json:"device_name"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
}

func (s *Store) CreateSession(ctx context.Context, profileID int64, tokenHash []byte, device string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		"INSERT INTO sessions (profile_id, token_hash, device_name) VALUES ($1, $2, $3) RETURNING id",
		profileID, tokenHash, device).Scan(&id)
	return id, err
}

// SessionByToken é chamada a CADA requisição: sessão revogada (ou de perfil excluído) falha na hora.
func (s *Store) SessionByToken(ctx context.Context, tokenHash []byte) (*Session, error) {
	var x Session
	p := &x.Profile
	err := s.pool.QueryRow(ctx, `
		SELECT s.id, s.profile_id, s.device_name, s.last_used_at,
		       p.id, p.username, p.is_admin, p.audio_lang, p.subtitle_lang, p.auto_subtitle, p.subtitle_size, p.quality
		FROM sessions s JOIN profiles p ON p.id = s.profile_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL`, tokenHash).
		Scan(&x.ID, &x.ProfileID, &x.DeviceName, &x.LastUsedAt,
			&p.ID, &p.Username, &p.IsAdmin, &p.Prefs.AudioLang, &p.Prefs.SubtitleLang,
			&p.Prefs.AutoSubtitle, &p.Prefs.SubtitleSize, &p.Prefs.Quality)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &x, nil
}

func (s *Store) TouchSession(ctx context.Context, id int64) {
	_, _ = s.pool.Exec(ctx, "UPDATE sessions SET last_used_at = now() WHERE id = $1", id)
}

// RevokeSession derruba um aparelho. false = não existia ou já estava derrubado.
func (s *Store) RevokeSession(ctx context.Context, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, "UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL", id)
	return tag.RowsAffected() > 0, err
}

// RevokeProfileSessions derruba todos os aparelhos do perfil, menos exceptID (0 = nenhum).
func (s *Store) RevokeProfileSessions(ctx context.Context, profileID, exceptID int64) error {
	_, err := s.pool.Exec(ctx,
		"UPDATE sessions SET revoked_at = now() WHERE profile_id = $1 AND revoked_at IS NULL AND id <> $2",
		profileID, exceptID)
	return err
}

func (s *Store) ListSessions(ctx context.Context) ([]AdminSession, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT s.id, s.profile_id, p.username, s.device_name, s.created_at, s.last_used_at
		FROM sessions s JOIN profiles p ON p.id = s.profile_id
		WHERE s.revoked_at IS NULL ORDER BY s.last_used_at DESC, s.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminSession{}
	for rows.Next() {
		var a AdminSession
		if err := rows.Scan(&a.ID, &a.ProfileID, &a.Username, &a.DeviceName, &a.CreatedAt, &a.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PurgeRevoked apaga sessões derrubadas há mais de 30 dias (só higiene da tabela).
func (s *Store) PurgeRevoked(ctx context.Context) {
	_, _ = s.pool.Exec(ctx, "DELETE FROM sessions WHERE revoked_at IS NOT NULL AND revoked_at < now() - interval '30 days'")
}

// ---- progresso ------------------------------------------------------------------------------

type Progress struct {
	Type        string
	TMDBID      int
	Season      int
	Episode     int
	PositionSec int
	DurationSec int
	Completed   bool
	UpdatedAt   time.Time
}

func (s *Store) UpsertProgress(ctx context.Context, profileID int64, p Progress) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO watch_progress (profile_id, type, tmdb_id, season, episode, position_sec, duration_sec, completed, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
		ON CONFLICT (profile_id, type, tmdb_id, season, episode) DO UPDATE
		SET position_sec = EXCLUDED.position_sec, duration_sec = EXCLUDED.duration_sec,
		    completed = EXCLUDED.completed, updated_at = now()`,
		profileID, p.Type, p.TMDBID, p.Season, p.Episode, p.PositionSec, p.DurationSec, p.Completed)
	return err
}

func scanProgress(rows pgx.Rows) ([]Progress, error) {
	defer rows.Close()
	var out []Progress
	for rows.Next() {
		var p Progress
		if err := rows.Scan(&p.Type, &p.TMDBID, &p.Season, &p.Episode, &p.PositionSec, &p.DurationSec,
			&p.Completed, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

const progressCols = "type, tmdb_id, season, episode, position_sec, duration_sec, completed, updated_at"

// RecentProgress: as linhas mais recentes do perfil (qualquer título), da mais nova para a mais antiga.
func (s *Store) RecentProgress(ctx context.Context, profileID int64, limit int) ([]Progress, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT "+progressCols+" FROM watch_progress WHERE profile_id = $1 ORDER BY updated_at DESC LIMIT $2",
		profileID, limit)
	if err != nil {
		return nil, err
	}
	return scanProgress(rows)
}

func (s *Store) TitleProgress(ctx context.Context, profileID int64, typ string, tmdbID int) ([]Progress, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT "+progressCols+" FROM watch_progress WHERE profile_id = $1 AND type = $2 AND tmdb_id = $3 ORDER BY season, episode",
		profileID, typ, tmdbID)
	if err != nil {
		return nil, err
	}
	return scanProgress(rows)
}

// EpisodeProgress devolve nil se nunca foi assistido.
func (s *Store) EpisodeProgress(ctx context.Context, profileID int64, typ string, tmdbID, season, episode int) (*Progress, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT "+progressCols+" FROM watch_progress WHERE profile_id = $1 AND type = $2 AND tmdb_id = $3 AND season = $4 AND episode = $5",
		profileID, typ, tmdbID, season, episode)
	if err != nil {
		return nil, err
	}
	list, err := scanProgress(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) ClearProgress(ctx context.Context, profileID int64) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM watch_progress WHERE profile_id = $1", profileID)
	return err
}

func (s *Store) ClearTitleProgress(ctx context.Context, profileID int64, typ string, tmdbID int) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM watch_progress WHERE profile_id = $1 AND type = $2 AND tmdb_id = $3",
		profileID, typ, tmdbID)
	return err
}

// ---- minha lista ----------------------------------------------------------------------------

type ListEntry struct {
	Type    string
	TMDBID  int
	AddedAt time.Time
}

func (s *Store) ListMy(ctx context.Context, profileID int64) ([]ListEntry, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT type, tmdb_id, added_at FROM my_list WHERE profile_id = $1 ORDER BY added_at DESC LIMIT 500", profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ListEntry
	for rows.Next() {
		var e ListEntry
		if err := rows.Scan(&e.Type, &e.TMDBID, &e.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) AddToList(ctx context.Context, profileID int64, typ string, tmdbID int) error {
	_, err := s.pool.Exec(ctx,
		"INSERT INTO my_list (profile_id, type, tmdb_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
		profileID, typ, tmdbID)
	return err
}

func (s *Store) RemoveFromList(ctx context.Context, profileID int64, typ string, tmdbID int) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM my_list WHERE profile_id = $1 AND type = $2 AND tmdb_id = $3",
		profileID, typ, tmdbID)
	return err
}

// ---- versão escolhida -----------------------------------------------------------------------

// Chosen é a fonte escolhida pelo usuário. Filme: season = 0. Série: vale para a temporada inteira.
// InfoHash e Magnet são internos e NUNCA vão para o cliente.
type Chosen struct {
	InfoHash   string
	Magnet     string
	Quality    string
	AudioLangs string // separados por vírgula
	FileIndex  *int
}

// GetChosen devolve nil se não há escolha salva.
func (s *Store) GetChosen(ctx context.Context, profileID int64, typ string, tmdbID, season int) (*Chosen, error) {
	var c Chosen
	err := s.pool.QueryRow(ctx, `
		SELECT infohash, magnet, quality, audio_langs, file_index FROM chosen_source
		WHERE profile_id = $1 AND type = $2 AND tmdb_id = $3 AND season = $4`,
		profileID, typ, tmdbID, season).Scan(&c.InfoHash, &c.Magnet, &c.Quality, &c.AudioLangs, &c.FileIndex)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) SetChosen(ctx context.Context, profileID int64, typ string, tmdbID, season int, c Chosen) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO chosen_source (profile_id, type, tmdb_id, season, infohash, magnet, quality, audio_langs, file_index, verified_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULL, now())
		ON CONFLICT (profile_id, type, tmdb_id, season) DO UPDATE
		SET infohash = EXCLUDED.infohash, magnet = EXCLUDED.magnet, quality = EXCLUDED.quality,
		    audio_langs = EXCLUDED.audio_langs, file_index = EXCLUDED.file_index, verified_at = NULL, updated_at = now()`,
		profileID, typ, tmdbID, season, c.InfoHash, c.Magnet, c.Quality, c.AudioLangs, c.FileIndex)
	return err
}

// MarkChosenVerified registra que a fonte salva funcionou agora (e o arquivo usado, para filmes).
func (s *Store) MarkChosenVerified(ctx context.Context, profileID int64, typ string, tmdbID, season int, fileIndex *int) {
	_, _ = s.pool.Exec(ctx, `
		UPDATE chosen_source SET verified_at = now(), file_index = COALESCE($5, file_index)
		WHERE profile_id = $1 AND type = $2 AND tmdb_id = $3 AND season = $4`,
		profileID, typ, tmdbID, season, fileIndex)
}

func (s *Store) DeleteChosen(ctx context.Context, profileID int64, typ string, tmdbID, season int) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM chosen_source WHERE profile_id = $1 AND type = $2 AND tmdb_id = $3 AND season = $4",
		profileID, typ, tmdbID, season)
	return err
}

// ---- sincronia da legenda -------------------------------------------------------------------

// GetOffset devolve 0 se não há ajuste salvo.
func (s *Store) GetOffset(ctx context.Context, profileID int64, typ string, tmdbID, season, episode int) (int, error) {
	var ms int
	err := s.pool.QueryRow(ctx, `
		SELECT offset_ms FROM subtitle_offset
		WHERE profile_id = $1 AND type = $2 AND tmdb_id = $3 AND season = $4 AND episode = $5`,
		profileID, typ, tmdbID, season, episode).Scan(&ms)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return ms, err
}

func (s *Store) SetOffset(ctx context.Context, profileID int64, typ string, tmdbID, season, episode, ms int) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO subtitle_offset (profile_id, type, tmdb_id, season, episode, offset_ms, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (profile_id, type, tmdb_id, season, episode) DO UPDATE
		SET offset_ms = EXCLUDED.offset_ms, updated_at = now()`,
		profileID, typ, tmdbID, season, episode, ms)
	return err
}
