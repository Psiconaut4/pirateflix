package main

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Verificação do torrent a partir dos METADADOS (lista de arquivos), antes de baixar qualquer
// conteúdo. Heurística: reduz risco, não o elimina (ver plan.md, seção 10.7).

type safety struct {
	Level   string   `json:"level"` // "ok", "suspect" ou "blocked"
	Reasons []string `json:"reasons,omitempty"`
}

const (
	levelOK      = "ok"
	levelSuspect = "suspect"
	levelBlocked = "blocked"
)

// Palpites iniciais, a calibrar com uso real.
const (
	minVideoBytes = 30 << 20 // vídeo menor que isso é suspeito
	minVideoShare = 0.7      // fração do torrent que deveria ser vídeo (o resto: legendas, capas...)
)

var blockedExts = map[string]bool{
	".exe": true, ".msi": true, ".bat": true, ".cmd": true, ".com": true, ".scr": true, ".lnk": true,
	".vbs": true, ".vbe": true, ".js": true, ".jse": true, ".ps1": true, ".jar": true, ".apk": true,
	".dll": true, ".hta": true, ".reg": true, ".dmg": true, ".sh": true, ".pif": true, ".cpl": true,
}

var archiveExts = map[string]bool{
	".rar": true, ".zip": true, ".7z": true, ".iso": true, ".img": true, ".tar": true,
	".gz": true, ".bz2": true, ".xz": true,
}

var splitArchive = regexp.MustCompile(`^\.r\d\d$`) // .r00, .r01...

func assessTorrent(files []fileInfo) safety {
	var dangerous, archives []string
	var total, videoTotal, bestVideo int64
	hasVideo := false
	for _, f := range files {
		ext := strings.ToLower(path.Ext(f.Path))
		total += f.Size
		switch {
		case blockedExts[ext]:
			dangerous = append(dangerous, path.Base(f.Path))
		case archiveExts[ext] || splitArchive.MatchString(ext):
			archives = append(archives, path.Base(f.Path))
		}
		if f.Video {
			hasVideo = true
			videoTotal += f.Size
			if f.Size > bestVideo {
				bestVideo = f.Size
			}
		}
	}

	var blocked, suspect []string
	if len(dangerous) > 0 {
		blocked = append(blocked, "contém executável/script: "+sample(dangerous))
	}
	if !hasVideo {
		blocked = append(blocked, "não há nenhum arquivo de vídeo no torrent")
	}
	if len(archives) > 0 {
		suspect = append(suspect, "contém arquivo compactado/imagem (o streamer não os abre): "+sample(archives))
	}
	if hasVideo {
		if bestVideo < minVideoBytes {
			suspect = append(suspect, fmt.Sprintf("o maior vídeo tem só %d MB", bestVideo>>20))
		}
		if total > 0 && float64(videoTotal)/float64(total) < minVideoShare {
			suspect = append(suspect, fmt.Sprintf("vídeo é só %.0f%% do conteúdo do torrent", 100*float64(videoTotal)/float64(total)))
		}
	}

	switch {
	case len(blocked) > 0:
		return safety{Level: levelBlocked, Reasons: append(blocked, suspect...)}
	case len(suspect) > 0:
		return safety{Level: levelSuspect, Reasons: suspect}
	}
	return safety{Level: levelOK}
}

// sample lista até 3 nomes (nomes de arquivo vêm da rede: limitados em tamanho).
func sample(names []string) string {
	const maxNames, maxLen = 3, 60
	var out []string
	for i, n := range names {
		if i == maxNames {
			out = append(out, fmt.Sprintf("(+%d)", len(names)-maxNames))
			break
		}
		if len(n) > maxLen {
			n = n[:maxLen] + "…"
		}
		out = append(out, n)
	}
	return strings.Join(out, ", ")
}
