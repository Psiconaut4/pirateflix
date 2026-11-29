package play

import (
	"context"
	"time"
)

type raceWin struct {
	rs     *readyState
	notice *string
	cand   Candidate
}

// tryFunc tenta uma fonte (no serviço, é Service.attempt já com os argumentos fixados).
type tryFunc func(ctx context.Context, c Candidate) (*readyState, *string, outcome)

// race tenta as fontes do lote ao mesmo tempo. A primeira que ficar pronta vence; as demais são
// canceladas e seus torrents removidos do streamer. suspect indica que alguma fonte pediu confirmação.
func (s *Service) race(ctx context.Context, batch []Candidate, try tryFunc) (win *raceWin, suspect bool) {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type result struct {
		i      int
		rs     *readyState
		notice *string
		out    outcome
	}
	ch := make(chan result, len(batch))
	for i, c := range batch {
		go func(i int, c Candidate) {
			defer func() { // um pânico numa tentativa não derruba as outras
				if r := recover(); r != nil {
					ch <- result{i: i, out: outFail}
				}
			}()
			rs, n, out := try(rctx, c)
			ch <- result{i, rs, n, out}
		}(i, c)
	}

	winIdx := -1
	for range batch {
		r := <-ch
		switch r.out {
		case outSuspect:
			suspect = true
		case outOK:
			if win == nil {
				win, winIdx = &raceWin{rs: r.rs, notice: r.notice, cand: batch[r.i]}, r.i
				cancel() // as outras voltam logo: as chamadas ao streamer respeitam o contexto
			}
		}
	}

	// Descarta o que não venceu (o que já falhou foi removido por attempt; remover de novo é inofensivo).
	if win != nil || ctx.Err() == nil {
		dctx, dc := context.WithTimeout(context.Background(), 5*time.Second)
		defer dc()
		for i, c := range batch {
			if i != winIdx {
				s.Streamer.Drop(dctx, c.InfoHash)
			}
		}
	}
	return win, suspect
}
