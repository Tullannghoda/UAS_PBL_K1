package helper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bakeorder/app/model"
)

func TestLogMailerDeliveryModes(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "mail.log")
	mailer, err := NewLogMailer(logPath, 0, 2)
	if err != nil {
		t.Fatalf("NewLogMailer error: %v", err)
	}

	ctx := context.Background()

	// Attempt 1 berhasil menulis ke file log.
	if err := mailer.Send(ctx, model.Message{
		To:      "alisya@example.com",
		Subject: "Pesanan Diterima",
		Body:    "Kue sedang dijadwalkan",
	}); err != nil {
		t.Fatalf("first Send unexpected error: %v", err)
	}

	// Attempt 2 gagal sementara karena failEvery=2.
	err = mailer.Send(ctx, model.Message{
		To:      "alisya@example.com",
		Subject: "Pesanan Diproses",
		Body:    "Kue mulai dibuat",
	})
	if !errors.Is(err, ErrTemporaryDelivery) {
		t.Fatalf("expected ErrTemporaryDelivery, got %v", err)
	}

	// Domain .invalid harus gagal permanen tanpa retry.
	err = mailer.Send(ctx, model.Message{
		To:      "salah@kampus.invalid",
		Subject: "Tes",
		Body:    "Tes",
	})
	if !errors.Is(err, ErrPermanentDelivery) {
		t.Fatalf("expected ErrPermanentDelivery, got %v", err)
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read mail.log error: %v", err)
	}
	if !strings.Contains(string(raw), "alisya@example.com") {
		t.Fatalf("expected mail.log to contain recipient, got %q", string(raw))
	}
}
