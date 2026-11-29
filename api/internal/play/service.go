package play

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"p4stream/api/internal/catalog"
	"p4stream/api/internal/db"
	"p4stream/api/internal/sources"
	"p4stream/api/internal/streamurl"
	"p4stream/api/internal/subtitles"
)

var (
	ErrJobNotFound         = errors.New("reprodução não encontrada")
	ErrNotReady            = errors.New("a reprodução ainda não está pronta")
	ErrTrackNotFound       = errors.New("legenda não encontrada")
	ErrSubtitleUnavailable = errors.New("a legenda ainda não pode ser preparada")
	ErrSearchDown          = errors.New("a busca de versões está fora do ar")
)

// Valores iniciais, a validar com uso real (plan.md, 11.3: "tempo razoável" ainda a definir).
const (
	maxAttempts    = 4                // fontes tentadas por reprodução (em rodadas de raceWidth)
	raceWidth      = 2                // fontes tentadas ao mesmo tempo
	addTimeout     = 40 * time.Second // metadados do magnet (o streamer espera INFO_WAIT_SEC, padrão 25 s)
	verifyTimeout  = 70 * time.Second // primeiros bytes do arquivo num torrent frio
	probeWait      = 20 * time.Second // espera pelo ffprobe (áudio real do arquivo) antes de liberar
	jobTimeout     = 8 * time.Minute  // teto de uma reprodução inteira
	jobIdleTimeout = 45 * time.Minute // sem ninguém consultando: a reprodução é descartada
	maxJobsProfile = 4
)

// Mensagens humanas (nunca detalhes técnicos).
const (
	msgSearching  = "Procurando a melhor versão…"
	msgPreparing  = "Preparando…"
	msgAlmost     = "Quase lá…"
	msgRetry      = "Tentando outra versão…"
	msgReady      = "Pronto."
	msgConfirm    = "Este arquivo parece incomum. Reproduzir mesmo assim?"
	msgNoSources  = "Não encontramos nenhuma versão disponível deste título."
	msgSearchDown = "A busca de versões está fora do ar agora. Tente de novo em instantes."
	msgAllFailed  = "Não conseguimos reproduzir este título agora. Tente de novo ou escolha outra versão."
	msgNoCatalog  = "Não conseguimos carregar as informações deste título agora. Tente de novo em instantes."
	msgUnexpected = "Algo deu errado ao preparar a reprodução. Tente de novo."
)

// MediaRef identifica o que se quer ver. Filme: Season/Episode = 0.
type MediaRef struct {
	Type    string // "movie" ou "tv"
	ID      int    // id do TMDB
	Season  int
	Episode int
}

// chosenSeason: a escolha de versão vale para o filme (0) ou para a TEMPORADA inteira.
func (r MediaRef) chosenSeason() int {
	if r.Type == "tv" {
		return r.Season
	}
	return 0
}

// Candidate é uma fonte candidata. Pack: veio da busca por temporada (vários episódios no torrent).
type Candidate struct {
	sources.Source
	Pack bool
}

type Deps struct {
	Store     *db.Store
	Catalog   *catalog.Client
	Agg       *sources.Aggregator
	Providers int // quantos provedores de fontes estão registrados
	Streamer  *StreamerClient
	Subs      *subtitles.OpenSubtitles // nil = legendas online desligadas
	Secret    []byte
	TTL       time.Duration // validade das URLs assinadas
	Log       *slog.Logger
}

type Service struct {
	Deps
	mu         sync.Mutex
	jobs       map[string]*job
	searchDown atomic.Bool

	xmu    sync.Mutex     // serializa downloads de legendas externas (gastam cota)
	xcache map[int][]byte // file_id do OpenSubtitles -> .srt já baixado (1 download por legenda)
}

func NewService(d Deps) *Service {
	s := &Service{Deps: d, jobs: map[string]*job{}, xcache: map[int][]byte{}}
	s.searchDown.Store(d.Providers == 0)
	return s
}

// SearchOK diz se a busca de fontes parece funcionar (para /api/status): há provedores e a última
// busca não falhou em todos eles.
func (s *Service) SearchOK() bool { return !s.searchDown.Load() }

// SourceID é o identificador OPACO de uma fonte para o cliente: HMAC do infohash. Não revela o
// infohash e não precisa de tabela; para resolver, procura-se na lista (cache do agregador).
func (s *Service) SourceID(infoHash string) string {
	m := hmac.New(sha256.New, s.Secret)
	m.Write([]byte("src|" + infoHash))
	return hex.EncodeToString(m.Sum(nil))[:24]
}

// ---- busca e ranking ------------------------------------------------------------------------

func hasLatin(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}

// searchTitles: os nomes de release costumam usar o título original (em alfabeto latino); o título
// em português entra como alternativo (releases dubladas brasileiras costumam usá-lo).
func searchTitles(d *catalog.Detail) (string, []string) {
	primary, alt := d.OriginalTitle, d.Title
	if strings.TrimSpace(primary) == "" || !hasLatin(primary) {
		primary, alt = d.Title, d.OriginalTitle
	}
	var alts []string
	if strings.TrimSpace(alt) != "" && !strings.EqualFold(alt, primary) {
		alts = []string{alt}
	}
	return primary, alts
}

func preferredLangs(audio string) []string {
	if audio == "en" {
		return []string{"en", "pt-br"}
	}
	return []string{"pt-br", "en"}
}

func buildQuery(d *catalog.Detail, ref MediaRef, prefs db.Prefs, hint string, episode int) sources.Query {
	title, alts := searchTitles(d)
	q := sources.Query{
		TMDBID: ref.ID, IMDbID: d.IMDbID, Type: "movie", Title: title, AltTitles: alts,
		AudioHint: hint, PreferredLangs: preferredLangs(prefs.AudioLang),
	}
	if d.Year != nil {
		q.Year = *d.Year
	}
	if ref.Type == "tv" {
		q.Type = "series"
		q.Season = ref.Season
		q.Episode = episode
	}
	return q
}

func (s *Service) runQuery(ctx context.Context, q sources.Query, pack bool) []Candidate {
	res := s.Agg.Search(ctx, q)
	if ctx.Err() == nil {
		s.searchDown.Store(len(res.Errors) >= s.Providers)
	}
	out := make([]Candidate, 0, len(res.Sources))
	for _, src := range res.Sources {
		if src.Risk == sources.RiskBlocked { // bloqueadas nunca são listadas nem tocadas
			continue
		}
		out = append(out, Candidate{Source: src, Pack: pack})
	}
	return out
}

func mergeCands(lists ...[]Candidate) []Candidate {
	seen := map[string]bool{}
	var out []Candidate
	for _, l := range lists {
		for _, c := range l {
			if !seen[c.InfoHash] {
				seen[c.InfoHash] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// search consulta as fontes (episódio avulso e pack da temporada, em paralelo, para séries),
// acrescenta o idioma alternativo quando não há áudio no idioma preferido e devolve a lista
// ranqueada pelas preferências do perfil.
func (s *Service) search(ctx context.Context, d *catalog.Detail, ref MediaRef, prefs db.Prefs) []Candidate {
	run := func(hint string) []Candidate {
		type task struct {
			q    sources.Query
			pack bool
		}
		var tasks []task
		if ref.Type == "tv" {
			if ref.Episode > 0 {
				tasks = append(tasks, task{buildQuery(d, ref, prefs, hint, ref.Episode), false})
			}
			tasks = append(tasks, task{buildQuery(d, ref, prefs, hint, 0), true})
		} else {
			tasks = append(tasks, task{buildQuery(d, ref, prefs, hint, 0), false})
		}
		results := make([][]Candidate, len(tasks))
		var wg sync.WaitGroup
		for i, t := range tasks {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i] = s.runQuery(ctx, t.q, t.pack)
			}()
		}
		wg.Wait()
		return mergeCands(results...)
	}

	list := run(prefs.AudioLang)
	// Sem nenhuma fonte no idioma preferido: busca também sem "dublado" (o texto da busca muda).
	if prefs.AudioLang == "pt-br" && ctx.Err() == nil && !anyHasLang(list, "pt-br") {
		list = mergeCands(list, run("en"))
	}
	rp := RankPrefs{Audio: prefs.AudioLang, Quality: prefs.Quality}
	sort.SliceStable(list, func(i, j int) bool { return lessSource(list[i].Source, list[j].Source, rp) })
	return list
}

func anyHasLang(list []Candidate, lang string) bool {
	for _, c := range list {
		if hasLang(c.Source, lang) {
			return true
		}
	}
	return false
}

// preferPacks: na lista de versões de uma série, a escolha vale para a temporada toda, então só
// packs fazem sentido; sem nenhum pack, mostra as versões do episódio.
func preferPacks(list []Candidate) []Candidate {
	var packs []Candidate
	for _, c := range list {
		if c.Pack {
			packs = append(packs, c)
		}
	}
	if len(packs) > 0 {
		return packs
	}
	return list
}

// ---- versões --------------------------------------------------------------------------------

// Version é uma versão para o usuário escolher: só os campos do contrato, nada de infohash,
// nome de release ou contagem de seeds.
type Version struct {
	ID            string  `json:"id"`
	Quality       string  `json:"quality"`
	Audio         string  `json:"audio"`
	AudioProbable bool    `json:"audio_probable"`
	SizeBytes     int64   `json:"size_bytes"`
	Availability  string  `json:"availability"`
	Recommended   bool    `json:"recommended"`
	Warning       *string `json:"warning"`
}

type VersionsResult struct {
	ChosenID *string   `json:"chosen_id"`
	Versions []Version `json:"versions"`
}

const maxVersions = 30

// Versions lista as versões encontradas (a mesma busca, com cache, do "Assistir").
func (s *Service) Versions(ctx context.Context, profileID int64, prefs db.Prefs, ref MediaRef) (*VersionsResult, error) {
	d, err := s.Catalog.Detail(ctx, ref.Type, ref.ID)
	if err != nil {
		return nil, err
	}
	list := s.search(ctx, d, ref, prefs)
	if ref.Type == "tv" {
		list = preferPacks(list)
	}
	if len(list) == 0 && !s.SearchOK() {
		return nil, ErrSearchDown
	}
	if len(list) > maxVersions {
		list = list[:maxVersions]
	}
	res := &VersionsResult{Versions: make([]Version, 0, len(list))}
	for i, c := range list {
		v := Version{
			ID: s.SourceID(c.InfoHash), Quality: string(c.Quality), Audio: AudioKind(c.Source),
			AudioProbable: c.LangInferred, SizeBytes: c.SizeBytes, Availability: Availability(c.Seeds),
			Recommended: i == 0 && c.Risk == sources.RiskOK,
		}
		if c.Risk == sources.RiskSuspect {
			w := "unusual"
			v.Warning = &w
		}
		res.Versions = append(res.Versions, v)
	}
	if ch, err := s.Store.GetChosen(ctx, profileID, ref.Type, ref.ID, ref.chosenSeason()); err == nil && ch != nil {
		id := s.SourceID(ch.InfoHash)
		res.ChosenID = &id
	}
	return res, nil
}

// SetChosen grava a versão escolhida (filme ou temporada inteira). A fonte é procurada na lista
// atual pelo id opaco.
func (s *Service) SetChosen(ctx context.Context, profileID int64, prefs db.Prefs, ref MediaRef, sourceID string) error {
	d, err := s.Catalog.Detail(ctx, ref.Type, ref.ID)
	if err != nil {
		return err
	}
	for _, c := range s.search(ctx, d, ref, prefs) {
		if s.SourceID(c.InfoHash) != sourceID {
			continue
		}
		return s.Store.SetChosen(ctx, profileID, ref.Type, ref.ID, ref.chosenSeason(), db.Chosen{
			InfoHash: c.InfoHash, Magnet: c.Magnet, Quality: string(c.Quality),
			AudioLangs: strings.Join(c.AudioLangs, ","),
		})
	}
	return db.ErrNotFound
}

// ---- reprodução (jobs em memória) -----------------------------------------------------------

type Request struct {
	Ref            MediaRef
	SourceID       string
	ConfirmSuspect bool
}

type readyState struct {
	ih          string
	file        int
	versionID   string
	positionSec int
	durationSec int
	audioLabel  string
	defaultSub  string
	tracks      []SubOption
	ref         MediaRef
	compat      bool // áudio precisa ser convertido pelo streamer (AC3/DTS ou outra faixa)
	audioIdx    int  // índice da faixa de áudio no arquivo (usado no modo compat)
}

type job struct {
	id        string
	profileID int64
	prefs     db.Prefs
	req       Request
	created   time.Time
	cancel    context.CancelFunc

	mu          sync.Mutex
	status      string
	message     string
	notice      *string
	ready       *readyState
	touched     time.Time
	prepared    bool        // alguma legenda embutida foi pedida
	embState    *SubsStatus // último estado conhecido da extração
	lastRefresh time.Time
}

func (j *job) set(status, msg string) {
	j.mu.Lock()
	j.status, j.message = status, msg
	j.mu.Unlock()
}

func (j *job) setReady(rs *readyState, notice *string) {
	j.mu.Lock()
	j.status, j.message, j.ready, j.notice = "ready", msgReady, rs, notice
	j.mu.Unlock()
}

// Start cria a reprodução e a executa em segundo plano. Devolve o play_id.
func (s *Service) Start(profileID int64, prefs db.Prefs, req Request) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)

	ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
	j := &job{id: id, profileID: profileID, prefs: prefs, req: req, created: time.Now(), cancel: cancel,
		status: "searching", message: msgSearching, touched: time.Now()}

	s.mu.Lock()
	// no máximo maxJobsProfile por perfil: descarta as mais antigas
	var mine []*job
	for _, o := range s.jobs {
		if o.profileID == profileID {
			mine = append(mine, o)
		}
	}
	if len(mine) >= maxJobsProfile {
		sort.Slice(mine, func(a, b int) bool { return mine[a].created.Before(mine[b].created) })
		for _, o := range mine[:len(mine)-maxJobsProfile+1] {
			o.cancel()
			delete(s.jobs, o.id)
		}
	}
	s.jobs[id] = j
	s.mu.Unlock()

	go func() {
		defer cancel()
		s.run(ctx, j)
	}()
	return id
}

func (s *Service) getJob(id string, profileID int64) *job {
	s.mu.Lock()
	j := s.jobs[id]
	s.mu.Unlock()
	if j == nil || j.profileID != profileID {
		return nil
	}
	j.mu.Lock()
	j.touched = time.Now()
	j.mu.Unlock()
	return j
}

// Cancel encerra o trabalho. O cache do streamer segue a limpeza por ociosidade.
func (s *Service) Cancel(id string, profileID int64) bool {
	j := s.getJob(id, profileID)
	if j == nil {
		return false
	}
	j.cancel()
	s.mu.Lock()
	delete(s.jobs, id)
	s.mu.Unlock()
	return true
}

// Janitor descarta reproduções que ninguém consulta mais.
func (s *Service) Janitor(ctx context.Context) {
	tk := time.NewTicker(time.Minute)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
		s.mu.Lock()
		for id, j := range s.jobs {
			j.mu.Lock()
			idle := time.Since(j.touched)
			j.mu.Unlock()
			if idle > jobIdleTimeout {
				j.cancel()
				delete(s.jobs, id)
			}
		}
		s.mu.Unlock()
	}
}

// ---- execução -------------------------------------------------------------------------------

type outcome int

const (
	outOK outcome = iota
	outFail
	outSuspect
)

func (s *Service) run(ctx context.Context, j *job) {
	defer func() {
		if r := recover(); r != nil {
			s.Log.Error("pânico ao preparar a reprodução", "pânico", fmt.Sprint(r))
			j.set("failed", msgUnexpected)
		}
	}()
	ref := j.req.Ref

	d, err := s.Catalog.Detail(ctx, ref.Type, ref.ID)
	if err != nil {
		if ctx.Err() == nil {
			s.Log.Warn("catálogo indisponível ao reproduzir", "erro", err.Error())
			j.set("failed", msgNoCatalog)
		}
		return
	}

	tried := map[string]bool{}
	var queue []Candidate
	searched := false
	sawSuspect := false
	var chosen *db.Chosen

	doSearch := func() {
		j.set("searching", msgSearching)
		queue = append(queue, s.search(ctx, d, ref, j.prefs)...)
		searched = true
	}

	switch {
	case j.req.SourceID != "":
		// escolha explícita nesta chamada: ela vem primeiro; o resto do ranking serve de reserva
		doSearch()
		for i, c := range queue {
			if s.SourceID(c.InfoHash) == j.req.SourceID {
				if c.Risk == sources.RiskSuspect && !j.req.ConfirmSuspect {
					j.set("needs_confirmation", msgConfirm)
					return
				}
				queue = append([]Candidate{c}, append(append([]Candidate{}, queue[:i]...), queue[i+1:]...)...)
				break
			}
		}
	default:
		if ch, err := s.Store.GetChosen(ctx, j.profileID, ref.Type, ref.ID, ref.chosenSeason()); err == nil && ch != nil {
			chosen = ch
			queue = append(queue, candidateFromChosen(ch, ref))
		}
	}

	// nextCand tira da fila a próxima fonte ainda não tentada; busca quando a fila acaba.
	nextCand := func() (Candidate, bool) {
		for {
			if len(queue) == 0 && !searched {
				doSearch()
			}
			for len(queue) > 0 {
				c := queue[0]
				queue = queue[1:]
				if tried[c.InfoHash] {
					continue
				}
				if c.Risk == sources.RiskSuspect && !j.req.ConfirmSuspect {
					sawSuspect = true
					tried[c.InfoHash] = true
					continue
				}
				return c, true
			}
			if searched {
				return Candidate{}, false
			}
		}
	}

	// As fontes são tentadas em rodadas de até raceWidth ao mesmo tempo: a primeira que ficar pronta
	// vence e as outras são descartadas. Fonte morta (sem peers) custa o tempo de espera uma vez,
	// e não uma por fonte. Escolha explícita do usuário ou fonte salva vão sozinhas na 1ª rodada.
	attempts := 0
	for attempts < maxAttempts && ctx.Err() == nil {
		width := raceWidth
		if attempts == 0 && (chosen != nil || j.req.SourceID != "") {
			width = 1
		}
		var batch []Candidate
		for len(batch) < width && attempts+len(batch) < maxAttempts {
			c, ok := nextCand()
			if !ok {
				break
			}
			tried[c.InfoHash] = true
			batch = append(batch, c)
		}
		if len(batch) == 0 {
			break
		}
		if attempts == 0 {
			j.set("connecting", msgPreparing)
		} else {
			j.set("connecting", msgRetry)
		}
		attempts += len(batch)
		win, suspect := s.race(ctx, batch, func(rctx context.Context, c Candidate) (*readyState, *string, outcome) {
			var cf *int
			if chosen != nil && chosen.InfoHash == c.InfoHash {
				cf = chosen.FileIndex
			}
			return s.attempt(rctx, j, d, ref, c, cf)
		})
		if suspect {
			sawSuspect = true
		}
		if win != nil {
			if chosen != nil && chosen.InfoHash == win.cand.InfoHash {
				var fi *int
				if ref.Type == "movie" {
					f := win.rs.file
					fi = &f
				}
				s.Store.MarkChosenVerified(ctx, j.profileID, ref.Type, ref.ID, ref.chosenSeason(), fi)
			}
			j.setReady(win.rs, win.notice)
			return
		}
	}
	if ctx.Err() != nil {
		return // cancelada (DELETE) ou estourou o teto: ninguém mais espera
	}
	switch {
	case sawSuspect && !j.req.ConfirmSuspect:
		j.set("needs_confirmation", msgConfirm)
	case len(tried) == 0 && !s.SearchOK():
		j.set("failed", msgSearchDown)
	case len(tried) == 0:
		j.set("failed", msgNoSources)
	default:
		j.set("failed", msgAllFailed)
	}
}

func candidateFromChosen(ch *db.Chosen, ref MediaRef) Candidate {
	var langs []string
	for _, l := range strings.Split(ch.AudioLangs, ",") {
		if l = strings.TrimSpace(l); l != "" {
			langs = append(langs, l)
		}
	}
	return Candidate{
		Source: sources.Source{InfoHash: ch.InfoHash, Magnet: ch.Magnet, Quality: sources.Quality(ch.Quality),
			AudioLangs: langs, Risk: sources.RiskOK},
		Pack: ref.Type == "tv",
	}
}

func torrentFiles(add *AddResult) []TorrentFile {
	out := make([]TorrentFile, 0, len(add.Files))
	for _, f := range add.Files {
		out = append(out, TorrentFile{Index: f.Index, Path: f.Path, Size: f.Size, Video: f.Video})
	}
	return out
}

// attempt tenta uma fonte: adiciona no streamer, escolhe o arquivo, verifica e monta o estado pronto.
func (s *Service) attempt(ctx context.Context, j *job, d *catalog.Detail, ref MediaRef, c Candidate, chosenFile *int) (*readyState, *string, outcome) {
	actx, cancel := context.WithTimeout(ctx, addTimeout)
	add, err := s.Streamer.Add(actx, c.Magnet)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			s.Log.Info("fonte não respondeu", "motivo", shortErr(err))
		}
		return nil, nil, outFail
	}
	ih := add.InfoHash
	drop := func() {
		dctx, dc := context.WithTimeout(context.Background(), 5*time.Second)
		defer dc()
		s.Streamer.Drop(dctx, ih)
	}

	switch add.Safety.Level {
	case "blocked":
		s.Log.Info("fonte bloqueada pela verificação do streamer")
		return nil, nil, outFail // o streamer já removeu o torrent
	case "suspect":
		if !j.req.ConfirmSuspect {
			return nil, nil, outSuspect
		}
	}

	files := torrentFiles(add)
	var idx int
	var ok bool
	if ref.Type == "tv" {
		idx, ok = PickEpisodeFile(files, ref.Season, ref.Episode)
	} else {
		idx, ok = pickMovie(files, chosenFile)
	}
	if !ok {
		s.Log.Info("nenhum arquivo adequado no torrent")
		drop()
		return nil, nil, outFail
	}

	j.set("preparing", msgAlmost)
	vctx, vcancel := context.WithTimeout(ctx, verifyTimeout)
	rep, err := s.Streamer.Verify(vctx, ih, idx)
	vcancel()
	if err != nil || !rep.OK {
		if ctx.Err() == nil {
			s.Log.Info("arquivo reprovado ou sem leitura", "erro", shortErr(err))
			drop()
		}
		return nil, nil, outFail
	}
	rep = s.waitProbe(ctx, ih, idx, rep)
	if ctx.Err() != nil {
		return nil, nil, outFail
	}
	if !rep.OK {
		drop()
		return nil, nil, outFail
	}

	audio := audioLangsOf(rep, c.Source)
	var subFiles []SubFile
	for _, sf := range add.Subtitles {
		if subBelongs(sf.Path, ref, files) {
			subFiles = append(subFiles, SubFile{Index: sf.Index, Path: sf.Path, Lang: sf.Lang})
		}
	}
	var emb []SubEmbedded
	for _, st := range rep.Streams {
		if st.Type == "subtitle" && st.Convertible {
			emb = append(emb, SubEmbedded{Index: st.Index, Lang: st.Lang, Title: st.Title})
		}
	}
	ext := s.externalSubs(ctx, ref, j.prefs, subFiles)
	opts := BuildSubOptions(subFiles, emb, ext...)

	rs := &readyState{ih: ih, file: idx, versionID: s.SourceID(c.InfoHash), audioLabel: audioLabel(audio), tracks: opts, ref: ref}
	if aIdx, aLang, compat := pickAudio(rep, j.prefs.AudioLang); compat {
		rs.compat, rs.audioIdx = true, aIdx
		if aLang != "" {
			rs.audioLabel = LangLabel(aLang)
		}
		s.Log.Info("áudio incompatível com o navegador: modo compat", "faixa", aIdx)
	}
	var picked *SubOption
	if j.prefs.AutoSubtitle {
		picked, _ = AutoPickSubtitle(audio, opts, CanonLang(j.prefs.SubtitleLang))
		if picked != nil {
			rs.defaultSub = picked.ID
		}
	}

	season, episode := 0, 0
	if ref.Type == "tv" {
		season, episode = ref.Season, ref.Episode
	}
	if p, err := s.Store.EpisodeProgress(ctx, j.profileID, ref.Type, ref.ID, season, episode); err == nil && p != nil {
		if !p.Completed {
			rs.positionSec = p.PositionSec
		}
		rs.durationSec = p.DurationSec
	}
	if rep.Duration > 0 {
		rs.durationSec = int(rep.Duration)
	}
	return rs, languageNotice(j.prefs.AudioLang, audio, picked), outOK
}

func pickMovie(files []TorrentFile, saved *int) (int, bool) {
	if saved != nil {
		for _, f := range files {
			if f.Index == *saved && f.Video {
				return f.Index, true
			}
		}
	}
	return PickMovieFile(files)
}

// subBelongs: em pack, só as legendas do episódio escolhido interessam.
func subBelongs(subPath string, ref MediaRef, files []TorrentFile) bool {
	if ref.Type != "tv" {
		return true
	}
	if m, ok := parseEpisodeMark(subPath); ok {
		return m.season == ref.Season && ref.Episode >= m.first && ref.Episode <= m.last
	}
	return len(videosOf(files)) == 1
}

// waitProbe espera (até probeWait) o ffprobe do streamer terminar: o áudio REAL do arquivo decide a
// legenda automática. Se não terminar, segue com o que há (a decisão cai no idioma deduzido do nome).
func (s *Service) waitProbe(ctx context.Context, ih string, idx int, rep *Report) *Report {
	deadline := time.Now().Add(probeWait)
	for rep.ProbePending && rep.OK && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return rep
		case <-time.After(time.Second):
		}
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		r, err := s.Streamer.Verify(pctx, ih, idx)
		cancel()
		if err == nil {
			rep = r
		}
	}
	return rep
}

func shortErr(err error) string {
	if err == nil {
		return ""
	}
	m := err.Error()
	if len(m) > 160 {
		m = m[:160] + "…"
	}
	return m
}

// audioLangsOf: idiomas (canônicos) do áudio REAL do arquivo; sem tag nas faixas, usa o idioma
// declarado (não inferido) pela fonte.
func audioLangsOf(rep *Report, src sources.Source) []string {
	seen := map[string]bool{}
	var out []string
	add := func(l string) {
		if c := CanonLang(l); c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, st := range rep.Streams {
		if st.Type == "audio" {
			add(st.Lang)
		}
	}
	if len(out) == 0 && !src.LangInferred {
		for _, l := range src.AudioLangs {
			add(l)
		}
	}
	return out
}

// audioLabel: "Português", "Português e Inglês", "Português, Inglês e Espanhol".
func audioLabel(audio []string) string {
	if len(audio) == 0 {
		return "Áudio original"
	}
	names := make([]string, len(audio))
	for i, a := range audio {
		names[i] = LangLabel(a)
	}
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1]
}

// languageNotice avisa quando o áudio pedido não existe no arquivo escolhido (plano, 11.3).
func languageNotice(prefAudio string, audio []string, sub *SubOption) *string {
	if len(audio) == 0 {
		return nil
	}
	want := "pt"
	if prefAudio == "en" {
		want = "en"
	}
	for _, a := range audio {
		if CanonLang(a) == want {
			return nil
		}
	}
	var msg string
	if want == "pt" {
		how := "com o áudio original"
		if len(audio) == 1 {
			how = "em " + strings.ToLower(LangLabel(audio[0]))
		}
		msg = "Não achamos versão dublada em português; reproduzindo " + how
		if sub != nil && sub.Lang == "pt" {
			msg += " com legenda em português"
		}
		msg += "."
	} else {
		msg = "Não achamos versão com áudio em inglês; reproduzindo com o áudio original."
	}
	return &msg
}

// ---- consulta do estado ---------------------------------------------------------------------

type SubtitleTrackView struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Lang        string  `json:"lang"`
	Source      string  `json:"source"` // "file" ou "embedded"
	Ready       bool    `json:"ready"`
	ProgressPct int     `json:"progress_pct"`
	URL         *string `json:"url"`
}

// ReadyView só aparece quando status = "ready".
type ReadyView struct {
	StreamURL         string              `json:"stream_url"`
	ExpiresAt         string              `json:"expires_at"` // RFC 3339, UTC
	ExpiresAtUnix     int64               `json:"expires_at_unix"`
	VersionID         string              `json:"version_id"`
	PositionSec       int                 `json:"position_sec"`
	DurationSec       int                 `json:"duration_sec"`
	AudioLabel        string              `json:"audio_label"`
	Compat            bool                `json:"compat"` // o player busca por tempo (&start=) em vez de Range
	SubtitleTracks    []SubtitleTrackView `json:"subtitle_tracks"`
	DefaultSubtitleID *string             `json:"default_subtitle_id"`
}

type StatusView struct {
	Status  string  `json:"status"`
	Message string  `json:"message"`
	Notice  *string `json:"notice"`
	*ReadyView
}

// Status devolve o estado atual e renova a assinatura das URLs (cada GET renova).
func (s *Service) Status(ctx context.Context, id string, profileID int64) (*StatusView, error) {
	j := s.getJob(id, profileID)
	if j == nil {
		return nil, ErrJobNotFound
	}
	j.mu.Lock()
	v := &StatusView{Status: j.status, Message: j.message, Notice: j.notice}
	rd := j.ready
	embState := j.embState
	refresh := rd != nil && j.prepared && time.Since(j.lastRefresh) > time.Second
	if refresh {
		j.lastRefresh = time.Now()
	}
	j.mu.Unlock()
	if rd == nil {
		return v, nil
	}

	if refresh {
		rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		st, err := s.Streamer.SubsStatus(rctx, rd.ih, rd.file)
		cancel()
		if err == nil {
			j.mu.Lock()
			j.embState = st
			j.mu.Unlock()
			embState = st
		}
	}

	exp := time.Now().Add(s.TTL)
	rv := &ReadyView{
		StreamURL: streamurl.Stream(s.Secret, rd.ih, rd.file, exp), ExpiresAt: exp.UTC().Format(time.RFC3339),
		ExpiresAtUnix: exp.Unix(), VersionID: rd.versionID, PositionSec: rd.positionSec, DurationSec: rd.durationSec,
		AudioLabel: rd.audioLabel, Compat: rd.compat, SubtitleTracks: make([]SubtitleTrackView, 0, len(rd.tracks)),
	}
	if rd.compat {
		rv.StreamURL = compatQuery(rv.StreamURL, rd.audioIdx)
	}
	if rd.defaultSub != "" {
		d := rd.defaultSub
		rv.DefaultSubtitleID = &d
	}
	for _, o := range rd.tracks {
		t := SubtitleTrackView{ID: o.ID, Label: o.Label, Lang: o.Lang, Source: o.Kind}
		switch o.Kind {
		case "file":
			t.Ready, t.ProgressPct = true, 100
			u := streamurl.Subs(s.Secret, rd.ih, o.Index, -1, exp)
			t.URL = &u
		case "external":
			t.Ready, t.ProgressPct = true, 100
			u := xsubsURL(s.Secret, id, o.ID, exp)
			t.URL = &u
		default:
			if embState != nil {
				for _, tr := range embState.Tracks {
					if tr.Index == o.Index && tr.Ready {
						t.Ready = true
					}
				}
				switch {
				case t.Ready:
					t.ProgressPct = 100
				case embState.State == "running":
					t.ProgressPct = clampPct(embState.ProgressPct)
				}
			}
			if t.Ready {
				u := streamurl.Subs(s.Secret, rd.ih, rd.file, o.Index, exp)
				t.URL = &u
			}
		}
		rv.SubtitleTracks = append(rv.SubtitleTracks, t)
	}
	v.ReadyView = rv
	return v, nil
}

func clampPct(n int) int {
	if n < 0 {
		return 0
	}
	if n > 99 {
		return 99 // 100 só quando a faixa está pronta
	}
	return n
}

// PrepareSubtitle inicia a extração de uma legenda embutida (baixa o arquivo todo: plano, 10.8).
func (s *Service) PrepareSubtitle(ctx context.Context, id string, profileID int64, trackID string) error {
	j := s.getJob(id, profileID)
	if j == nil {
		return ErrJobNotFound
	}
	j.mu.Lock()
	rd := j.ready
	j.mu.Unlock()
	if rd == nil {
		return ErrNotReady
	}
	var opt *SubOption
	for i := range rd.tracks {
		if rd.tracks[i].ID == trackID {
			opt = &rd.tracks[i]
			break
		}
	}
	if opt == nil {
		return ErrTrackNotFound
	}
	if opt.Kind == "file" || opt.Kind == "external" {
		return nil // já está pronta
	}
	sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	st, err := s.Streamer.SubsStart(sctx, rd.ih, rd.file)
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) && (se.Code == 409 || se.Code == 429) {
			return ErrSubtitleUnavailable
		}
		return err
	}
	j.mu.Lock()
	j.prepared = true
	j.embState = st
	j.lastRefresh = time.Now()
	j.mu.Unlock()
	return nil
}
