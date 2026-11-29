package play

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Cliente HTTP do streamer INTERNO (rede do Docker; o nginx não expõe /api/ do streamer).
// Os formatos seguem streamer/main.go, verify.go e subs_embedded.go.

type StreamerClient struct {
	base string
	hc   *http.Client // sem Timeout global: cada chamada usa o prazo do seu contexto
}

func NewStreamerClient(base string) *StreamerClient {
	return &StreamerClient{base: strings.TrimRight(base, "/"), hc: &http.Client{}}
}

// StatusError é uma resposta HTTP de erro do streamer.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string { return fmt.Sprintf("streamer respondeu HTTP %d: %s", e.Code, e.Body) }

var hexHash = regexp.MustCompile(`^[0-9a-f]{40}$`)

type FileEntry struct {
	Index int    `json:"index"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Video bool   `json:"video"`
}

type SubFileEntry struct {
	Index  int    `json:"index"`
	Path   string `json:"path"`
	Lang   string `json:"lang"`
	Format string `json:"format"`
	Size   int64  `json:"size"`
}

type AddResult struct {
	InfoHash    string         `json:"infohash"`
	Name        string         `json:"name"`
	Files       []FileEntry    `json:"files"`
	DefaultFile int            `json:"default_file"`
	Subtitles   []SubFileEntry `json:"subtitles"`
	Safety      struct {
		Level   string   `json:"level"` // ok, suspect, blocked
		Reasons []string `json:"reasons"`
	} `json:"safety"`
}

type StreamEntry struct {
	Index       int    `json:"index"`
	Type        string `json:"type"` // video, audio, subtitle
	Codec       string `json:"codec"`
	Lang        string `json:"lang"`
	Title       string `json:"title"`
	Channels    int    `json:"channels"`
	Convertible bool   `json:"convertible"`
}

type Report struct {
	OK           bool          `json:"ok"`
	ProbePending bool          `json:"probe_pending"`
	Reasons      []string      `json:"reasons"`
	Container    string        `json:"container"`
	Duration     float64       `json:"duration_sec"`
	Streams      []StreamEntry `json:"streams"`
	Hints        []string      `json:"hints"`
}

type SubsStatus struct {
	State       string `json:"state"` // none | running | done | error
	Error       string `json:"error"`
	ProgressPct int    `json:"progress_pct"`
	Tracks      []struct {
		Index int  `json:"index"`
		Ready bool `json:"ready"`
	} `json:"tracks"`
}

func (c *StreamerClient) do(ctx context.Context, method, path string, q url.Values, out any) error {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// Add: GET /api/add?magnet= (espera os metadados; pode levar até INFO_WAIT_SEC do streamer).
func (c *StreamerClient) Add(ctx context.Context, magnet string) (*AddResult, error) {
	var r AddResult
	if err := c.do(ctx, http.MethodGet, "/api/add", url.Values{"magnet": {magnet}}, &r); err != nil {
		return nil, err
	}
	r.InfoHash = strings.ToLower(r.InfoHash)
	if !hexHash.MatchString(r.InfoHash) {
		return nil, fmt.Errorf("streamer devolveu um infohash inválido")
	}
	return &r, nil
}

// Verify: GET /api/verify/{ih}?file=N.
func (c *StreamerClient) Verify(ctx context.Context, ih string, file int) (*Report, error) {
	var r Report
	err := c.do(ctx, http.MethodGet, "/api/verify/"+ih, url.Values{"file": {strconv.Itoa(file)}}, &r)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// SubsStart: POST /api/subs/{ih}?file=N (extração das legendas embutidas; baixa o arquivo todo).
func (c *StreamerClient) SubsStart(ctx context.Context, ih string, file int) (*SubsStatus, error) {
	var r SubsStatus
	err := c.do(ctx, http.MethodPost, "/api/subs/"+ih, url.Values{"file": {strconv.Itoa(file)}}, &r)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// SubsStatus: GET /api/subs/{ih}?file=N.
func (c *StreamerClient) SubsStatus(ctx context.Context, ih string, file int) (*SubsStatus, error) {
	var r SubsStatus
	err := c.do(ctx, http.MethodGet, "/api/subs/"+ih, url.Values{"file": {strconv.Itoa(file)}}, &r)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Drop: POST /api/drop/{ih} (libera o torrent de uma tentativa que falhou).
func (c *StreamerClient) Drop(ctx context.Context, ih string) {
	if !hexHash.MatchString(ih) {
		return
	}
	_ = c.do(ctx, http.MethodPost, "/api/drop/"+ih, nil, nil)
}

// Ping: o streamer está respondendo?
func (c *StreamerClient) Ping(ctx context.Context) error {
	return c.do(ctx, http.MethodGet, "/api/status", nil, nil)
}
