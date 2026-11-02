package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bioodev/onedrop/internal/api"
)

// progress pinta una barra simple en stderr. Si stderr no es un terminal no
// imprime nada: la salida útil del CLI va por stdout.
type progress struct {
	label string
	total int64
	done  atomic.Int64
	start time.Time
	tty   bool

	stopOnce sync.Once
	stop     chan struct{}
	wg       sync.WaitGroup
}

func newProgress(label string, total int64) *progress {
	return &progress{
		label: label,
		total: total,
		start: time.Now(),
		tty:   isTTY(os.Stderr),
		stop:  make(chan struct{}),
	}
}

func (p *progress) startTicker() {
	if !p.tty {
		return
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		t := time.NewTicker(150 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-t.C:
				p.render(false)
			}
		}
	}()
}

func (p *progress) finish() {
	p.stopOnce.Do(func() { close(p.stop) })
	p.wg.Wait()
	if p.tty {
		p.render(true)
		fmt.Fprintln(os.Stderr)
	}
}

// Write acumula los bytes transferidos; se usa con io.TeeReader.
func (p *progress) Write(b []byte) (int, error) {
	p.done.Add(int64(len(b)))
	return len(b), nil
}

func (p *progress) render(final bool) {
	done := p.done.Load()
	if done > p.total {
		done = p.total
	}
	pct := 0.0
	if p.total > 0 {
		pct = float64(done) / float64(p.total) * 100
	}
	elapsed := time.Since(p.start).Seconds()
	rate := 0.0
	if elapsed > 0.1 {
		rate = float64(done) / elapsed
	}

	line := fmt.Sprintf("\r\x1b[K%s %5.1f%%  %s / %s  %s/s",
		p.label, pct, api.HumanSize(done), api.HumanSize(p.total), api.HumanSize(int64(rate)))
	if final {
		line = strings.Replace(line, "\r", "", 1)
	}
	fmt.Fprint(os.Stderr, line)
}

func isTTY(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

var _ io.Writer = (*progress)(nil)
