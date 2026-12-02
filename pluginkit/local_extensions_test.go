package pluginkit

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTransformPreservesSharedConfigClientFingerprintAndStream(t *testing.T) {
	plugin, err := CompilePlugin(`
export const meta = {
  apiVersion: 1, key: "local-context", name: "Local context", version: "1.0.0", author: {name: "Test"},
  sharedConfigSchema: {type: "object", properties: {identity: {type: "string", title: "Identity", default: "shared-default"}}}
};
export function ingress(ctx) {
  return {action: "reject", code: "context", disclose: true, message: JSON.stringify({shared: ctx.shared, client: ctx.client, stream: ctx.stream})};
}`, Options{})
	require.NoError(t, err)
	shared, err := plugin.ValidateSharedConfig(json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"identity":"shared-default"}`, string(shared))
	result, err := plugin.CallTransform(context.Background(), TransformContext{
		Stage: "ingress", Stream: true, SharedConfig: plugin.SharedConfigFor(nil),
		Client: &TransformClient{Kind: "codex", Headers: map[string]string{"user-agent": "codex-test"}},
	}, TransformRequest{Body: json.RawMessage(`{}`)})
	require.NoError(t, err)
	assert.True(t, result.Disclose)
	assert.JSONEq(t, `{"shared":{"identity":"shared-default"},"client":{"kind":"codex","headers":{"user-agent":"codex-test"}},"stream":true}`, result.Message)
}
