package requestplugin

import (
	"maps"
	"sync"
	"time"

	"new-router/pkg/astrlinkguard"
	relaycommon "new-router/relay/common"
)

type RedactionCheck struct {
	Sequence uint64  `json:"sequence"`
	Time     int64   `json:"time"`
	Action   string  `json:"action"`
	Matched  uint64  `json:"matched"`
	Elapsed  float64 `json:"elapsed_ms"`
}

type RedactionStats struct {
	Since           int64             `json:"since"`
	Checks          uint64            `json:"checks"`
	Rejected        uint64            `json:"rejected"`
	Failed          uint64            `json:"failed"`
	AverageMS       float64           `json:"average_ms"`
	MaxMS           float64           `json:"max_ms"`
	GuardHits       uint64            `json:"guard_hits"`
	GuardEvaluated  uint64            `json:"guard_evaluated"`
	Restored        uint64            `json:"restored"`
	HistoryRestored uint64            `json:"history_restored"`
	Images          uint64            `json:"images"`
	CoveredLines    uint64            `json:"covered_lines"`
	Categories      map[string]uint64 `json:"categories"`
	Filtered        map[string]uint64 `json:"filtered"`
	Recent          []RedactionCheck  `json:"recent"`
}

type redactionCounters struct {
	mu      sync.Mutex
	stats   RedactionStats
	totalMS float64
	recent  [20]RedactionCheck
}

var redactionStats = newRedactionCounters()

func newRedactionCounters() *redactionCounters {
	return &redactionCounters{stats: RedactionStats{
		Since:      time.Now().Unix(),
		Categories: make(map[string]uint64),
		Filtered:   make(map[string]uint64),
	}}
}

func redactionCategory(label string) bool {
	switch label {
	case "api_key", "password", "private_key", "email", "phone", "id_card", "bank_card",
		"ipv4", "ipv6", "mac", "passport", "iban", "home", "userhost", "bucket", "zh_name", "ssn", "birthday", "serial",
		"private_person", "private_address", "private_date", "account", "payment_card",
		"common_secret", "ip_address", "url", "term", "custom":
		return true
	}
	return false
}

func (counters *redactionCounters) observe(step relaycommon.RequestPluginStep, elapsed time.Duration) {
	if step.Stage != StageIngress || step.Plugin != "newrouter-redact" {
		return
	}
	counters.mu.Lock()
	defer counters.mu.Unlock()
	switch step.Action {
	case "reject":
		counters.stats.Rejected++
	case "fail":
		counters.stats.Failed++
	case "continue":
	default:
		return
	}
	counters.stats.Checks++
	milliseconds := float64(elapsed) / float64(time.Millisecond)
	counters.totalMS += milliseconds
	counters.stats.MaxMS = max(counters.stats.MaxMS, milliseconds)
	check := RedactionCheck{Sequence: counters.stats.Checks, Time: time.Now().Unix(), Action: step.Action, Elapsed: milliseconds}
	for _, finding := range step.Findings {
		if finding.Count > 0 && redactionCategory(finding.Category) {
			counters.stats.Categories[finding.Category] += uint64(finding.Count)
			check.Matched += uint64(finding.Count)
		}
	}
	counters.recent[(check.Sequence-1)%uint64(len(counters.recent))] = check
}

func (counters *redactionCounters) filtered(label string) {
	if redactionCategory(label) {
		counters.mu.Lock()
		counters.stats.Filtered[label]++
		counters.mu.Unlock()
	}
}

func (counters *redactionCounters) restored(history bool) {
	counters.mu.Lock()
	counters.stats.Restored++
	if history {
		counters.stats.HistoryRestored++
	}
	counters.mu.Unlock()
}

func (counters *redactionCounters) image() {
	counters.mu.Lock()
	counters.stats.Images++
	counters.mu.Unlock()
}

func (counters *redactionCounters) covered(lines int) {
	if lines > 0 {
		counters.mu.Lock()
		counters.stats.CoveredLines += uint64(lines)
		counters.mu.Unlock()
	}
}

func (counters *redactionCounters) snapshot() RedactionStats {
	counters.mu.Lock()
	defer counters.mu.Unlock()
	stats := counters.stats
	stats.Categories = maps.Clone(stats.Categories)
	stats.Filtered = maps.Clone(stats.Filtered)
	capacity := uint64(len(counters.recent))
	stats.Recent = make([]RedactionCheck, min(stats.Checks, capacity))
	for index := range stats.Recent {
		stats.Recent[index] = counters.recent[(stats.Checks-1-uint64(index))%capacity]
	}
	if stats.Checks > 0 {
		stats.AverageMS = counters.totalMS / float64(stats.Checks)
	}
	return stats
}

func GetRedactionStats() RedactionStats {
	stats := redactionStats.snapshot()
	stats.GuardHits, stats.GuardEvaluated = astrlinkguard.CacheStats()
	return stats
}
