package subtitles

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func canon(l string) string {
	l = strings.ToLower(l)
	if i := strings.IndexByte(l, '-'); i >= 0 {
		l = l[:i]
	}
	return l
}

func TestSRTToVTT(t *testing.T) {
	srt := "\xef\xbb\xbf1\r\n00:00:01,500 --> 00:00:03,000\r\nOlá, mundo\r\n\r\n2\r\n00:00:04,000 --> 00:00:05,250\r\n<i>Linha 1</i>\r\nLinha 2\r\n"
	got := string(SRTToVTT([]byte(srt), 0))
	for _, want := range []string{"WEBVTT\n\n", "00:00:01.500 --> 00:00:03.000\nOlá, mundo", "00:00:04.000 --> 00:00:05.250\n<i>Linha 1</i>\nLinha 2"} {
		if !strings.Contains(got, want) {
			t.Errorf("faltou %q em:\n%s", want, got)
		}
	}
	// offset: atrasa 2 s; um negativo descarta o cue que termina antes de 0
	got = string(SRTToVTT([]byte(srt), 2000))
	if !strings.Contains(got, "00:00:03.500 --> 00:00:05.000") {
		t.Errorf("offset +2 s: %s", got)
	}
	got = string(SRTToVTT([]byte(srt), -3500))
	if strings.Contains(got, "Olá") || !strings.Contains(got, "00:00:00.500 --> 00:00:01.750") {
		t.Errorf("offset -3,5 s: %s", got)
	}
}

func TestSRTToVTTLatin1(t *testing.T) {
	// "Não" em ISO-8859-1: N, 0xE3, o
	got := string(SRTToVTT([]byte("1\n00:00:01,000 --> 00:00:02,000\nN\xe3o\n"), 0))
	if !strings.Contains(got, "Não") {
		t.Errorf("latin1 não convertido: %q", got)
	}
}

func TestBestPerLang(t *testing.T) {
	best := BestPerLang([]Candidate{
		{FileID: 1, Lang: "pt-PT", Downloads: 900},
		{FileID: 2, Lang: "pt-BR", Downloads: 10, HearingImpaired: true},
		{FileID: 3, Lang: "pt-BR", Downloads: 50},
		{FileID: 4, Lang: "en", Downloads: 5},
	}, canon)
	if best["pt"].FileID != 3 || best["en"].FileID != 4 || len(best) != 2 {
		t.Errorf("escolha errada: %+v", best)
	}
}

func fakeOS(t *testing.T, hits map[string]int) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/login", func(w http.ResponseWriter, r *http.Request) {
		hits["login"]++
		if r.Header.Get("Api-Key") != "k" || r.Header.Get("User-Agent") == "" {
			http.Error(w, "x", 403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"token": "tok"})
	})
	mux.HandleFunc("/api/v1/subtitles", func(w http.ResponseWriter, r *http.Request) {
		hits["search"]++
		q := r.URL.Query()
		if q.Get("type") != "episode" || q.Get("parent_tmdb_id") != "1396" || q.Get("season_number") != "2" || q.Get("episode_number") != "3" || q.Get("languages") != "pt-br,en" {
			http.Error(w, "query inesperada: "+r.URL.RawQuery, 400)
			return
		}
		w.Write([]byte(`{"data":[{"attributes":{"language":"pt-BR","download_count":7,"files":[{"file_id":42}]}},{"attributes":{"language":"en","files":[]}}]}`))
	})
	mux.HandleFunc("/api/v1/download", func(w http.ResponseWriter, r *http.Request) {
		hits["download"]++
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "x", 401)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"link": "http://" + r.Host + "/file.srt"})
	})
	mux.HandleFunc("/file.srt", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\nOi\n"))
	})
	return httptest.NewServer(mux)
}

func TestOpenSubtitlesFlow(t *testing.T) {
	hits := map[string]int{}
	srv := fakeOS(t, hits)
	defer srv.Close()
	o := NewOpenSubtitles("k", "u", "p")
	o.host = srv.URL

	c, err := o.Search(context.Background(), SearchQuery{Type: "tv", TMDBID: 1396, Season: 2, Episode: 3, Langs: []string{"pt-br", "en"}})
	if err != nil || len(c) != 1 || c[0].FileID != 42 {
		t.Fatalf("busca: %v %+v", err, c)
	}
	b, err := o.Download(context.Background(), 42)
	if err != nil || !strings.Contains(string(b), "Oi") {
		t.Fatalf("download: %v %q", err, b)
	}
	if _, err := o.Download(context.Background(), 42); err != nil || hits["login"] != 1 {
		t.Errorf("o token deveria ser reaproveitado: login=%d err=%v", hits["login"], err)
	}
}

func TestOpenSubtitlesBackoffAndQuota(t *testing.T) {
	status := 429
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(status)
	}))
	defer srv.Close()
	o := NewOpenSubtitles("k", "u", "p")
	o.host = srv.URL
	q := SearchQuery{Type: "movie", TMDBID: 1, Langs: []string{"en"}}
	if _, err := o.Search(context.Background(), q); err != ErrRateLimited {
		t.Fatalf("429 deveria virar ErrRateLimited: %v", err)
	}
	status = 200
	if _, err := o.Search(context.Background(), q); err != ErrRateLimited { // ainda em backoff: nem chama
		t.Errorf("durante o backoff não deve consultar: %v", err)
	}
	o.mu.Lock()
	o.backoffUntil = time.Now().Add(-time.Second)
	o.mu.Unlock()
	status = 406
	if _, err := o.Search(context.Background(), q); err != ErrQuota {
		t.Errorf("406 deveria virar ErrQuota: %v", err)
	}
}

func TestNotConfigured(t *testing.T) {
	if NewOpenSubtitles("", "u", "p") != nil || NewOpenSubtitles("k", "", "p") != nil || NewOpenSubtitles("k", "u", "") != nil {
		t.Error("sem os três valores deve devolver nil")
	}
	var o *OpenSubtitles
	if _, err := o.Search(context.Background(), SearchQuery{}); err != ErrNotConfigured {
		t.Error("nil deve devolver ErrNotConfigured")
	}
}
