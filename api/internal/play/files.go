package play

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Escolha do arquivo de vídeo dentro do torrent (plan.md, seção 11.4): em *pack* de temporada há um
// arquivo por episódio e o certo é achado pelo padrão SxxEyy no nome. Heurística: o parsing deve
// ser conferido com releases reais.

// TorrentFile é um arquivo do torrent como o streamer os lista.
type TorrentFile struct {
	Index int
	Path  string
	Size  int64
	Video bool
}

var (
	reSxxEyy   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[ ._-]?e(\d{1,3})(?:[ ._-]?-?[ ._-]?e(\d{1,3}))?`)
	reNxNN     = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])(\d{1,2})x(\d{2,3})(?:[^0-9a-z]|$)`)
	reLongName = regexp.MustCompile(`(?i)season[ ._-]?(\d{1,2})[ ._-]*(?:episode|ep)[ ._-]?(\d{1,3})`)
	reDirSeas  = regexp.MustCompile(`(?i)(?:season[ ._-]?|(?:^|[^a-z0-9])s)(\d{1,2})(?:[^0-9a-z]|$)`)
	reBareEp   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:e|ep|episode)[ ._-]?(\d{1,3})(?:[^0-9a-z]|$)`)
	reSample   = regexp.MustCompile(`(?i)(?:^|[^a-z])sample(?:[^a-z]|$)`)
)

// episodeMark: temporada e faixa de episódios que o nome declara (first..last).
type episodeMark struct {
	season, first, last int
}

// parseEpisodeMark lê a marcação de temporada/episódio de um arquivo (nome e pastas). ok=false se
// não há marcação reconhecível.
func parseEpisodeMark(fullPath string) (m episodeMark, ok bool) {
	base := path.Base(strings.ReplaceAll(fullPath, "\\", "/"))
	if g := reSxxEyy.FindStringSubmatch(base); g != nil {
		m.season, m.first = atoi(g[1]), atoi(g[2])
		m.last = m.first
		// S01E01E02 ou S01E01-E03: faixa de episódios no mesmo arquivo
		if g[3] != "" {
			if e2 := atoi(g[3]); e2 > m.first && e2-m.first < 10 {
				m.last = e2
			}
		}
		return m, true
	}
	if g := reLongName.FindStringSubmatch(base); g != nil {
		m.season, m.first = atoi(g[1]), atoi(g[2])
		m.last = m.first
		return m, true
	}
	if g := reNxNN.FindStringSubmatch(base); g != nil {
		m.season, m.first = atoi(g[1]), atoi(g[2])
		m.last = m.first
		return m, true
	}
	// "Season 1/Episode 02.mkv" ou "S01/E02.mkv": temporada na pasta, episódio no arquivo
	if g := reBareEp.FindStringSubmatch(base); g != nil {
		dir := path.Dir(strings.ReplaceAll(fullPath, "\\", "/"))
		if d := reDirSeas.FindStringSubmatch(dir); d != nil {
			m.season, m.first = atoi(d[1]), atoi(g[1])
			m.last = m.first
			return m, true
		}
	}
	return episodeMark{}, false
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// videosOf devolve os arquivos de vídeo, sem os "sample" (a não ser que só existam eles).
func videosOf(files []TorrentFile) []TorrentFile {
	var all, real []TorrentFile
	for _, f := range files {
		if !f.Video {
			continue
		}
		all = append(all, f)
		if !(reSample.MatchString(f.Path) && f.Size < 300<<20) {
			real = append(real, f)
		}
	}
	if len(real) > 0 {
		return real
	}
	return all
}

// PickEpisodeFile escolhe o arquivo do episódio SxxEyy. Se vários servirem (ex.: 720p e 1080p no
// mesmo torrent), fica o maior. Sem marcação em nenhum arquivo e com um único vídeo, esse vídeo é
// o episódio (release avulsa). Um único vídeo com marcação de OUTRO episódio não serve.
func PickEpisodeFile(files []TorrentFile, season, episode int) (int, bool) {
	videos := videosOf(files)
	best, bestSize := -1, int64(-1)
	marked := 0
	for _, f := range videos {
		m, ok := parseEpisodeMark(f.Path)
		if !ok {
			continue
		}
		marked++
		if m.season == season && episode >= m.first && episode <= m.last && f.Size > bestSize {
			best, bestSize = f.Index, f.Size
		}
	}
	if best >= 0 {
		return best, true
	}
	if len(videos) == 1 && marked == 0 {
		return videos[0].Index, true
	}
	return 0, false
}

// PickMovieFile escolhe o maior vídeo (ignorando "sample").
func PickMovieFile(files []TorrentFile) (int, bool) {
	best, bestSize := -1, int64(-1)
	for _, f := range videosOf(files) {
		if f.Size > bestSize {
			best, bestSize = f.Index, f.Size
		}
	}
	return best, best >= 0
}
