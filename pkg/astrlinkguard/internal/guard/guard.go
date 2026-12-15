// Copyright (c) 2026 yetone. SPDX-License-Identifier: MIT.
// Adapted from github.com/yetone/magpie/internal/pii/guard at
// 05f6fd423bc5bb6f1f957a3728f29c34f7ccab53. See ../../LICENSE.

// Package guard evaluates the pinned AstrLink Guard int8 token classifier on CPU.
package guard

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sync/atomic"
)

var labels = []string{"O",
	"B-email", "I-email", "B-phone", "I-phone", "B-account", "I-account",
	"B-payment_card", "I-payment_card", "B-ip_address", "I-ip_address",
	"B-url", "I-url", "B-common_secret", "I-common_secret",
	"B-private_address", "I-private_address", "B-private_date", "I-private_date",
	"B-private_person", "I-private_person"}

const (
	window  = maxPos - 2
	overlap = 128
)

type Model struct {
	tok *tokenizer
	net *net
}

type Span struct {
	Start, End int
	Label      string
	Score      float64
}

const MinScore = 0.8

func Cores() int {
	return max(1, min(4, runtime.GOMAXPROCS(0)/2))
}

var cores = make(chan struct{}, Cores())

func Load(ctx context.Context, model, external, tokenizer []byte) (*Model, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tok, err := loadTokenizer(tokenizer)
	if err != nil {
		return nil, fmt.Errorf("tokenizer: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nt, err := loadNet(ctx, model, external)
	if err != nil {
		return nil, fmt.Errorf("model: %w", err)
	}
	if nt.labels != len(labels) {
		return nil, fmt.Errorf("model has %d labels, expected %d", nt.labels, len(labels))
	}
	return &Model{tok: tok, net: nt}, nil
}

func take(ctx context.Context) (int, error) {
	select {
	case cores <- struct{}{}:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	count := 1
	for count < cap(cores) {
		select {
		case cores <- struct{}{}:
			count++
		default:
			return count, nil
		}
	}
	return count, nil
}

func give(count int) {
	for range count {
		<-cores
	}
}

type prediction struct {
	label, margin int
	probability   float64
}

type sequence struct {
	textIndex  int
	tokens     []token
	result     []prediction
	start, end int
}

func (model *Model) FindBatch(ctx context.Context, texts []string) ([][]Span, error) {
	results := make([][]Span, len(texts))
	var pending []sequence
	rows := 0
	for textIndex, text := range texts {
		tokens := model.tok.encode(ctx, text)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result := make([]prediction, len(tokens))
		for start := 0; start < len(tokens); start += window - overlap {
			end := min(start+window, len(tokens))
			length := end - start + 2
			if rows+length > maxPos {
				if err := model.infer(ctx, pending, rows, results); err != nil {
					return nil, err
				}
				clear(pending)
				pending, rows = pending[:0], 0
			}
			pending = append(pending, sequence{textIndex, tokens, result, start, end})
			rows += length
			if end == len(tokens) {
				break
			}
		}
	}
	if rows > 0 {
		if err := model.infer(ctx, pending, rows, results); err != nil {
			return nil, err
		}
	}
	return results, ctx.Err()
}

func (model *Model) infer(ctx context.Context, batch []sequence, rows int, results [][]Span) error {
	procs, err := take(ctx)
	if err != nil {
		return err
	}
	defer give(procs)
	ids := make([]int, 0, rows)
	lengths := make([]int, len(batch))
	for index, part := range batch {
		lengths[index] = part.end - part.start + 2
		ids = append(ids, 0)
		for _, token := range part.tokens[part.start:part.end] {
			ids = append(ids, token.id)
		}
		ids = append(ids, 2)
	}
	logits, err := model.net.logits(ctx, ids, lengths, procs)
	if err != nil {
		return err
	}
	for index, part := range batch {
		part.read(logits)
		if part.end == len(part.tokens) {
			results[part.textIndex] = decode(part.tokens, part.result)
		}
		logits = logits[lengths[index]*len(labels):]
	}
	return ctx.Err()
}

func (part sequence) read(logits []float32) {
	for index := part.start; index < part.end; index++ {
		margin := min(index-part.start+1, part.end-index)
		if margin <= part.result[index].margin {
			continue
		}
		rowStart := (index - part.start + 1) * len(labels)
		row := logits[rowStart : rowStart+len(labels)]
		best, maximum := 0, row[0]
		for candidate, score := range row {
			if score > maximum {
				best, maximum = candidate, score
			}
		}
		var sum float64
		for _, score := range row {
			sum += math.Exp(float64(score - maximum))
		}
		part.result[index] = prediction{best, margin, 1 / sum}
	}
}

type carried struct{ p atomic.Pointer[any] }

func (c *carried) catch() {
	if value := recover(); value != nil {
		c.p.CompareAndSwap(nil, &value)
	}
}

func (c *carried) rethrow() {
	if value := c.p.Load(); value != nil {
		panic(*value)
	}
}

func decode(tokens []token, result []prediction) []Span {
	var spans []Span
	current := -1
	for index, token := range tokens {
		if token.start == token.end {
			continue
		}
		tag := labels[result[index].label]
		if tag == "O" {
			current = -1
			continue
		}
		kind := tag[2:]
		if tag[0] == 'B' || current < 0 || spans[current].Label != kind {
			spans = append(spans, Span{token.start, token.end, kind, result[index].probability})
			current = len(spans) - 1
			continue
		}
		spans[current].End = token.end
		spans[current].Score = min(spans[current].Score, result[index].probability)
	}
	return spans
}
