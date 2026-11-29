package main

import (
	"strings"
	"testing"
)

const sampleVTT = "WEBVTT\n\nNOTE comentário\n\n1\n00:00:01.000 --> 00:00:02.500 align:start\nPrimeira\n\n01:05.250 --> 01:07.000\nSegunda\nem duas linhas\n\n01:00:00.000 --> 01:00:01.000\nUma hora\n\n"

func TestShiftVTTLater(t *testing.T) {
	got := string(shiftVTT([]byte(sampleVTT), 1500))
	for _, want := range []string{
		"WEBVTT\n\nNOTE comentário\n\n",
		"00:00:02.500 --> 00:00:04.000 align:start\nPrimeira",
		"00:01:06.750 --> 00:01:08.500\nSegunda\nem duas linhas", // cue sem horas vira HH:MM:SS.mmm
		"01:00:01.500 --> 01:00:02.500\nUma hora",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("faltou %q em:\n%s", want, got)
		}
	}
}

func TestShiftVTTEarlierClampsAndDrops(t *testing.T) {
	got := string(shiftVTT([]byte(sampleVTT), -3000))
	if strings.Contains(got, "Primeira") {
		t.Errorf("cue que termina antes de 0 deve sumir:\n%s", got)
	}
	if !strings.Contains(got, "00:01:02.250 --> 00:01:04.000\nSegunda") {
		t.Errorf("adiantar 3 s errado:\n%s", got)
	}

	// início negativo mas fim positivo: o início vira 0 e o cue continua
	got = string(shiftVTT([]byte(sampleVTT), -1500))
	if !strings.Contains(got, "00:00:00.000 --> 00:00:01.000 align:start\nPrimeira") {
		t.Errorf("início negativo deveria ir a zero:\n%s", got)
	}
}

func TestShiftVTTZeroAndCRLF(t *testing.T) {
	if got := shiftVTT([]byte(sampleVTT), 0); string(got) != sampleVTT {
		t.Error("offset 0 não pode alterar nada")
	}
	crlf := strings.ReplaceAll(sampleVTT, "\n", "\r\n")
	if got := string(shiftVTT([]byte(crlf), 1000)); !strings.Contains(got, "00:00:02.000 --> 00:00:03.500") {
		t.Errorf("CRLF não tratado:\n%s", got)
	}
}

func TestDecodeCP1252(t *testing.T) {
	// "lâmina", aspas curvas (0x93/0x94), travessão (0x97), "più" com byte indefinido 0x9D
	in := []byte{'l', 0xE2, 'm', 'i', 'n', 'a', ' ', 0x93, 'x', 0x94, ' ', 0x97, ' ', 'p', 'i', 0x9D, '!'}
	out, dropped := decodeCP1252(in)
	if string(out) != "lâmina “x” — pi!" || dropped != 1 {
		t.Errorf("out=%q dropped=%d", out, dropped)
	}
}
