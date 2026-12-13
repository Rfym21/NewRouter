package model

import (
	"errors"
	"maps"
	"math"
	"os"
	"strconv"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
	"new-router/common"
	"new-router/setting"
	"new-router/setting/config"
	"new-router/setting/operation_setting"
	"new-router/setting/request_plugin_setting"
)

func TestRetiredRequestOptionsAreNotPublished(t *testing.T) {
	database := useFrontendOptionMigrationDB(t)
	previousOptions := common.OptionMap
	previousPolicy := requestPolicySnapshot.Load()
	previousInstances := common.GetJsonString(request_plugin_setting.GetInstances())
	common.OptionMap = map[string]string{}
	t.Cleanup(func() {
		common.OptionMap = previousOptions
		requestPolicySnapshot.Store(previousPolicy)
		require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{request_plugin_setting.InstancesOption: previousInstances}))
	})
	retired := []string{"AnonymizationEnabled", "AnonymizationStrictContextEnabled", "AnonymizationStableSurrogates", "anonymization_setting.custom_rules", "runtime_setting.anonymization_presidio_url"}
	for _, key := range retired {
		require.NoError(t, database.Create(&Option{Key: key, Value: "obsolete"}).Error)
	}
	const saved = `[
		{"id":"rp_keep","plugin":"request-redact","enabled":true,"config":{"replacement":"[X]"}},
		{"id":"rp_anonymizer_global","plugin":"builtin-anonymizer","managed_by":"anonymization-policy","config":{"rules":"obsolete"}},
		{"id":"rp_sensitive_global","plugin":"request-sensitive","managed_by":"sensitive-policy"},
		{"id":"rp_anonymizer_ch3","plugin":"builtin-anonymizer","managed_by":"anonymization-policy","channels":[3]}
	]`
	require.NoError(t, database.Create(&Option{Key: request_plugin_setting.InstancesOption, Value: saved}).Error)
	for range 2 {
		require.NoError(t, LoadOptionsFromDatabase())
		for _, key := range retired {
			assert.NotContains(t, common.OptionMap, key)
			assert.NotContains(t, CurrentRequestPolicy().Options, key)
			assert.Error(t, UpdateOption(key, "true"))
			assert.Error(t, UpdateRequestPolicyOptions(map[string]string{key: "true"}))
		}
		instances := request_plugin_setting.GetInstances()
		require.Len(t, instances, 2)
		assert.Equal(t, "request-redact", instances[0].Plugin)
		assert.True(t, instances[0].Enabled)
		assert.JSONEq(t, `{"replacement":"[X]"}`, string(instances[0].Config))
		assert.Equal(t, "sensitive-policy", instances[1].ManagedBy)
		assert.JSONEq(t, common.GetJsonString(instances), common.OptionMap[request_plugin_setting.InstancesOption])
	}
	assert.Equal(t, saved, requireOptionValue(t, database, request_plugin_setting.InstancesOption))
}

func TestRequestPolicyDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "policy_test_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			previousDB, previousType, previousSnapshot := DB, common.MainDatabaseType(), CurrentRequestPolicy()
			previousReturnWords, previousCheck := common.SensitiveErrorReturnWordsEnabled, setting.CheckSensitiveEnabled
			common.OptionMapRWMutex.Lock()
			previousOptions := maps.Clone(common.OptionMap)
			common.OptionMap = maps.Clone(previousSnapshot.Options)
			common.OptionMapRWMutex.Unlock()
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			initCol()
			t.Cleanup(func() {
				require.NoError(t, db.Migrator().DropTable(&Option{}))
				for k, v := range previousSnapshot.Options {
					require.NoError(t, updateOptionMap(k, v))
				}
				requestPolicySnapshot.Store(previousSnapshot)
				common.SensitiveErrorReturnWordsEnabled, setting.CheckSensitiveEnabled = previousReturnWords, previousCheck
				common.OptionMapRWMutex.Lock()
				common.OptionMap = previousOptions
				common.OptionMapRWMutex.Unlock()
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				initCol()
				require.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&Option{}))
			var version string
			query := "SELECT version()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)
			rules := `[{"name":"session","model_regex":[".*"],"key_sources":[{"type":"request_header","key":"X-Session"}],"ttl_seconds":0,"skip_retry_on_failure":false,"include_using_group":false,"param_override_template":{"temperature":0},"future_field":{"enabled":false}}]`
			require.NoError(t, UpdateRequestPolicyOptions(map[string]string{"RetryTimes": "2", "channel_affinity_setting.rules": rules}))
			require.NoError(t, UpdateRequestPolicyOptions(map[string]string{
				"SensitiveErrorReturnWordsEnabled": "true",
				"CheckSensitiveEnabled":            "true",
			}))
			assert.True(t, common.SensitiveErrorReturnWordsEnabled)
			assert.True(t, setting.CheckSensitiveEnabled)
			assert.Equal(t, 2, CurrentRequestPolicy().RetryTimes)
			assert.Equal(t, 2, common.RetryTimes, "the runtime global follows the same write")
			require.NoError(t, UpdateOption("AutomaticRetryStatusCodes", "429,500-503"))
			assert.Equal(t, "429,500-503", CurrentRequestPolicy().Options["AutomaticRetryStatusCodes"])
			assert.Equal(t, "429,500-503", operation_setting.AutomaticRetryStatusCodesToString())
			assert.Error(t, UpdateRequestPolicyOptions(map[string]string{"request_policy_setting.mode": "off"}), "the removed mode switch is not a policy option")
			assert.False(t, CurrentRequestPolicy().Affinity.Rules[0].SkipRetryOnFailure)
			assert.Equal(t, rules, CurrentRequestPolicy().Options["channel_affinity_setting.rules"])
			LoadOptionsFromDatabase()
			LoadOptionsFromDatabase()
			assert.Equal(t, rules, CurrentRequestPolicy().Options["channel_affinity_setting.rules"], "legacy rule JSON survives reloads without dropping extension fields")
			for _, key := range []string{"SensitiveErrorReturnWordsEnabled", "CheckSensitiveEnabled"} {
				assert.Equal(t, "true", CurrentRequestPolicy().Options[key])
				var stored Option
				require.NoError(t, db.Where(map[string]any{"key": key}).First(&stored).Error)
				assert.Equal(t, "true", stored.Value)
			}
			require.NoError(t, UpdateRequestPolicyOptions(map[string]string{"channel_affinity_setting.session_mode": "strict"}))
			LoadOptionsFromDatabase()
			LoadOptionsFromDatabase()
			assert.Equal(t, "strict", CurrentRequestPolicy().Affinity.SessionMode)
			assert.Equal(t, rules, CurrentRequestPolicy().Options["channel_affinity_setting.rules"], "a global mode never rewrites rule fields")
			snapshot := CurrentRequestPolicy()
			for _, key := range []string{"SensitiveErrorReturnWordsEnabled", "CheckSensitiveEnabled"} {
				assert.Error(t, UpdateRequestPolicyOptions(map[string]string{key: "invalid", "RetryTimes": "8"}))
				assert.Same(t, snapshot, CurrentRequestPolicy())
				var stored Option
				require.NoError(t, db.Where(map[string]any{"key": key}).First(&stored).Error)
				assert.Equal(t, "true", stored.Value)
				assert.True(t, common.SensitiveErrorReturnWordsEnabled)
				assert.True(t, setting.CheckSensitiveEnabled)
			}
			assert.Error(t, UpdateRequestPolicyOptions(map[string]string{"channel_affinity_setting.session_mode": "unknown"}))
			assert.Same(t, snapshot, CurrentRequestPolicy())
			for _, value := range []string{"-1", "1.5", "bad", strconv.Itoa(math.MaxInt)} {
				assert.Error(t, UpdateRequestPolicyOptions(map[string]string{"RetryTimes": value}))
				assert.Same(t, snapshot, CurrentRequestPolicy())
			}
			assert.Error(t, UpdateRequestPolicyOptions(map[string]string{"channel_affinity_setting.rules": "[", "RetryTimes": "8"}))
			assert.Same(t, snapshot, CurrentRequestPolicy())
			var option Option
			require.NoError(t, db.Where(map[string]any{"key": "RetryTimes"}).First(&option).Error)
			assert.Equal(t, "2", option.Value)
			require.NoError(t, db.Callback().Update().Before("gorm:update").Register("policy_fail", func(tx *gorm.DB) {
				if tx.Statement.Table == "policy_test_options" {
					tx.AddError(errors.New("save rejected"))
				}
			}))
			assert.Error(t, UpdateRequestPolicyOptions(map[string]string{"RetryTimes": "8", "channel_affinity_setting.session_mode": "off"}))
			assert.Same(t, snapshot, CurrentRequestPolicy())
			require.NoError(t, db.Callback().Update().Remove("policy_fail"))
			option = Option{}
			require.NoError(t, db.Where(map[string]any{"key": "RetryTimes"}).First(&option).Error)
			assert.Equal(t, "2", option.Value)
			LoadOptionsFromDatabase()
			assert.Equal(t, "strict", CurrentRequestPolicy().Affinity.SessionMode, "a failed save keeps the persisted global mode")
		})
	}
}
