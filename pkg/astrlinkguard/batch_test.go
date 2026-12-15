package astrlinkguard

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"new-router/pkg/astrlinkguard/internal/guard"
)

type predictFunc func(context.Context, []string) ([][]guard.Span, error)

func (predict predictFunc) FindBatch(ctx context.Context, texts []string) ([][]guard.Span, error) {
	return predict(ctx, texts)
}

func TestFindBatchDeduplicatesAndFiltersCachedResults(t *testing.T) {
	classifier := newClassifier()
	var calls [][]string
	classifier.model = predictFunc(func(ctx context.Context, texts []string) ([][]guard.Span, error) {
		calls = append(calls, slices.Clone(texts))
		batch := make([][]guard.Span, len(texts))
		for index, text := range texts {
			if text != "public" {
				batch[index] = []guard.Span{{Start: 0, End: len(text), Label: "private_person", Score: 0.65}}
			}
		}
		return batch, nil
	})
	texts := []string{"测试", "public", "测试"}
	first, err := classifier.findBatch(t.Context(), texts, 0.8)
	if err != nil || !reflect.DeepEqual(first, [][]Span{{}, {}, {}}) {
		t.Fatalf("high threshold: %v, %v", first, err)
	}
	second, err := classifier.findBatch(t.Context(), texts, 0.65)
	if err != nil || len(second) != 3 || len(second[0]) != 1 || len(second[1]) != 0 || !slices.Equal(second[2], second[0]) {
		t.Fatalf("low threshold: %v, %v", second, err)
	}
	second[0][0].Score = 0
	third, err := classifier.findBatch(t.Context(), []string{"new", "测试"}, 0.5)
	if err != nil || len(third) != 2 || len(third[1]) != 1 || third[1][0].Score != 0.65 || second[2][0].Score != 0.65 {
		t.Fatalf("cache or duplicate results were mutated: %v, %v", third, err)
	}
	if !reflect.DeepEqual(calls, [][]string{{"测试", "public"}, {"new"}}) {
		t.Fatalf("unexpected model batches: %v", calls)
	}
}

func TestFindBatchLimits(t *testing.T) {
	for _, score := range []float64{0.49, 1, math.NaN(), math.Inf(1)} {
		if _, err := FindBatch(t.Context(), nil, score); err == nil {
			t.Errorf("accepted invalid score %v", score)
		}
	}
	for _, score := range []float64{0.5, 0.99} {
		if _, err := FindBatch(t.Context(), nil, score); err != nil {
			t.Errorf("rejected score %v: %v", score, err)
		}
	}
	tooLarge := make([]string, maxBatchBytes/maxTextBytes+1)
	for index := range tooLarge {
		tooLarge[index] = strings.Repeat("a", maxTextBytes)
	}
	for _, texts := range [][]string{make([]string, maxBatchTexts+1), tooLarge, {"valid", "\xff"}} {
		if _, err := textKeys(t.Context(), texts); err == nil {
			t.Error("accepted invalid batch")
		}
	}
}

func TestFindBatchSingleFlightAndCancellation(t *testing.T) {
	classifier := newClassifier()
	classifier.slots = make(chan struct{}, 3)
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	classifier.model = predictFunc(func(ctx context.Context, texts []string) ([][]guard.Span, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return make([][]guard.Span, len(texts)), nil
	})
	var group sync.WaitGroup
	read := func() {
		if _, err := classifier.find(t.Context(), "ordinary"); err != nil {
			t.Errorf("lookup failed: %v", err)
		}
	}
	group.Go(read)
	<-started
	for range 10 {
		group.Go(read)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Millisecond)
	defer cancel()
	_, err := classifier.find(ctx, "ordinary")
	close(release)
	group.Wait()
	if !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 1 || len(classifier.cache.inFlight) != 0 {
		t.Fatalf("unexpected deadline result %v, %d calls, %d outstanding", err, calls.Load(), len(classifier.cache.inFlight))
	}
}

func TestFindBatchFailureAllowsRetry(t *testing.T) {
	classifier := newClassifier()
	attempts := 0
	classifier.model = predictFunc(func(ctx context.Context, texts []string) ([][]guard.Span, error) {
		attempts++
		switch attempts {
		case 1:
			return nil, context.DeadlineExceeded
		case 2:
			return [][]guard.Span{{{Start: 0, End: 1, Score: 0.9, Label: "email"}}}, nil
		case 3:
			return nil, nil
		default:
			return [][]guard.Span{{}}, nil
		}
	})
	for index := range 4 {
		_, err := classifier.find(t.Context(), "文本")
		if (err == nil) != (index == 3) || len(classifier.cache.inFlight) != 0 {
			t.Fatalf("attempt %d unexpectedly returned %v", index+1, err)
		}
	}
}

func TestFindBatchCacheBounded(t *testing.T) {
	classifier := newClassifier()
	calls := 0
	classifier.model = predictFunc(func(ctx context.Context, texts []string) ([][]guard.Span, error) {
		calls++
		batch := make([][]guard.Span, len(texts))
		for index := range batch {
			batch[index] = []guard.Span{{Start: 0, End: 1, Label: "account", Score: 0.93}}
		}
		return batch, nil
	})
	for start := 0; start <= maxCachedTexts; start += maxBatchTexts {
		texts := make([]string, min(maxBatchTexts, maxCachedTexts-start+1))
		for index := range texts {
			texts[index] = fmt.Sprint(start + index)
		}
		if _, err := classifier.findBatch(t.Context(), texts, 0.5); err != nil {
			t.Fatal(err)
		}
	}
	before := calls
	if _, err := classifier.find(t.Context(), "0"); err != nil || calls != before+1 || len(classifier.cache.entries) != maxCachedTexts || classifier.cache.spans != maxCachedTexts {
		t.Fatalf("cache did not evict oldest item: calls %d, entries %d, spans %d, err %v", calls, len(classifier.cache.entries), classifier.cache.spans, err)
	}
}

var batchExamples = []string{
	"Public report with no personal data.",
	"📖 客户联系邮箱为 support@example.org。",
	"Contact: contact@example.org",
	"和上一行独立的中文段落。",
}

func TestFindBatchIndependentSequences(t *testing.T) {
	if os.Getenv("ASTRLINK_GUARD_DIR") == "" {
		t.Skip("no local AstrLink Guard model")
	}
	model, err := local.getModel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	texts := append(slices.Clone(batchExamples), "", strings.Repeat("apple ", 520)+"Contact: contact@example.org", "After a long window.")
	batch, err := model.FindBatch(t.Context(), texts)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch) != len(texts) || len(batch[2]) == 0 || len(batch[5]) == 0 {
		t.Fatalf("expected detections after batching and windowing: %v", batch)
	}
	for index, text := range texts {
		single, err := model.FindBatch(t.Context(), []string{text})
		if err != nil || !reflect.DeepEqual(single[0], batch[index]) {
			t.Fatalf("batch changed inference at index %d: %v, expected %v, error %v", index, batch[index], single, err)
		}
	}
}

func BenchmarkFindBatch(b *testing.B) {
	if os.Getenv("ASTRLINK_GUARD_DIR") == "" {
		b.Skip("no local AstrLink Guard model")
	}
	model, err := local.getModel(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	b.Run("individual", func(b *testing.B) {
		for b.Loop() {
			for _, text := range batchExamples {
				if _, err := model.FindBatch(b.Context(), []string{text}); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("batch", func(b *testing.B) {
		for b.Loop() {
			if _, err := model.FindBatch(b.Context(), batchExamples); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("cached", func(b *testing.B) {
		if _, err := FindBatch(b.Context(), batchExamples, 0.8); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if _, err := FindBatch(b.Context(), batchExamples, 0.8); err != nil {
				b.Fatal(err)
			}
		}
	})
}
