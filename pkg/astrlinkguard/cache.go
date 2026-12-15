package astrlinkguard

import (
	"container/list"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"sync"
	"unicode/utf8"

	"new-router/pkg/astrlinkguard/internal/guard"
)

const (
	maxCachedTexts = 8192
	maxCachedSpans = 65536
)

type textKey [sha256.Size]byte

var cacheKey = func() textKey {
	var key textKey
	rand.Read(key[:])
	return key
}()

func textKeys(ctx context.Context, texts []string) ([]textKey, error) {
	if len(texts) > maxBatchTexts {
		return nil, errors.New("too many texts in AstrLink Guard batch")
	}
	keys := make([]textKey, len(texts))
	digest := hmac.New(sha256.New, cacheKey[:])
	remaining := maxBatchBytes
	for index, text := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(text) > maxTextBytes || len(text) > remaining || !utf8.ValidString(text) {
			return nil, errors.New("text exceeds the local classifier limit or is not UTF-8")
		}
		remaining -= len(text)
		digest.Reset()
		digest.Write([]byte(text))
		digest.Sum(keys[index][:0])
	}
	return keys, nil
}

func validateBatch(texts []string, batch [][]guard.Span) error {
	if len(batch) != len(texts) {
		return errors.New("model returned an invalid batch size")
	}
	for index, spans := range batch {
		text := texts[index]
		for _, span := range spans {
			if span.Start < 0 || span.End <= span.Start || span.End > len(text) || !utf8.ValidString(text[span.Start:span.End]) || !(span.Score >= 0 && span.Score <= 1) {
				return errors.New("model returned an invalid span")
			}
		}
	}
	return nil
}

type cacheEntry struct {
	key   textKey
	spans []guard.Span
}

type spanCache struct {
	mu        sync.Mutex
	entries   map[textKey]*list.Element
	recent    list.List
	spans     int
	inFlight  map[textKey]chan struct{}
	hits      uint64
	evaluated uint64
}

func CacheStats() (hits, evaluated uint64) {
	local.cache.mu.Lock()
	defer local.cache.mu.Unlock()
	return local.cache.hits, local.cache.evaluated
}

func (cache *spanCache) record(total, evaluated int) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.hits += uint64(total - evaluated)
	cache.evaluated += uint64(evaluated)
}

func (cache *spanCache) lookup(key textKey, known map[textKey][]guard.Span) bool {
	if _, found := known[key]; found {
		return true
	}
	entry := cache.entries[key]
	if entry == nil {
		return false
	}
	cache.recent.MoveToFront(entry)
	known[key] = entry.Value.(cacheEntry).spans
	return true
}

func (cache *spanCache) complete(keys []textKey, known map[textKey][]guard.Span) bool {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, key := range keys {
		if !cache.lookup(key, known) {
			return false
		}
	}
	return true
}

func (cache *spanCache) claim(keys []textKey, known map[textKey][]guard.Span) ([]int, <-chan struct{}) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.inFlight == nil {
		cache.inFlight = make(map[textKey]chan struct{})
		cache.entries = make(map[textKey]*list.Element)
	}
	var indices []int
	var waiting chan struct{}
	ready := make(chan struct{})
	for index, key := range keys {
		if cache.lookup(key, known) {
			continue
		}
		if pending := cache.inFlight[key]; pending != nil {
			if pending != ready {
				waiting = pending
			}
			continue
		}
		indices = append(indices, index)
		cache.inFlight[key] = ready
	}
	return indices, waiting
}

func (cache *spanCache) publish(keys []textKey, indices []int, known map[textKey][]guard.Span) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	defer close(cache.inFlight[keys[indices[0]]])
	for _, index := range indices {
		key := keys[index]
		delete(cache.inFlight, key)
		spans, ok := known[key]
		if !ok || len(spans) > maxCachedSpans {
			continue
		}
		cache.spans += len(spans)
		cache.entries[key] = cache.recent.PushFront(cacheEntry{key, spans})
		for cache.spans > maxCachedSpans || cache.recent.Len() > maxCachedTexts {
			oldest := cache.recent.Remove(cache.recent.Back()).(cacheEntry)
			cache.spans -= len(oldest.spans)
			delete(cache.entries, oldest.key)
		}
	}
}
