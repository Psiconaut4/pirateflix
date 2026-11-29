package play

import "testing"

func TestPickAudio(t *testing.T) {
	au := func(idx int, codec, lang string) StreamEntry {
		return StreamEntry{Index: idx, Type: "audio", Codec: codec, Lang: lang}
	}
	vid := StreamEntry{Index: 0, Type: "video", Codec: "h264"}
	cases := []struct {
		name    string
		streams []StreamEntry
		pref    string
		idx     int
		compat  bool
	}{
		{"AAC único: direto", []StreamEntry{vid, au(1, "aac", "eng")}, "pt", 1, false},
		{"AC3 único: compat", []StreamEntry{vid, au(1, "ac3", "eng")}, "pt", 1, true},
		{"E-AC3 pt: compat", []StreamEntry{vid, au(1, "eac3", "por")}, "pt", 1, true},
		{"pt é a segunda faixa (AAC): compat para trocar de faixa", []StreamEntry{vid, au(1, "aac", "eng"), au(2, "aac", "por")}, "pt", 2, true},
		{"pt é a primeira (AAC): direto", []StreamEntry{vid, au(1, "aac", "por"), au(2, "ac3", "eng")}, "pt", 1, false},
		{"prefere en, en é a segunda", []StreamEntry{vid, au(1, "aac", "por"), au(2, "aac", "eng")}, "en", 2, true},
		{"sem o idioma: cai na primeira", []StreamEntry{vid, au(1, "dts", "fra")}, "pt", 1, true},
		{"sem áudio", []StreamEntry{vid}, "pt", 0, false},
	}
	for _, c := range cases {
		idx, _, compat := pickAudio(&Report{Streams: c.streams}, c.pref)
		if idx != c.idx || compat != c.compat {
			t.Errorf("%s: idx=%d compat=%v, esperado idx=%d compat=%v", c.name, idx, compat, c.idx, c.compat)
		}
	}
}
