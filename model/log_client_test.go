package model

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"new-router/common"
	"new-router/pkg/clientua"
	"new-router/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const logClientTestUserID = 87601

func setupLogClientTest(t *testing.T) (*gorm.DB, *gin.Context) {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	require.NoError(t, database.AutoMigrate(&User{}, &Log{}))
	require.NoError(t, database.Create(&User{Id: logClientTestUserID, Username: "log-client-owner", Group: "default", Setting: "{}"}).Error)

	previousDB, previousLogDB := DB, LOG_DB
	previousRedis, previousConsume, previousExport := common.RedisEnabled, common.LogConsumeEnabled, common.DataExportEnabled
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	DB, LOG_DB = database, database
	common.RedisEnabled, common.LogConsumeEnabled, common.DataExportEnabled = false, true, false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		DB, LOG_DB = previousDB, previousLogDB
		common.RedisEnabled, common.LogConsumeEnabled, common.DataExportEnabled = previousRedis, previousConsume, previousExport
		common.SetDatabaseTypes(previousMainType, previousLogType)
	})
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set("username", "log-client-owner")
	return database, ctx
}

func consumeLogWithUserAgent(t *testing.T, userAgent string) (*Log, map[string]any) {
	t.Helper()
	database, ctx := setupLogClientTest(t)
	ctx.Request.Header.Set("User-Agent", userAgent)
	RecordConsumeLog(ctx, logClientTestUserID, RecordConsumeLogParams{
		ChannelId: 7,
		ModelName: "claude-sonnet-4-5",
		TokenName: "test-token",
		Quota:     12,
		Group:     "default",
		Other:     NewLogOther(),
	})

	var stored Log
	require.NoError(t, database.First(&stored).Error)
	parsed, err := common.StrToMap(stored.Other)
	require.NoError(t, err)
	return &stored, parsed
}

func TestConsumeLogStoresRequestClient(t *testing.T) {
	stored, parsed := consumeLogWithUserAgent(t, "claude-cli/2.1.197 (external, cli)")

	assert.Equal(t, "Claude Code", stored.Client)
	assert.Equal(t, "ai_agent", parsed["client_category"])
	assert.Equal(t, "lobe:ClaudeCode", parsed["client_icon"])
	admin, ok := parsed["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "claude-cli/2.1.197 (external, cli)", admin["user_agent"])
}

func TestConsumeLogCustomClientRuleWins(t *testing.T) {
	previous := operation_setting.GetLogSetting().ClientRules
	operation_setting.GetLogSetting().ClientRules = []clientua.CustomRule{
		{Name: "Private Claude Wrapper", Keywords: []string{"claude-cli"}},
	}
	t.Cleanup(func() {
		operation_setting.GetLogSetting().ClientRules = previous
	})

	stored, parsed := consumeLogWithUserAgent(t, "claude-cli/2.1.197 (external, cli)")

	assert.Equal(t, "Private Claude Wrapper", stored.Client)
	assert.Equal(t, "custom", parsed["client_category"])
	assert.Equal(t, "lu:Terminal", parsed["client_icon"])
}

func TestConsumeLogUnknownAndEmptyUserAgent(t *testing.T) {
	stored, parsed := consumeLogWithUserAgent(t, "custom-client/1.0")
	assert.Equal(t, "Other", stored.Client)
	assert.Equal(t, "other", parsed["client_category"])
	assert.Equal(t, "lu:CircleHelp", parsed["client_icon"])

	stored, parsed = consumeLogWithUserAgent(t, "")
	assert.Empty(t, stored.Client)
	_, hasCategory := parsed["client_category"]
	assert.False(t, hasCategory)
}

func TestConsumeLogTruncatesAdminUserAgent(t *testing.T) {
	long := make([]byte, 700)
	for i := range long {
		long[i] = 'a'
	}
	stored, parsed := consumeLogWithUserAgent(t, string(long))
	admin, ok := parsed["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.Len(t, []rune(admin["user_agent"].(string)), 512)
	assert.Equal(t, "Other", stored.Client)
}

func TestRecordErrorLogStoresRequestClient(t *testing.T) {
	database, ctx := setupLogClientTest(t)
	ctx.Request.Header.Set("User-Agent", "Go-http-client/1.1")
	other := NewLogOther()
	RecordErrorLog(ctx, logClientTestUserID, 7, "gpt-test", "test-token", "failed", 1, 1, false, "default", other)

	var stored Log
	require.NoError(t, database.First(&stored).Error)
	assert.Equal(t, "Go net/http", stored.Client)
	parsed, err := common.StrToMap(stored.Other)
	require.NoError(t, err)
	assert.Equal(t, "http_client", parsed["client_category"])
}
