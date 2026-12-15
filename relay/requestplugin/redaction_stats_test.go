package requestplugin

import (
	"sync"
	"testing"
	"time"

	"new-router/common"
	"new-router/pkg/astrlinkguard"
	"new-router/pkg/jsplugin"
	relaycommon "new-router/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRedactionStatsScopeAndPrivacy(test *testing.T) {
	counters := newRedactionCounters()
	initial := counters.snapshot()
	require.Positive(test, initial.Since)
	require.NotNil(test, initial.Categories)
	require.NotNil(test, initial.Filtered)
	require.Zero(test, initial.AverageMS)
	const private = "sensitive_test_content"
	step := relaycommon.RequestPluginStep{
		Plugin: "newrouter-redact", Stage: StageIngress, Action: "continue",
		Instance: private, Name: private, RuleID: private, Error: private,
		Findings: []relaycommon.RequestPluginFinding{
			{Category: "term", Rule: private, Count: 2},
			{Category: "email", Count: -1},
			{Category: private, Count: 1},
		},
	}
	counters.observe(step, 500*time.Microsecond)
	step.Findings = nil
	step.Action = "reject"
	counters.observe(step, 2500*time.Microsecond)
	step.Action = "fail"
	counters.observe(step, 3*time.Millisecond)
	step.Stage = StageEgress
	counters.observe(step, time.Second)
	step.Stage, step.Plugin = StageIngress, "other-plugin"
	counters.observe(step, time.Second)
	step.Plugin, step.Action = "newrouter-redact", "unchecked"
	counters.observe(step, time.Second)
	counters.filtered(private)
	counters.filtered("private_person")
	counters.image()
	counters.covered(3)
	counters.covered(-1)
	counters.restored(true)
	result := counters.snapshot()
	require.Len(test, result.Recent, 3)
	assert.Equal(test, "fail", result.Recent[0].Action)
	assert.Equal(test, "reject", result.Recent[1].Action)
	assert.Equal(test, uint64(2), result.Recent[2].Matched)
	assert.Equal(test, 0.5, result.Recent[2].Elapsed)
	assert.Equal(test, RedactionStats{
		Since: initial.Since, Checks: 3, Rejected: 1, Failed: 1,
		AverageMS: 2, MaxMS: 3, Restored: 1, Images: 1, CoveredLines: 3,
		HistoryRestored: 1, Recent: result.Recent,
		Categories: map[string]uint64{"term": 2}, Filtered: map[string]uint64{"private_person": 1},
	}, result)
	data, err := common.Marshal(result)
	require.NoError(test, err)
	assert.NotContains(test, string(data), private)
	assert.Empty(test, initial.Categories)
	assert.Empty(test, initial.Filtered)
	clear(result.Categories)
	clear(result.Filtered)
	assert.NotEmpty(test, counters.snapshot().Categories)
	assert.NotEmpty(test, counters.snapshot().Filtered)
}

func TestRedactionStatsContract(test *testing.T) {
	plugin, found := jsplugin.DefaultRegistry.Generation().Get("newrouter-redact")
	require.True(test, found)
	labels := gjson.GetBytes(plugin.Meta.ConfigSchemaJSON(), "properties.actions.items.properties.category.enum").Array()
	require.NotEmpty(test, labels)
	for _, label := range labels {
		assert.True(test, redactionCategory(label.Str), label.Str)
	}
	stats := GetRedactionStats()
	hits, evaluated := astrlinkguard.CacheStats()
	assert.Equal(test, hits, stats.GuardHits)
	assert.Equal(test, evaluated, stats.GuardEvaluated)
	data, err := common.Marshal(stats)
	require.NoError(test, err)
	fields := gjson.ParseBytes(data).Map()
	assert.Len(test, fields, 15)
	assert.True(test, fields["recent"].IsArray())
	assert.Equal(test, gjson.Number, fields["history_restored"].Type)
	for _, key := range []string{"since", "checks", "rejected", "failed", "average_ms", "max_ms", "guard_hits", "guard_evaluated", "restored", "images", "covered_lines"} {
		assert.Equal(test, gjson.Number, fields[key].Type, key)
	}
	assert.True(test, fields["categories"].IsObject())
	assert.True(test, fields["filtered"].IsObject())
}

func TestRedactionStatsRequestRoundTrip(test *testing.T) {
	setupNewRouterRedact(test)
	before := GetRedactionStats()
	chat := redactedChat(test, 5, 9, redactEmail)
	assert.Equal(test, redactEmail, sessionAnswer(chat, chat.text))
	after := GetRedactionStats()
	assert.Equal(test, before.Checks+1, after.Checks)
	assert.Equal(test, before.Categories["email"]+1, after.Categories["email"])
	assert.Equal(test, before.Restored+1, after.Restored)
	assert.Greater(test, after.AverageMS, 0.0)
	assert.GreaterOrEqual(test, after.MaxMS, after.AverageMS)
}

func TestRedactionStatsConcurrent(test *testing.T) {
	counters := newRedactionCounters()
	step := relaycommon.RequestPluginStep{
		Plugin: "newrouter-redact", Stage: StageIngress, Action: "continue",
		Findings: []relaycommon.RequestPluginFinding{{Category: "email", Count: 2}},
	}
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			for range 64 {
				counters.observe(step, 250*time.Microsecond)
				counters.filtered("private_person")
				counters.image()
				counters.covered(3)
				counters.restored(false)
				stats := counters.snapshot()
				assert.Equal(test, stats.Checks*2, stats.Categories["email"])
			}
		})
	}
	workers.Wait()
	stats := counters.snapshot()
	assert.Equal(test, uint64(512), stats.Checks)
	require.Len(test, stats.Recent, 20)
	for index, check := range stats.Recent {
		assert.Equal(test, stats.Checks-uint64(index), check.Sequence)
	}
	stats.Recent[0].Action = "modified"
	assert.Equal(test, "continue", counters.snapshot().Recent[0].Action)
	assert.Equal(test, 0.25, stats.AverageMS)
	assert.Equal(test, stats.Checks, stats.Restored)
	assert.Equal(test, stats.Checks, stats.Images)
	assert.Equal(test, stats.Checks*3, stats.CoveredLines)
	assert.Equal(test, stats.Checks, stats.Filtered["private_person"])
}
