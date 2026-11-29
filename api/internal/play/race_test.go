package play

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"log/slog"
)

const (
	hashDead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashGood = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hashSlow = "cccccccccccccccccccccccccccccccccccccccc"
)

type dropLog struct {
	mu   sync.Mutex
	list []string
}

func (d *dropLog) has(ih string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, x := range d.list {
		if x == ih {
			return true
		}
	}
	return false
}

func raceService(t *testing.T) (*Service, *dropLog) {
	dl := &dropLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/drop/") {
			dl.mu.Lock()
			dl.list = append(dl.list, strings.TrimPrefix(r.URL.Path, "/api/drop/"))
			dl.mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	return &Service{Deps: Deps{Streamer: NewStreamerClient(srv.URL), Log: slog.Default()}}, dl
}

func TestRaceFirstReadyWinsAndLosersAreDropped(t *testing.T) {
	s, drops := raceService(t)
	batch := []Candidate{{}, {}}
	batch[0].InfoHash, batch[1].InfoHash = hashDead, hashGood

	started := time.Now()
	win, _ := s.race(context.Background(), batch, func(ctx context.Context, c Candidate) (*readyState, *string, outcome) {
		if c.InfoHash == hashDead { // torrent sem peers: só volta quando é cancelado (ou em 10 s)
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
			return nil, nil, outFail
		}
		time.Sleep(50 * time.Millisecond)
		return &readyState{ih: c.InfoHash}, nil, outOK
	})
	if win == nil || win.cand.InfoHash != hashGood || win.rs.ih != hashGood {
		t.Fatalf("a fonte boa deveria vencer: %+v", win)
	}
	if d := time.Since(started); d > 3*time.Second {
		t.Errorf("a corrida esperou a fonte morta: %v", d)
	}
	if !drops.has(hashDead) || drops.has(hashGood) {
		t.Errorf("só a perdedora deve ser removida do streamer: %+v", drops.list)
	}
}

func TestRaceBothFailAndSuspect(t *testing.T) {
	s, _ := raceService(t)
	batch := []Candidate{{}, {}}
	batch[0].InfoHash, batch[1].InfoHash = hashDead, hashSlow
	win, suspect := s.race(context.Background(), batch, func(ctx context.Context, c Candidate) (*readyState, *string, outcome) {
		if c.InfoHash == hashSlow {
			return nil, nil, outSuspect
		}
		return nil, nil, outFail
	})
	if win != nil || !suspect {
		t.Errorf("sem vencedora e com suspeita: win=%v suspect=%v", win, suspect)
	}
}

func TestRaceTwoReadyKeepsExactlyOne(t *testing.T) {
	s, drops := raceService(t)
	batch := []Candidate{{}, {}}
	batch[0].InfoHash, batch[1].InfoHash = hashGood, hashSlow
	win, _ := s.race(context.Background(), batch, func(ctx context.Context, c Candidate) (*readyState, *string, outcome) {
		return &readyState{ih: c.InfoHash}, nil, outOK // as duas ficam prontas
	})
	if win == nil {
		t.Fatal("deveria haver vencedora")
	}
	other := hashGood
	if win.cand.InfoHash == hashGood {
		other = hashSlow
	}
	if !drops.has(other) || drops.has(win.cand.InfoHash) {
		t.Errorf("a perdedora pronta deve ser removida e a vencedora mantida: %+v", drops.list)
	}
}

func TestRacePanicCountsAsFailure(t *testing.T) {
	s, _ := raceService(t)
	batch := []Candidate{{}, {}}
	batch[0].InfoHash, batch[1].InfoHash = hashDead, hashGood
	win, _ := s.race(context.Background(), batch, func(ctx context.Context, c Candidate) (*readyState, *string, outcome) {
		if c.InfoHash == hashDead {
			panic("boom")
		}
		return &readyState{ih: c.InfoHash}, nil, outOK
	})
	if win == nil || win.cand.InfoHash != hashGood {
		t.Errorf("o pânico de uma tentativa não pode derrubar a outra: %+v", win)
	}
}
