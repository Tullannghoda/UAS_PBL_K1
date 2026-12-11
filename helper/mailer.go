package helper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bakeorder/app/model"
)

var (
	ErrTemporaryDelivery = errors.New("pengiriman gagal sementara")
	ErrPermanentDelivery = errors.New("pengiriman gagal permanen")
)

type Mailer interface {
	Send(ctx context.Context, msg model.Message) error
}

type LogMailer struct {
	mu        sync.Mutex
	path      string
	delay     time.Duration
	failEvery int64
	attempts  atomic.Int64
}

func NewLogMailer(path string, delay time.Duration, failEvery int) (Mailer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("menyiapkan folder log email: %w", err)
	}
	return &LogMailer{
		path:      path,
		delay:     delay,
		failEvery: int64(failEvery),
	}, nil
}

func (m *LogMailer) Send(ctx context.Context, msg model.Message) error {
	if m.delay > 0 {
		timer := time.NewTimer(m.delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}

	to := strings.TrimSpace(msg.To)
	if to == "" || strings.HasSuffix(strings.ToLower(to), ".invalid") {
		return fmt.Errorf("%w: alamat tujuan %q tidak dapat menerima email", ErrPermanentDelivery, msg.To)
	}

	attempt := m.attempts.Add(1)
	if m.failEvery > 0 && attempt%m.failEvery == 0 {
		return fmt.Errorf("%w: server email sibuk pada attempt %d", ErrTemporaryDelivery, attempt)
	}

	line := fmt.Sprintf("[%s] to=%s subject=%q body=%q\n",
		time.Now().Format(time.RFC3339), to, msg.Subject, msg.Body)

	m.mu.Lock()
	defer m.mu.Unlock()

	f, err := os.OpenFile(m.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("membuka log email: %w", err)
	}
	defer f.Close()

	if _, err := f.WriteString(line); err != nil {
		return fmt.Errorf("menulis log email: %w", err)
	}
	return nil
}
