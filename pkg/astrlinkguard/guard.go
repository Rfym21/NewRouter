// Copyright (c) 2026 yetone. SPDX-License-Identifier: MIT.
// Adapted from github.com/yetone/magpie/internal/pii/guard at
// 05f6fd423bc5bb6f1f957a3728f29c34f7ccab53. See LICENSE.

// Package astrlinkguard runs the pinned AstrLink Guard int8 token classifier locally on CPU.
package astrlinkguard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"new-router/pkg/astrlinkguard/internal/guard"
)

const (
	Revision      = "7216b6a3b897ef903d4b1ba367ae6fb95b0fa5e4"
	maxTextBytes  = 64 << 10
	maxBatchBytes = 4 << 20
	maxBatchTexts = 4096
)

var ErrNotInstalled = errors.New("AstrLink Guard model is not installed")

var assets = [...]struct {
	name   string
	size   int64
	sha256 string
}{
	{"model_int8.onnx", 330781, "0a070d3113615e33ba3b84d6bd486f663a377c04c4b056e7381732179f51832a"},
	{"model_int8.onnx_data", 37124608, "0ba34216ceead01e0ae2dfd8e46d52b67e7aee80b04f722d9b758613a91c0067"},
	{"tokenizer.json", 1502881, "0cf3b235ef125658015a6c8026a5fe6f28088bf825101a990ec18a10200feef4"},
}

type Span struct {
	Start int
	End   int
	Label string
	Score float64
}

var local = newClassifier()

type classifier struct {
	slots   chan struct{}
	loading chan struct{}
	model   batchModel
	cache   spanCache
}

type batchModel interface {
	FindBatch(context.Context, []string) ([][]guard.Span, error)
}

func newClassifier() *classifier {
	return &classifier{slots: make(chan struct{}, guard.Cores()), loading: make(chan struct{}, 1)}
}

func Find(ctx context.Context, text string) ([]Span, error) {
	return local.find(ctx, text)
}

func FindBatch(ctx context.Context, texts []string, threshold float64) ([][]Span, error) {
	return local.findBatch(ctx, texts, threshold)
}

func (classifier *classifier) find(ctx context.Context, text string) ([]Span, error) {
	results, err := classifier.findBatch(ctx, []string{text}, guard.MinScore)
	if err != nil {
		return nil, err
	}
	return results[0], nil
}

func (classifier *classifier) findBatch(ctx context.Context, texts []string, threshold float64) ([][]Span, error) {
	if !(threshold >= 0.5 && threshold <= 0.99) {
		return nil, errors.New("AstrLink Guard threshold must be between 0.50 and 0.99")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	keys, err := textKeys(ctx, texts)
	if err != nil {
		return nil, err
	}
	known := make(map[textKey][]guard.Span, len(keys))
	evaluated := 0
	for !classifier.cache.complete(keys, known) {
		waiting, count, err := classifier.inferMissing(ctx, keys, texts, known)
		if err != nil {
			return nil, err
		}
		evaluated += count
		if waiting != nil {
			select {
			case <-waiting:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	results := make([][]Span, len(texts))
	total := 0
	for index, key := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if texts[index] != "" {
			total++
		}
		raw := known[key]
		spans := make([]Span, 0, len(raw))
		for _, span := range raw {
			if span.Score >= threshold {
				spans = append(spans, Span(span))
			}
		}
		results[index] = spans
	}
	classifier.cache.record(total, evaluated)
	return results, nil
}

func (classifier *classifier) inferMissing(ctx context.Context, keys []textKey, texts []string, known map[textKey][]guard.Span) (<-chan struct{}, int, error) {
	select {
	case classifier.slots <- struct{}{}:
		defer func() { <-classifier.slots }()
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
	indices, waiting := classifier.cache.claim(keys, known)
	if len(indices) == 0 {
		return waiting, 0, nil
	}
	defer classifier.cache.publish(keys, indices, known)
	model, err := classifier.getModel(ctx)
	if err != nil {
		return nil, 0, err
	}
	missing := make([]string, len(indices))
	for position, index := range indices {
		missing[position] = texts[index]
	}
	batch, err := model.FindBatch(ctx, missing)
	if err != nil {
		return nil, 0, err
	}
	if err := validateBatch(missing, batch); err != nil {
		return nil, 0, err
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	evaluated := 0
	for position, index := range indices {
		known[keys[index]] = batch[position]
		if texts[index] != "" {
			evaluated++
		}
	}
	return waiting, evaluated, nil
}

func (classifier *classifier) getModel(ctx context.Context) (batchModel, error) {
	select {
	case classifier.loading <- struct{}{}:
		defer func() { <-classifier.loading }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if classifier.model == nil {
		model, err := loadModel(ctx)
		if err != nil {
			return nil, err
		}
		classifier.model = model
	}
	return classifier.model, nil
}

func loadModel(ctx context.Context) (*guard.Model, error) {
	dir := strings.TrimSpace(os.Getenv("ASTRLINK_GUARD_DIR"))
	if dir == "" {
		dir = filepath.Join("data", "astrlink-guard")
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotInstalled
		} else if err != nil {
			return nil, fmt.Errorf("inspect AstrLink Guard directory: %w", err)
		}
	}
	data := make([][]byte, 0, len(assets))
	for _, asset := range assets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.Join(dir, asset.name)
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("inspect AstrLink Guard asset %s: %w", asset.name, err)
		}
		if !info.Mode().IsRegular() || info.Size() != asset.size {
			return nil, fmt.Errorf("AstrLink Guard asset %s has unexpected type or size", asset.name)
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open AstrLink Guard asset %s: %w", asset.name, err)
		}
		content := make([]byte, asset.size)
		_, readErr := io.ReadFull(file, content)
		closeErr := file.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read AstrLink Guard asset %s: %w", asset.name, readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close AstrLink Guard asset %s: %w", asset.name, closeErr)
		}
		hash := sha256.Sum256(content)
		if hex.EncodeToString(hash[:]) != asset.sha256 {
			return nil, fmt.Errorf("AstrLink Guard asset %s failed integrity validation", asset.name)
		}
		data = append(data, content)
	}
	loader, err := guard.Load(ctx, data[0], data[1], data[2])
	if err != nil {
		return nil, fmt.Errorf("load AstrLink Guard CPU model: %w", err)
	}
	return loader, nil
}
