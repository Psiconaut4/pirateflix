package auth

import (
	"sync"
	"time"
)

// Limiter limita tentativas de login por chave (IP ou usuário) com espera crescente: as primeiras
// `free` falhas não esperam; da falha free+1 em diante a espera dobra a cada nova falha
// (base, 2*base, 4*base...) até o teto `max`. As falhas são esquecidas depois de `reset` sem novas
// falhas, e um login com sucesso zera a chave. Fica em memória: reiniciar a api zera os contadores.
type Limiter struct {
	mu    sync.Mutex
	free  int
	base  time.Duration
	max   time.Duration
	reset time.Duration
	now   func() time.Time
	m     map[string]*limitEntry
}

type limitEntry struct {
	fails        int
	last         time.Time
	blockedUntil time.Time
}

func NewLimiter(free int, base, max, reset time.Duration) *Limiter {
	return &Limiter{free: free, base: base, max: max, reset: reset, now: time.Now, m: map[string]*limitEntry{}}
}

// Check devolve quanto falta esperar para esta chave tentar de novo (0 = liberado).
func (l *Limiter) Check(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.m[key]
	if !ok {
		return 0
	}
	now := l.now()
	if now.Sub(e.last) > l.reset && !now.Before(e.blockedUntil) {
		delete(l.m, key)
		return 0
	}
	if now.Before(e.blockedUntil) {
		return e.blockedUntil.Sub(now)
	}
	return 0
}

// Fail registra uma tentativa errada e calcula a próxima espera.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.m) > 5000 {
		l.sweepLocked(now)
	}
	e, ok := l.m[key]
	if !ok {
		e = &limitEntry{}
		l.m[key] = e
	}
	if now.Sub(e.last) > l.reset {
		e.fails = 0
	}
	e.fails++
	e.last = now
	if e.fails > l.free {
		e.blockedUntil = now.Add(l.wait(e.fails - l.free))
	}
}

// Success zera a chave (login correto).
func (l *Limiter) Success(key string) {
	l.mu.Lock()
	delete(l.m, key)
	l.mu.Unlock()
}

// wait: n-ésima falha acima do limite gratuito: base * 2^(n-1), limitada a max.
func (l *Limiter) wait(n int) time.Duration {
	if n > 30 { // evita estouro do deslocamento
		return l.max
	}
	d := l.base << (n - 1)
	if d <= 0 || d > l.max {
		return l.max
	}
	return d
}

func (l *Limiter) sweepLocked(now time.Time) {
	for k, e := range l.m {
		if now.Sub(e.last) > l.reset && !now.Before(e.blockedUntil) {
			delete(l.m, k)
		}
	}
}
