package astrlinkguard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"new-router/pkg/astrlinkguard/internal/guard"
)

func TestFindWithoutInstallation(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("ASTRLINK_GUARD_DIR", "")
	model := newClassifier()
	if _, err := model.find(t.Context(), ""); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("missing default model directory: got %v, want ErrNotInstalled", err)
	}
	dir := filepath.Join("data", "astrlink-guard")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := model.find(t.Context(), ""); !errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrNotInstalled) {
		t.Fatalf("incomplete installation should fail closed: %v", err)
	}
	asset := assets[0]
	if err := os.WriteFile(filepath.Join(dir, asset.name), make([]byte, asset.size), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := model.find(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "integrity validation") {
		t.Fatalf("corrupt asset should fail integrity validation: %v", err)
	}
	t.Setenv("ASTRLINK_GUARD_DIR", "missing")
	if _, err := model.find(t.Context(), ""); !errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrNotInstalled) {
		t.Fatalf("missing configured directory should fail closed: %v", err)
	}
}

func TestFindDeadlineWhileWaiting(t *testing.T) {
	model := newClassifier()
	if cap(model.slots) < 1 || cap(model.slots) > 4 {
		t.Fatalf("unexpected classifier concurrency limit: %d", cap(model.slots))
	}
	for name, queue := range map[string]chan struct{}{"inference": model.slots, "load": model.loading} {
		t.Run(name, func(t *testing.T) {
			for range cap(queue) {
				queue <- struct{}{}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
			defer cancel()
			if _, err := model.find(ctx, "test"); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("timed out waiting for %s: got %v", name, err)
			}
			if len(queue) != cap(queue) {
				t.Fatalf("waiting for %s released another call's slot", name)
			}
			for range cap(queue) {
				<-queue
			}
		})
		if len(model.slots) != 0 || len(model.loading) != 0 {
			t.Fatalf("leaked classifier slot waiting for %s", name)
		}
	}
}

func TestFindLoadsAndRunsLocalModel(t *testing.T) {
	if os.Getenv("ASTRLINK_GUARD_DIR") == "" {
		t.Skip("no local AstrLink Guard test model is installed")
	}
	if _, err := Find(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if spans, err := Find(ctx, strings.Repeat("long message ", 100)); !errors.Is(err, context.DeadlineExceeded) || spans != nil {
		t.Fatalf("expected cancellation without partial spans, got %d spans, %v", len(spans), err)
	}
	for _, sample := range []struct {
		text  string
		label string
	}{
		{"Contact Alice at user@example.invalid.", "email"},
		{"My phone number is 000-000-0000.", "phone"},
		{"This is an ordinary public sample string.", ""},
	} {
		spans, err := Find(t.Context(), sample.text)
		if err != nil {
			t.Fatal(err)
		}
		matched := sample.label == "" && len(spans) == 0
		for _, span := range spans {
			if span.Start < 0 || span.End > len(sample.text) || span.Start >= span.End || strings.TrimSpace(sample.text[span.Start:span.End]) == "" || span.Score < guard.MinScore {
				t.Fatalf("invalid span: %+v", span)
			}
			matched = matched || span.Label == sample.label
		}
		if !matched {
			t.Fatalf("expected label %q, got %+v", sample.label, spans)
		}
	}
}

func TestFindRejectsOversizedAndInvalidText(t *testing.T) {
	if _, err := Find(context.Background(), strings.Repeat("a", maxTextBytes+1)); err == nil {
		t.Fatal("Find accepted oversized input")
	}
	if _, err := Find(context.Background(), string([]byte{0xff})); err == nil {
		t.Fatal("Find accepted invalid UTF-8")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Find(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("Find on a canceled context: got %v", err)
	}
}
