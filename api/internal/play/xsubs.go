package play

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"

	"p4stream/api/internal/db"
	"p4stream/api/internal/streamurl"
	"p4stream/api/internal/subtitles"
)

// Legendas online (OpenSubtitles), plan.md 10.2 item 3. A embutida em MKV exige baixar o arquivo todo
// (lenta); a online chega em segundos. Na preparação a api só PESQUISA (não gasta cota); o download
// (que gasta) acontece quando o player pede a legenda, uma vez por arquivo (cache em memória).

const (
	xsubsSearchTimeout   = 6 * time.Second
	xsubsDownloadTimeout = 20 * time.Second
	xsubsCacheMax        = 300
)

var ErrExternalSubUnavailable = errors.New("legenda online indisponível")

// externalSubs pesquisa legendas online para o idioma preferido (e o outro entre pt/en). Não pesquisa
// quando o torrent já traz legenda de arquivo no idioma preferido. Qualquer falha devolve vazio: a
// reprodução nunca depende disso.
func (s *Service) externalSubs(ctx context.Context, ref MediaRef, prefs db.Prefs, files []SubFile) []SubExternal {
	if s.Subs == nil {
		return nil
	}
	pref := CanonLang(prefs.SubtitleLang)
	if pref != "en" {
		pref = "pt"
	}
	for _, f := range files {
		if CanonLang(f.Lang) == pref {
			return nil
		}
	}
	langs := []string{"pt-br", "pt-pt", "en"}
	if pref == "en" {
		langs = []string{"en", "pt-br", "pt-pt"}
	}
	sctx, cancel := context.WithTimeout(ctx, xsubsSearchTimeout)
	defer cancel()
	cands, err := s.Subs.Search(sctx, subtitles.SearchQuery{
		Type: ref.Type, TMDBID: ref.ID, Season: ref.Season, Episode: ref.Episode, Langs: langs,
	})
	if err != nil {
		s.Log.Info("legendas online: busca sem resultado", "motivo", err.Error())
		return nil
	}
	var out []SubExternal
	for lang, c := range subtitles.BestPerLang(cands, CanonLang) {
		if lang != "pt" && lang != "en" {
			continue
		}
		out = append(out, SubExternal{FileID: c.FileID, Lang: lang, Brazilian: lang == "pt" && isBR(c.Lang)})
	}
	return out
}

func isBR(l string) bool { return len(l) >= 5 && (l[3:] == "BR" || l[3:] == "br") }

// xsubsURL monta a URL assinada da legenda online (o <track> não envia cabeçalho de autorização).
func xsubsURL(secret []byte, playID, trackID string, exp time.Time) string {
	path := "/api/xsubs/" + playID
	e := exp.Unix()
	return path + "?track=" + url.QueryEscape(trackID) + "&exp=" + strconv.FormatInt(e, 10) +
		"&sig=" + streamurl.Sign(secret, path, trackID, e)
}

// ExternalSubtitle valida a assinatura e devolve a legenda em WebVTT, já com o ajuste de sincronia.
func (s *Service) ExternalSubtitle(ctx context.Context, playID, trackID string, exp int64, sig string, offsetMs int) ([]byte, error) {
	if err := streamurl.Verify(s.Secret, "/api/xsubs/"+playID, trackID, exp, sig, time.Now()); err != nil {
		return nil, streamurl.ErrInvalid
	}
	s.mu.Lock()
	j := s.jobs[playID]
	s.mu.Unlock()
	if j == nil || s.Subs == nil {
		return nil, ErrJobNotFound
	}
	j.mu.Lock()
	rd := j.ready
	j.mu.Unlock()
	if rd == nil {
		return nil, ErrNotReady
	}
	fileID := -1
	for _, o := range rd.tracks {
		if o.ID == trackID && o.Kind == "external" {
			fileID = o.Index
		}
	}
	if fileID < 0 {
		return nil, ErrTrackNotFound
	}
	srt, err := s.fetchSRT(ctx, fileID)
	if err != nil {
		s.Log.Warn("legenda online: download falhou", "motivo", err.Error())
		return nil, ErrExternalSubUnavailable
	}
	return subtitles.SRTToVTT(srt, offsetMs), nil
}

// fetchSRT baixa uma única vez por file_id (o ajuste de sincronia refaz a conversão, não o download).
func (s *Service) fetchSRT(ctx context.Context, fileID int) ([]byte, error) {
	s.xmu.Lock()
	defer s.xmu.Unlock()
	if b, ok := s.xcache[fileID]; ok {
		return b, nil
	}
	dctx, cancel := context.WithTimeout(ctx, xsubsDownloadTimeout)
	defer cancel()
	b, err := s.Subs.Download(dctx, fileID)
	if err != nil {
		return nil, err
	}
	if len(s.xcache) >= xsubsCacheMax {
		s.xcache = map[int][]byte{}
	}
	s.xcache[fileID] = b
	return b, nil
}
