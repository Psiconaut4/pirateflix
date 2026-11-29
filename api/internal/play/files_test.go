package play

import "testing"

func vf(i int, p string, size int64) TorrentFile {
	return TorrentFile{Index: i, Path: p, Size: size, Video: true}
}

func TestPickEpisodeFilePack(t *testing.T) {
	files := []TorrentFile{
		vf(0, "Serie.S02/Serie.S02E01.1080p.WEB-DL.mkv", 2000<<20),
		vf(1, "Serie.S02/Serie.S02E02.1080p.WEB-DL.mkv", 2100<<20),
		vf(2, "Serie.S02/Serie.S02E10.1080p.WEB-DL.mkv", 2200<<20),
		{Index: 3, Path: "Serie.S02/legendas/Serie.S02E02.pt.srt", Size: 50 << 10},
		vf(4, "Serie.S02/Sample/sample-Serie.S02E02.mkv", 20<<20),
	}
	cases := []struct {
		ep   int
		want int
	}{{1, 0}, {2, 1}, {10, 2}}
	for _, c := range cases {
		got, ok := PickEpisodeFile(files, 2, c.ep)
		if !ok || got != c.want {
			t.Errorf("E%02d: índice %d ok=%v, esperado %d", c.ep, got, ok, c.want)
		}
	}
	// E1 não pode casar com E10 (nem o contrário)
	if got, _ := PickEpisodeFile(files, 2, 1); got == 2 {
		t.Error("E01 casou com E10")
	}
	if _, ok := PickEpisodeFile(files, 2, 5); ok {
		t.Error("episódio ausente do pack não pode devolver arquivo")
	}
	if _, ok := PickEpisodeFile(files, 3, 1); ok {
		t.Error("temporada errada não pode casar")
	}
}

func TestPickEpisodeFileFormatos(t *testing.T) {
	cases := []struct {
		nome string
		path string
		s, e int
		ok   bool
	}{
		{"1x02", "Serie 1x02 Titulo.avi", 1, 2, true},
		{"s1e2 sem zeros", "serie.s1e2.mkv", 1, 2, true},
		{"separador", "Serie S03.E04.mkv", 3, 4, true},
		{"nome longo", "Serie Season 4 Episode 12.mp4", 4, 12, true},
		{"pasta + episódio", "Serie/Season 2/Episode 05.mkv", 2, 5, true},
		{"pasta S02 + E05", "Serie/S02/E05.mkv", 2, 5, true},
		{"faixa de episódios", "Serie.S01E01-E02.mkv", 1, 2, true},
		{"faixa E01E02", "Serie.S01E01E02.mkv", 1, 1, true},
		{"resolução não é episódio", "Serie.1920x1080.mkv", 1, 1, false},
	}
	for _, c := range cases {
		// dois vídeos para impedir o atalho "um único vídeo sem marcação"
		files := []TorrentFile{vf(0, c.path, 900<<20), vf(1, "outro/zzz.mkv", 900<<20)}
		got, ok := PickEpisodeFile(files, c.s, c.e)
		if ok != c.ok || (ok && got != 0) {
			t.Errorf("%s: índice %d ok=%v, esperado ok=%v no índice 0", c.nome, got, ok, c.ok)
		}
	}
}

func TestPickEpisodeFileAvulso(t *testing.T) {
	// release avulsa sem marcação: o único vídeo é o episódio
	files := []TorrentFile{vf(0, "Serie Titulo 720p.mkv", 800<<20), {Index: 1, Path: "info.nfo", Size: 1 << 10}}
	if got, ok := PickEpisodeFile(files, 1, 3); !ok || got != 0 {
		t.Errorf("avulso: %d %v", got, ok)
	}
	// único vídeo mas marcado como OUTRO episódio: não serve
	files = []TorrentFile{vf(0, "Serie.S01E09.mkv", 800<<20)}
	if _, ok := PickEpisodeFile(files, 1, 3); ok {
		t.Error("vídeo de outro episódio não pode ser aceito")
	}
	// várias opções do mesmo episódio: fica a maior
	files = []TorrentFile{vf(0, "Serie.S01E03.720p.mkv", 900<<20), vf(1, "Serie.S01E03.1080p.mkv", 2000<<20)}
	if got, ok := PickEpisodeFile(files, 1, 3); !ok || got != 1 {
		t.Errorf("maior: %d %v", got, ok)
	}
	// sem vídeo
	if _, ok := PickEpisodeFile([]TorrentFile{{Index: 0, Path: "a.nfo", Size: 10}}, 1, 1); ok {
		t.Error("sem vídeo")
	}
}

func TestPickMovieFile(t *testing.T) {
	files := []TorrentFile{
		vf(0, "Filme/Filme.2010.1080p.mkv", 3000<<20),
		vf(1, "Filme/Sample/Filme-sample.mkv", 40<<20),
		{Index: 2, Path: "Filme/Filme.srt", Size: 60 << 10},
		vf(3, "Filme/Extras/making-of.mkv", 500<<20),
	}
	if got, ok := PickMovieFile(files); !ok || got != 0 {
		t.Errorf("filme: %d %v", got, ok)
	}
	if _, ok := PickMovieFile([]TorrentFile{{Index: 0, Path: "x.rar", Size: 1 << 30}}); ok {
		t.Error("sem vídeo não pode devolver arquivo")
	}
}
