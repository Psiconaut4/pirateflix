package main

import (
	"reflect"
	"strings"
	"testing"
)

const probeWithSubs = `{
 "streams": [
  {"index":0,"codec_type":"video","codec_name":"h264"},
  {"index":1,"codec_type":"audio","codec_name":"aac","channels":2,"tags":{"language":"eng"}},
  {"index":2,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"eng"}},
  {"index":3,"codec_type":"subtitle","codec_name":"hdmv_pgs_subtitle","tags":{"language":"por"}},
  {"index":4,"codec_type":"subtitle","codec_name":"ass","tags":{"language":"por","title":"Brazilian"}},
  {"index":5,"codec_type":"subtitle","codec_name":"dvd_subtitle","tags":{"language":"spa"}}
 ],
 "format": {"format_name":"matroska,webm","duration":"100"}
}`

func TestSubtitleTracksConvertible(t *testing.T) {
	rep, err := parseProbe([]byte(probeWithSubs))
	if err != nil || !rep.OK {
		t.Fatalf("ok=%v err=%v", rep.OK, err)
	}
	// só as de texto (subrip, ass); PGS e DVD são imagem e não convertem para WebVTT
	if got := convertibleSubTracks(rep); !reflect.DeepEqual(got, []int{2, 4}) {
		t.Errorf("faixas convertíveis = %v; queria [2 4]", got)
	}
	var br *streamInfo
	for i := range rep.Streams {
		if rep.Streams[i].Index == 4 {
			br = &rep.Streams[i]
		}
	}
	if br == nil || br.Lang != "por" || br.Title != "Brazilian" || !br.Convertible {
		t.Errorf("faixa 4 lida errado: %+v", br)
	}
}

func TestConvertibleSubTracksLimit(t *testing.T) {
	var rep fileReport
	for i := 0; i < 50; i++ {
		rep.Streams = append(rep.Streams, streamInfo{Index: i, Type: "subtitle", Convertible: true})
	}
	if got := convertibleSubTracks(rep); len(got) != maxSubTracks {
		t.Errorf("deveria limitar a %d faixas, veio %d", maxSubTracks, len(got))
	}
}

func TestParseProbeTruncatesLongTitle(t *testing.T) {
	long := strings.Repeat("á", 200)
	rep, _ := parseProbe([]byte(`{"streams":[{"index":0,"codec_type":"video","codec_name":"h264"},
	  {"index":1,"codec_type":"subtitle","codec_name":"subrip","tags":{"TITLE":"` + long + `"}}],"format":{}}`))
	title := rep.Streams[1].Title
	if len([]rune(title)) > 61 || !strings.HasSuffix(title, "…") {
		t.Errorf("título deveria ser cortado em 60 caracteres: %q", title)
	}
}

func TestFFmpegSubArgs(t *testing.T) {
	args := ffmpegSubArgs("http://127.0.0.1:8080/stream/abc?file=0", "tok", "/data/x/_p4subs/0", []int{2, 4})
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-headers X-P4-Verify: tok\r\n -i http://127.0.0.1:8080/stream/abc?file=0",
		"-map 0:2 -c:s webvtt -f webvtt",
		"-map 0:4 -c:s webvtt -f webvtt",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("faltou %q em: %q", want, joined)
		}
	}
	if !strings.HasSuffix(args[len(args)-1], "4.vtt") || !strings.Contains(args[len(args)-1], "_p4subs") {
		t.Errorf("a última saída deveria ser <dir>/4.vtt: %q", args[len(args)-1])
	}
	// um -i só: o arquivo é lido uma vez para todas as faixas
	if strings.Count(joined, " -i ") != 1 {
		t.Errorf("deveria haver uma única entrada: %q", joined)
	}
}
