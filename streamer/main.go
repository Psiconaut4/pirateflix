// Spike do streamer P4 STREAM.
//
// Objetivo: validar anacrolix/torrent + http.ServeContent como motor de streaming
// (ver plan.md, Fase 1). Não é o serviço final: sem autenticação, sem URL assinada,
// sem ffmpeg. Serve apenas para medir os critérios do spike.
package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

//go:embed web/index.html
var webFS embed.FS

type config struct {
	addr      string        // endereço HTTP
	dataDir   string        // cache temporário em disco
	p2pPort   int           // porta BitTorrent (TCP/UDP)
	idleTTL   time.Duration // tempo ocioso até remover torrent + arquivos
	readahead int64         // bytes priorizados à frente da posição de leitura
	infoWait  time.Duration // tempo máximo esperando metadados do magnet
	ffmpeg    string        // binário do ffmpeg (conversão de legendas)
	ffprobe   string        // binário do ffprobe (verificação dos arquivos de vídeo)

	subsTimeout time.Duration // tempo máximo da extração de legendas embutidas (lê o arquivo todo)

	// streamSecret (STREAM_SECRET) é a chave HMAC das URLs assinadas de /stream e /subs (auth.go).
	// Vazia = modo dev, sem assinatura.
	streamSecret []byte
}

func loadConfig() config {
	return config{
		addr:      env("ADDR", "127.0.0.1:8080"),
		dataDir:   env("DATA_DIR", "./data"),
		p2pPort:   envInt("P2P_PORT", 42069),
		idleTTL:   time.Duration(envInt("IDLE_TTL_SEC", 600)) * time.Second,
		readahead: int64(envInt("READAHEAD_MB", 16)) << 20,
		infoWait:  time.Duration(envInt("INFO_WAIT_SEC", 25)) * time.Second,
		ffmpeg:    env("FFMPEG_PATH", "ffmpeg"),
		ffprobe:   env("FFPROBE_PATH", "ffprobe"),

		subsTimeout: time.Duration(envInt("SUBS_EXTRACT_TIMEOUT_MIN", 20)) * time.Minute,

		streamSecret: []byte(os.Getenv("STREAM_SECRET")),
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// session acompanha um torrent ativo e o último uso, para a limpeza por ociosidade.
type session struct {
	t          *torrent.Torrent
	ih         string
	added      time.Time
	lastAccess atomic.Int64 // unix nano
	active     atomic.Int32 // streams HTTP em andamento
	safety     safety       // veredito dos metadados do torrent (protegido por server.mu)

	vmu     sync.Mutex // protege reports
	reports map[int]*reportEntry

	jmu  sync.Mutex // protege jobs
	jobs map[int]*subJob

	// ctx é cancelado quando a sessão é removida: interrompe ffprobe e extrações em andamento.
	ctx    context.Context
	cancel context.CancelFunc
}

func (s *session) touch() { s.lastAccess.Store(time.Now().UnixNano()) }

type server struct {
	cfg      config
	cl       *torrent.Client
	mu       sync.Mutex
	sessions map[string]*session
	log      *slog.Logger

	// verifyToken (aleatório a cada início) autoriza o ffprobe interno a ler /stream sem repetir a
	// verificação que ele mesmo está executando.
	verifyToken string

	// subSem limita extrações de legendas embutidas simultâneas (cada uma baixa o arquivo todo).
	subSem chan struct{}

	// compatSem limita conversões de áudio simultâneas (ffmpeg, modo compat).
	compatSem chan struct{}
}

var hexHash = regexp.MustCompile(`^[0-9a-f]{40}$`)

func main() {
	cfg := loadConfig()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if err := os.MkdirAll(cfg.dataDir, 0o755); err != nil {
		log.Error("criando DATA_DIR", "err", err)
		os.Exit(1)
	}
	purgeDataDir(cfg.dataDir, log) // cache é temporário: começa sempre limpo

	tc := torrent.NewDefaultClientConfig()
	tc.ListenPort = cfg.p2pPort
	tc.Seed = false
	tc.DefaultStorage = storage.NewFileOpts(storage.NewFileClientOpts{
		ClientBaseDir: cfg.dataDir,
		// um diretório por infohash: facilita remover tudo ao final da sessão
		TorrentDirMaker: func(base string, _ *metainfo.Info, ih metainfo.Hash) string {
			return filepath.Join(base, ih.HexString())
		},
		PieceCompletion: storage.NewMapPieceCompletion(), // sem banco em disco; estado só em memória
		// Sem mmap: o consumo de RAM medido fica fiel (páginas mapeadas inflam o working set)
		// e no Windows o arquivo pode ser removido logo após o Drop.
		DisableMmap: true,
	})
	cl, err := torrent.NewClient(tc)
	if err != nil {
		log.Error("criando cliente torrent", "err", err)
		os.Exit(1)
	}

	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		log.Error("gerando token interno", "err", err)
		os.Exit(1)
	}
	s := &server{cfg: cfg, cl: cl, sessions: map[string]*session{}, log: log, verifyToken: hex.EncodeToString(tok),
		subSem: make(chan struct{}, 2), compatSem: make(chan struct{}, envInt("COMPAT_MAX", 3))}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /api/add", s.handleAdd)
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("POST /api/drop/{ih}", s.handleDrop)
	mux.HandleFunc("GET /stream/{ih}", s.handleStream)
	mux.HandleFunc("GET /subs/{ih}", s.handleSubs)
	mux.HandleFunc("GET /api/verify/{ih}", s.handleVerify)
	mux.HandleFunc("POST /api/subs/{ih}", s.handleSubsStart)
	mux.HandleFunc("GET /api/subs/{ih}", s.handleSubsStatus)

	srv := &http.Server{
		Addr:              cfg.addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second, // sem WriteTimeout: é streaming
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go s.janitor(ctx)

	if len(cfg.streamSecret) == 0 {
		log.Warn("STREAM_SECRET não definido: /stream e /subs SEM assinatura (modo de desenvolvimento; não use em produção)")
	}

	go func() {
		log.Info("streamer no ar", "addr", cfg.addr, "p2p_port", cfg.p2pPort,
			"idle_ttl", cfg.idleTTL, "readahead_mb", cfg.readahead>>20, "data_dir", cfg.dataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("encerrando")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
	s.dropAll()
	cl.Close()
	purgeDataDir(cfg.dataDir, log)
}

// purgeDataDir remove apenas subdiretórios com nome de infohash (40 hex), nunca outro conteúdo.
func purgeDataDir(dir string, log *slog.Logger) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && hexHash.MatchString(e.Name()) {
			if err := removeAllRetry(filepath.Join(dir, e.Name())); err != nil {
				log.Warn("limpando cache", "dir", e.Name(), "err", err)
			}
		}
	}
}

// removeAllRetry tenta algumas vezes: no Windows o handle pode demorar a ser liberado.
func removeAllRetry(path string) (err error) {
	for i := 0; i < 5; i++ {
		if err = os.RemoveAll(path); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

// ---- sessões -------------------------------------------------------------------------------

func (s *server) getSession(ih string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[ih]
}

func (s *server) dropSession(ih string, reason string) bool {
	s.mu.Lock()
	sess := s.sessions[ih]
	delete(s.sessions, ih)
	s.mu.Unlock()
	if sess == nil {
		return false
	}
	sess.cancel() // para ffprobe/ffmpeg desta sessão antes de apagar os arquivos
	sess.t.Drop()
	err := removeAllRetry(filepath.Join(s.cfg.dataDir, ih))
	s.log.Info("sessão removida", "ih", ih, "motivo", reason, "cleanup_err", err)
	return true
}

func (s *server) dropAll() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.sessions))
	for ih := range s.sessions {
		ids = append(ids, ih)
	}
	s.mu.Unlock()
	for _, ih := range ids {
		s.dropSession(ih, "shutdown")
	}
}

// janitor remove torrents sem streams ativos e ociosos há mais de idleTTL.
func (s *server) janitor(ctx context.Context) {
	every := s.cfg.idleTTL / 4
	if every > 15*time.Second {
		every = 15 * time.Second
	}
	if every < time.Second {
		every = time.Second
	}
	tk := time.NewTicker(every)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
		var expired []string
		s.mu.Lock()
		for ih, sess := range s.sessions {
			idle := time.Since(time.Unix(0, sess.lastAccess.Load()))
			if sess.active.Load() == 0 && idle > s.cfg.idleTTL {
				expired = append(expired, ih)
			}
		}
		s.mu.Unlock()
		for _, ih := range expired {
			s.dropSession(ih, "ocioso")
		}
	}
}

// ---- handlers ------------------------------------------------------------------------------

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/index.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

type fileInfo struct {
	Index int    `json:"index"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Video bool   `json:"video"`
}

var videoExt = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm",
	".mkv": "video/x-matroska", ".mov": "video/quicktime", ".avi": "video/x-msvideo", ".ts": "video/mp2t",
}

func videoMime(name string) (string, bool) {
	m, ok := videoExt[strings.ToLower(filepath.Ext(name))]
	return m, ok
}

// GET /api/add?magnet=...  -> adiciona o magnet, espera os metadados e lista os arquivos.
func (s *server) handleAdd(w http.ResponseWriter, r *http.Request) {
	magnet := r.URL.Query().Get("magnet")
	if !strings.HasPrefix(magnet, "magnet:?") {
		http.Error(w, "parâmetro magnet inválido", http.StatusBadRequest)
		return
	}
	start := time.Now()
	t, err := s.cl.AddMagnet(magnet)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ih := t.InfoHash().HexString()

	s.mu.Lock()
	sess, ok := s.sessions[ih]
	if !ok {
		sctx, scancel := context.WithCancel(context.Background())
		sess = &session{t: t, ih: ih, added: time.Now(), reports: map[int]*reportEntry{},
			jobs: map[int]*subJob{}, ctx: sctx, cancel: scancel}
		s.sessions[ih] = sess
	}
	sess.touch()
	s.mu.Unlock()

	// Marca como ativa enquanto espera os metadados, para o janitor não remover no meio.
	sess.active.Add(1)
	defer sess.active.Add(-1)

	select {
	case <-t.GotInfo():
	case <-time.After(s.cfg.infoWait):
		s.dropSession(ih, "timeout de metadados")
		http.Error(w, "timeout aguardando metadados do torrent", http.StatusGatewayTimeout)
		return
	case <-r.Context().Done():
		s.dropSession(ih, "cliente desistiu")
		return
	}
	sess.touch()

	files := t.Files()
	out := make([]fileInfo, 0, len(files))
	best, bestSize := -1, int64(-1)
	for i, f := range files {
		_, isVid := videoMime(f.DisplayPath())
		out = append(out, fileInfo{Index: i, Path: f.DisplayPath(), Size: f.Length(), Video: isVid})
		if isVid && f.Length() > bestSize {
			best, bestSize = i, f.Length()
		}
	}
	// Verificação pelos METADADOS: nenhum conteúdo do torrent foi baixado até aqui.
	sf := assessTorrent(out)
	s.mu.Lock()
	sess.safety = sf
	s.mu.Unlock()
	s.log.Info("torrent pronto", "ih", ih, "name", t.Name(), "metadados_ms", time.Since(start).Milliseconds(),
		"seguranca", sf.Level, "motivos", sf.Reasons)
	writeJSON(w, map[string]any{
		"infohash": ih, "name": t.Name(), "files": out, "default_file": best,
		"subtitles":   subtitleFiles(files),
		"safety":      sf,
		"metadata_ms": time.Since(start).Milliseconds(),
	})
	if sf.Level == levelBlocked {
		s.dropSession(ih, "bloqueado na verificação") // nem chega a baixar conteúdo
	}
}

// GET /stream/{ih}?file=N  -> HTTP Range direto do torrent (reprodução progressiva).
func (s *server) handleStream(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeMedia(w, r) { // URL assinada (auth.go); o ffprobe interno passa pelo cabeçalho X-P4-Verify
		return
	}
	ih := strings.ToLower(r.PathValue("ih"))
	sess := s.getSession(ih)
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	select {
	case <-sess.t.GotInfo():
	default:
		http.Error(w, "metadados ainda não disponíveis", http.StatusServiceUnavailable)
		return
	}

	files := sess.t.Files()
	idx, err := strconv.Atoi(r.URL.Query().Get("file"))
	if err != nil || idx < 0 || idx >= len(files) {
		http.Error(w, "parâmetro file inválido", http.StatusBadRequest)
		return
	}
	f := files[idx]

	// Só se serve vídeo, e só de torrent/arquivo aprovado na verificação.
	if _, ok := videoMime(f.DisplayPath()); !ok {
		http.Error(w, "o arquivo não é vídeo", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	level := sess.safety.Level
	s.mu.Unlock()
	if level == levelBlocked {
		http.Error(w, "torrent bloqueado pela verificação de segurança", http.StatusForbidden)
		return
	}
	if r.Header.Get(verifyHeader) != s.verifyToken {
		rep, err := s.verifyFile(r.Context(), sess, idx)
		if err != nil {
			http.Error(w, "falha na verificação do arquivo: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if !rep.OK {
			http.Error(w, "arquivo reprovado na verificação: "+strings.Join(rep.Reasons, "; "), http.StatusForbidden)
			return
		}
	}

	if r.URL.Query().Get("compat") == "1" && r.Header.Get(verifyHeader) == "" {
		s.serveCompat(w, r, sess, idx) // áudio convertido para AAC (compat.go)
		return
	}

	sess.active.Add(1)
	defer sess.active.Add(-1)
	sess.touch()
	defer sess.touch()

	reader := f.NewReader()
	defer reader.Close()
	reader.SetResponsive() // devolve dados assim que disponíveis, sem esperar blocos grandes
	reader.SetReadahead(s.cfg.readahead)
	reader.SetContext(r.Context()) // cliente desconectou -> leituras bloqueadas são abortadas

	if m, ok := videoMime(f.DisplayPath()); ok {
		w.Header().Set("Content-Type", m)
	}
	w.Header().Set("Cache-Control", "no-store")

	tw := &ttfbWriter{ResponseWriter: w, start: time.Now()}
	http.ServeContent(tw, r, f.DisplayPath(), time.Time{}, reader)
	s.log.Info("stream", "ih", ih, "file", idx, "range", r.Header.Get("Range"),
		"status", tw.status, "ttfb_ms", tw.ttfb.Milliseconds(), "bytes", tw.n)
}

// ttfbWriter mede o tempo até o primeiro byte do corpo e conta os bytes enviados.
type ttfbWriter struct {
	http.ResponseWriter
	start  time.Time
	ttfb   time.Duration
	status int
	n      int64
	wrote  bool
}

func (t *ttfbWriter) WriteHeader(code int) {
	if t.status == 0 {
		t.status = code
	}
	t.ResponseWriter.WriteHeader(code)
}

func (t *ttfbWriter) Write(p []byte) (int, error) {
	if !t.wrote {
		t.wrote = true
		t.ttfb = time.Since(t.start)
		if t.status == 0 {
			t.status = http.StatusOK
		}
	}
	n, err := t.ResponseWriter.Write(p)
	t.n += int64(n)
	return n, err
}

func (t *ttfbWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// POST /api/drop/{ih}  -> remove o torrent e os arquivos na hora (teste de limpeza).
func (s *server) handleDrop(w http.ResponseWriter, r *http.Request) {
	ih := strings.ToLower(r.PathValue("ih"))
	if !s.dropSession(ih, "manual") {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, map[string]any{"dropped": ih})
}

// GET /api/status  -> números para validar os critérios do spike.
func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	s.mu.Lock()
	list := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, sess)
	}
	s.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].added.Before(list[j].added) })

	torrents := make([]map[string]any, 0, len(list))
	for _, sess := range list {
		t := sess.t
		item := map[string]any{
			"infohash":     sess.ih,
			"streams":      sess.active.Load(),
			"idle_seconds": int(time.Since(time.Unix(0, sess.lastAccess.Load())).Seconds()),
			"dir_exists":   dirExists(filepath.Join(s.cfg.dataDir, sess.ih)),
		}
		select {
		case <-t.GotInfo():
			st := t.Stats()
			item["name"] = t.Name()
			item["length_mb"] = t.Length() >> 20
			item["completed_mb"] = t.BytesCompleted() >> 20
			item["active_peers"] = st.ActivePeers
			item["total_peers"] = st.TotalPeers
			item["seeders"] = st.ConnectedSeeders
		default:
			item["name"] = "(aguardando metadados)"
		}
		torrents = append(torrents, item)
	}
	writeJSON(w, map[string]any{
		"go_heap_alloc_mb": ms.HeapAlloc >> 20,
		"go_sys_mb":        ms.Sys >> 20, // memória que o runtime Go obteve do SO
		"goroutines":       runtime.NumGoroutine(),
		"torrents":         torrents,
		"idle_ttl_sec":     int(s.cfg.idleTTL.Seconds()),
	})
}

// dirExists: o storage pré-aloca arquivos com o tamanho total (tamanho lógico != uso real),
// então o que importa para o critério de limpeza é se o diretório ainda existe.
func dirExists(dir string) bool {
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintln(os.Stderr, "json:", err)
	}
}
