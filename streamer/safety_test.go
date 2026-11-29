package main

import (
	"strings"
	"testing"
)

const mb = 1 << 20

func vf(path string, size int64) fileInfo {
	_, isVid := videoMime(path)
	return fileInfo{Path: path, Size: size, Video: isVid}
}

func TestAssessTorrent(t *testing.T) {
	cases := []struct {
		name  string
		files []fileInfo
		level string
		want  string // trecho esperado nos motivos
	}{
		{"filme normal", []fileInfo{vf("Sintel/Sintel.mkv", 550*mb), vf("Sintel/Sintel.nfo", 1000), vf("Sintel/Screens/a.png", 1*mb)}, levelOK, ""},
		{"pacote de série", []fileInfo{vf("S01E01.mkv", 400*mb), vf("S01E02.mkv", 410*mb), vf("S01E03.mkv", 405*mb)}, levelOK, ""},
		{"vídeo + executável", []fileInfo{vf("filme.mkv", 700*mb), vf("Instalar codec.exe", 3*mb)}, levelBlocked, "executável"},
		{"só executável", []fileInfo{vf("setup.exe", 5*mb)}, levelBlocked, "nenhum arquivo de vídeo"},
		{"sem vídeo", []fileInfo{vf("filme.rar", 700*mb)}, levelBlocked, "nenhum arquivo de vídeo"},
		{"script", []fileInfo{vf("filme.mkv", 700*mb), vf("LEIA-ME.js", 100)}, levelBlocked, "executável/script"},
		{"vídeo + rar", []fileInfo{vf("filme.mkv", 700*mb), vf("extras.rar", 10*mb)}, levelSuspect, "compactado"},
		{"vídeo minúsculo", []fileInfo{vf("filme.mkv", 5*mb)}, levelSuspect, "5 MB"},
		{"vídeo é pouco do total", []fileInfo{vf("filme.mkv", 100*mb), vf("lixo.bin", 500*mb)}, levelSuspect, "% do conteúdo"},
		{"duas extensões", []fileInfo{vf("filme.mkv.exe", 700*mb), vf("filme.mkv", 700*mb)}, levelBlocked, "filme.mkv.exe"},
	}
	for _, c := range cases {
		got := assessTorrent(c.files)
		if got.Level != c.level {
			t.Errorf("%s: nível %s (%v); queria %s", c.name, got.Level, got.Reasons, c.level)
			continue
		}
		if c.want != "" && !strings.Contains(strings.Join(got.Reasons, " | "), c.want) {
			t.Errorf("%s: motivos %v não contêm %q", c.name, got.Reasons, c.want)
		}
		if c.level != levelOK && len(got.Reasons) == 0 {
			t.Errorf("%s: sem motivos", c.name)
		}
	}
}

func TestSniffContainer(t *testing.T) {
	pad := func(s string) []byte { return append([]byte(s), make([]byte, 600)...) }
	cases := []struct {
		name string
		head []byte
		kind string
		bad  string // trecho esperado, "" = não é "bad"
	}{
		{"mkv", pad("\x1a\x45\xdf\xa3"), "matroska/webm", ""},
		{"mp4", pad("\x00\x00\x00\x20ftypisom"), "mp4/mov", ""},
		{"avi", pad("RIFF\x00\x00\x00\x00AVI "), "avi", ""},
		{"exe", pad("MZ\x90\x00"), "", "PE"},
		{"elf", pad("\x7fELF"), "", "ELF"},
		{"zip", pad("PK\x03\x04"), "", "ZIP"},
		{"rar", pad("Rar!\x1a\x07"), "", "RAR"},
		{"script", pad("#!/bin/sh\n"), "", "script"},
		{"html", pad("<!DOCTYPE html><html>"), "", "web"},
		{"desconhecido", pad("\x01\x02\x03\x04"), "", ""},
		{"curto", []byte("MZ"), "", "PE"},
	}
	for _, c := range cases {
		kind, bad := sniffContainer(c.head)
		if kind != c.kind || (c.bad == "") != (bad == "") || (c.bad != "" && !strings.Contains(bad, c.bad)) {
			t.Errorf("%s: kind=%q bad=%q; queria kind=%q bad~%q", c.name, kind, bad, c.kind, c.bad)
		}
	}
	// mpegts: sincronismo 0x47 a cada 188 bytes
	ts := make([]byte, 600)
	ts[0], ts[188], ts[376] = 0x47, 0x47, 0x47
	if kind, _ := sniffContainer(ts); kind != "mpegts" {
		t.Errorf("mpegts não reconhecido: %q", kind)
	}
}

// Saída no formato real do ffprobe para o Sintel (MKV, H.264 + AAC + legendas embutidas).
const probeSintel = `{
 "streams": [
  {"index":0,"codec_type":"video","codec_name":"h264","profile":"Main","disposition":{"attached_pic":0}},
  {"index":1,"codec_type":"audio","codec_name":"aac","profile":"LC","channels":2,"tags":{"language":"eng"}},
  {"index":2,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"eng"}},
  {"index":3,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"por"}}
 ],
 "format": {"format_name":"matroska,webm","duration":"888.000000"}
}`

func TestParseProbe(t *testing.T) {
	rep, err := parseProbe([]byte(probeSintel))
	if err != nil || !rep.OK {
		t.Fatalf("deveria aprovar: ok=%v err=%v reasons=%v", rep.OK, err, rep.Reasons)
	}
	if rep.Duration != 888 || len(rep.Streams) != 4 {
		t.Errorf("duração=%v streams=%d", rep.Duration, len(rep.Streams))
	}
	if rep.Streams[1].Lang != "eng" || rep.Streams[3].Lang != "por" || rep.Streams[1].Channels != 2 {
		t.Errorf("faixas lidas errado: %+v", rep.Streams)
	}
	if !strings.Contains(strings.Join(rep.Hints, "|"), "Matroska") {
		t.Errorf("faltou o aviso de MKV: %v", rep.Hints)
	}
}

func TestParseProbeRejectsNoVideoAndHintsWeakCodecs(t *testing.T) {
	// só áudio (ex.: um .mp3 renomeado) ou só capa (attached_pic) não é vídeo
	for _, js := range []string{
		`{"streams":[{"index":0,"codec_type":"audio","codec_name":"mp3"}],"format":{"format_name":"mp3"}}`,
		`{"streams":[{"index":0,"codec_type":"video","codec_name":"mjpeg","disposition":{"attached_pic":1}}],"format":{"format_name":"mp3"}}`,
		`{"streams":[],"format":{}}`,
	} {
		rep, err := parseProbe([]byte(js))
		if err != nil || rep.OK || len(rep.Reasons) == 0 {
			t.Errorf("deveria reprovar %s: ok=%v err=%v", js, rep.OK, err)
		}
	}

	rep, _ := parseProbe([]byte(`{"streams":[
	  {"index":0,"codec_type":"video","codec_name":"hevc"},
	  {"index":1,"codec_type":"audio","codec_name":"eac3","channels":6,"tags":{"language":"por"}}],
	  "format":{"format_name":"mov,mp4","duration":"60"}}`))
	hints := strings.Join(rep.Hints, "|")
	if !rep.OK || !strings.Contains(hints, "HEVC") || !strings.Contains(hints, "eac3 (por)") {
		t.Errorf("avisos de codec: ok=%v %v", rep.OK, rep.Hints)
	}

	if _, err := parseProbe([]byte("não é json")); err == nil {
		t.Error("JSON inválido deveria dar erro")
	}
}
