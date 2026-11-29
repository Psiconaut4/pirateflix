package main

import (
	"strings"
	"testing"
)

func TestFFmpegCompatArgs(t *testing.T) {
	a := strings.Join(ffmpegCompatArgs("http://127.0.0.1:8080/stream/abc?file=1", "tok", 90.5, 2), " ")
	for _, want := range []string{"-ss 90.500", "-map 0:v:0", "-map 0:2", "-c:v copy", "-c:a aac", "-ac 2", "-sn", "frag_keyframe+empty_moov", "pipe:1"} {
		if !strings.Contains(a, want) {
			t.Errorf("faltou %q em: %s", want, a)
		}
	}
	if strings.Index(a, "-ss") > strings.Index(a, "-i ") {
		t.Error("-ss deve vir antes de -i (busca na entrada)")
	}
	if strings.Contains(strings.Join(ffmpegCompatArgs("u", "t", 0, 1), " "), "-ss") {
		t.Error("start=0 não deve gerar -ss")
	}
}

func TestAudioStreamOK(t *testing.T) {
	rep := fileReport{Streams: []streamInfo{{Index: 0, Type: "video"}, {Index: 1, Type: "audio"}, {Index: 2, Type: "subtitle"}}}
	if !audioStreamOK(rep, 1) || audioStreamOK(rep, 0) || audioStreamOK(rep, 2) || audioStreamOK(rep, 9) {
		t.Error("audioStreamOK só deve aceitar índices de faixas de áudio")
	}
}
