package model

import (
	"errors"
	"maps"
	"math"
	"os"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// descent 必须同时被全局与规则级白名单接受并原样保留，未知取值仍被拒（fail-closed）。
func TestRequestPolicyAcceptsDescentSessionMode(t *testing.T) {
	snapshot, err := BuildRequestPolicy(map[string]string{"channel_affinity_setting.session_mode": "descent"})
	require.NoError(t, err)
	require.Equal(t, "descent", snapshot.Affinity.SessionMode)

	rules := `[{"name":"ring","model_regex":[".*"],"key_sources":[{"type":"request_header","key":"X-Session"}],"session_mode":"descent"}]`
	snapshot, err = BuildRequestPolicy(map[string]string{
		"channel_affinity_setting.session_mode": "prefer",
		"channel_affinity_setting.rules":        rules,
	})
	require.NoError(t, err)
	require.Len(t, snapshot.Affinity.Rules, 1)
	require.Equal(t, "descent", snapshot.Affinity.Rules[0].SessionMode)

	_, err = BuildRequestPolicy(map[string]string{"channel_affinity_setting.session_mode": "unknown"})
	require.Error(t, err)
	_, err = BuildRequestPolicy(map[string]string{
		"channel_affinity_setting.session_mode": "prefer",
		"channel_affinity_setting.rules":        `[{"name":"ring","model_regex":[".*"],"key_sources":[{"type":"request_header","key":"X-Session"}],"session_mode":"unknown"}]`,
	})
	require.Error(t, err)
}

func TestRequestPolicyChannelTestSchedulesValidation(t *testing.T) {
	valid := `[{"mode":"scheduled_all","interval_minutes":720},{"mode":"passive_recovery","interval_minutes":60}]`
	snapshot, err := BuildRequestPolicy(map[string]string{
		"monitor_setting.auto_test_channel_enabled":     "true",
		operation_setting.ChannelTestSchedulesOptionKey: valid,
	})
	require.NoError(t, err)
	assert.JSONEq(t, valid, snapshot.Options[operation_setting.ChannelTestSchedulesOptionKey])

	for name, value := range map[string]string{
		"duplicate mode": `[{"mode":"scheduled_all","interval_minutes":60},{"mode":"scheduled_all","interval_minutes":720}]`,
		"unknown mode":   `[{"mode":"unknown","interval_minutes":60}]`,
		"fractional":     `[{"mode":"scheduled_all","interval_minutes":1.5}]`,
		"too small":      `[{"mode":"scheduled_all","interval_minutes":0}]`,
		"too large":      `[{"mode":"scheduled_all","interval_minutes":10081}]`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := BuildRequestPolicy(map[string]string{
				"monitor_setting.auto_test_channel_enabled":     "true",
				operation_setting.ChannelTestSchedulesOptionKey: value,
			})
			require.Error(t, err)
		})
	}

	_, err = BuildRequestPolicy(map[string]string{
		"monitor_setting.auto_test_channel_enabled":     "true",
		operation_setting.ChannelTestSchedulesOptionKey: `[]`,
	})
	require.Error(t, err)
	_, err = BuildRequestPolicy(map[string]string{
		"monitor_setting.auto_test_channel_enabled":     "false",
		operation_setting.ChannelTestSchedulesOptionKey: `[]`,
	})
	require.NoError(t, err)
}

func TestRequestPolicyChannelTestSchedulesLegacyMigration(t *testing.T) {
	snapshot, err := BuildRequestPolicy(map[string]string{
		"monitor_setting.auto_test_channel_enabled": "true",
		"monitor_setting.auto_test_channel_minutes": "60",
		"monitor_setting.channel_test_mode":         "passive_recovery",
	})
	require.NoError(t, err)
	assert.JSONEq(t, `[{"mode":"passive_recovery","interval_minutes":60}]`, snapshot.Options[operation_setting.ChannelTestSchedulesOptionKey])

	snapshot, err = BuildRequestPolicy(map[string]string{
		"monitor_setting.auto_test_channel_enabled": "false",
		"monitor_setting.auto_test_channel_minutes": "60",
		"monitor_setting.channel_test_mode":         "passive_recovery",
	})
	require.NoError(t, err)
	assert.JSONEq(t, `[]`, snapshot.Options[operation_setting.ChannelTestSchedulesOptionKey])
}

func TestAutoDisableFailureWindowSettingsDefaultsAndValidation(t *testing.T) {
	snapshot, err := BuildRequestPolicy(nil)
	require.NoError(t, err)
	assert.Equal(t, 10, snapshot.AutoDisableFailureWindowMinutes)
	assert.Equal(t, 1, snapshot.AutoDisableFailureCount)

	snapshot, err = BuildRequestPolicy(map[string]string{
		"AutomaticDisableFailureWindowMinutes": "1440",
		"AutomaticDisableFailureCount":         "1000",
	})
	require.NoError(t, err)
	assert.Equal(t, 1440, snapshot.AutoDisableFailureWindowMinutes)
	assert.Equal(t, 1000, snapshot.AutoDisableFailureCount)

	for name, value := range map[string]string{
		"zero":      "0",
		"negative":  "-1",
		"fraction":  "1.5",
		"text":      "many",
		"too large": "1441",
	} {
		t.Run("window/"+name, func(t *testing.T) {
			_, err := BuildRequestPolicy(map[string]string{"AutomaticDisableFailureWindowMinutes": value})
			require.Error(t, err)
		})
	}
	for name, value := range map[string]string{
		"zero":      "0",
		"negative":  "-1",
		"fraction":  "1.5",
		"text":      "many",
		"too large": "1001",
	} {
		t.Run("count/"+name, func(t *testing.T) {
			_, err := BuildRequestPolicy(map[string]string{"AutomaticDisableFailureCount": value})
			require.Error(t, err)
		})
	}
}

func TestAutoDisableFailureWindowSettingsPersist(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previousDB, previousType, previousSnapshot := DB, common.MainDatabaseType(), CurrentRequestPolicy()
	common.OptionMapRWMutex.Lock()
	previousOptions := maps.Clone(common.OptionMap)
	common.OptionMap = maps.Clone(previousSnapshot.Options)
	common.OptionMapRWMutex.Unlock()
	DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	initCol()
	t.Cleanup(func() {
		require.NoError(t, db.Migrator().DropTable(&Option{}))
		for key, value := range previousSnapshot.Options {
			require.NoError(t, updateOptionMap(key, value))
		}
		requestPolicySnapshot.Store(previousSnapshot)
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previousOptions
		common.OptionMapRWMutex.Unlock()
		DB = previousDB
		common.SetMainDatabaseType(previousType)
		initCol()
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&Option{}))

	require.NoError(t, UpdateRequestPolicyOptions(map[string]string{
		"AutomaticDisableFailureWindowMinutes": "15",
		"AutomaticDisableFailureCount":         "3",
	}))
	assert.Equal(t, 15, CurrentRequestPolicy().AutoDisableFailureWindowMinutes)
	assert.Equal(t, 3, CurrentRequestPolicy().AutoDisableFailureCount)
	for key, want := range map[string]string{
		"AutomaticDisableFailureWindowMinutes": "15",
		"AutomaticDisableFailureCount":         "3",
	} {
		var option Option
		require.NoError(t, db.Where(map[string]any{"key": key}).First(&option).Error)
		assert.Equal(t, want, option.Value)
	}

	require.Error(t, UpdateRequestPolicyOptions(map[string]string{"AutomaticDisableFailureCount": "0"}))
	assert.Equal(t, 3, CurrentRequestPolicy().AutoDisableFailureCount)
	var option Option
	require.NoError(t, db.Where(map[string]any{"key": "AutomaticDisableFailureCount"}).First(&option).Error)
	assert.Equal(t, "3", option.Value)

	require.NoError(t, LoadOptionsFromDatabase())
	assert.Equal(t, 15, CurrentRequestPolicy().AutoDisableFailureWindowMinutes)
	assert.Equal(t, 3, CurrentRequestPolicy().AutoDisableFailureCount)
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
			require.NoError(t, UpdateRequestPolicyOptions(map[string]string{"channel_affinity_setting.session_mode": "strict"}))
			LoadOptionsFromDatabase()
			LoadOptionsFromDatabase()
			assert.Equal(t, "strict", CurrentRequestPolicy().Affinity.SessionMode)
			assert.Equal(t, rules, CurrentRequestPolicy().Options["channel_affinity_setting.rules"], "a global mode never rewrites rule fields")
			t.Setenv("CHANNEL_TEST_FREQUENCY", "10")
			t.Setenv("CHANNEL_TEST_ENABLED", "")
			require.NoError(t, UpdateRequestPolicyOptions(map[string]string{
				"monitor_setting.channel_test_mode":         "auto_ban_only",
				"monitor_setting.auto_test_channel_minutes": "5",
			}))
			assert.Equal(t, 10.0, operation_setting.GetMonitorSetting().ChannelRecoveryMinutes)
			require.NoError(t, UpdateOption("monitor_setting.channel_recovery_minutes", "2"))
			require.NoError(t, LoadOptionsFromDatabase())
			effective := operation_setting.ResolveMonitorSetting()
			assert.Equal(t, 2.0, effective.ChannelRecoveryMinutes)
			assert.Equal(t, 10.0, effective.AutoTestChannelMinutes)
			assert.Equal(t, "auto_ban_only", effective.ChannelTestMode)
			assert.Equal(t, "5", CurrentRequestPolicy().Options["monitor_setting.auto_test_channel_minutes"])
			assert.Equal(t, "2", CurrentRequestPolicy().Options["monitor_setting.channel_recovery_minutes"])
			for _, invalid := range []string{"-1", "1.5", "NaN", "bad", "2147483648"} {
				assert.Error(t, UpdateOption("monitor_setting.channel_recovery_minutes", invalid))
			}
			require.NoError(t, UpdateOption("monitor_setting.channel_recovery_minutes", "0"))
			t.Setenv("CHANNEL_TEST_FREQUENCY", "")
			assert.Equal(t, 5.0, operation_setting.GetMonitorSetting().ChannelRecoveryMinutes)
			snapshot := CurrentRequestPolicy()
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

// Global fallback switch: on by default, explicit true/false accepted, non-boolean
// values rejected, and the legacy pool key stays accepted.
func TestRequestPolicyFallbackEnabled(t *testing.T) {
	snapshot, err := BuildRequestPolicy(nil)
	require.NoError(t, err)
	require.True(t, snapshot.Affinity.FallbackEnabled, "fallback is enabled by default")

	snapshot, err = BuildRequestPolicy(map[string]string{"channel_affinity_setting.fallback_enabled": "false"})
	require.NoError(t, err)
	require.False(t, snapshot.Affinity.FallbackEnabled)

	snapshot, err = BuildRequestPolicy(map[string]string{
		"channel_affinity_setting.fallback_enabled":     "true",
		"channel_affinity_setting.fallback_channel_ids": "[66,55]",
	})
	require.NoError(t, err)
	require.True(t, snapshot.Affinity.FallbackEnabled)
	require.Equal(t, []int{66, 55}, snapshot.Affinity.FallbackChannelIDs, "the legacy pool key stays accepted")

	for _, value := range []string{"yes", "1", "", "TRUE"} {
		_, err := BuildRequestPolicy(map[string]string{"channel_affinity_setting.fallback_enabled": value})
		require.Error(t, err, "value %q must be rejected", value)
	}
}

func TestRequestPolicyAcceptsFallbackChannelIDs(t *testing.T) {
	options := map[string]string{"channel_affinity_setting.fallback_channel_ids": "[66,55]"}
	snapshot, err := BuildRequestPolicy(options)
	require.NoError(t, err)
	require.Equal(t, []int{66, 55}, snapshot.Affinity.FallbackChannelIDs)
}

func TestRequestPolicyRejectsMalformedFallbackChannelIDs(t *testing.T) {
	options := map[string]string{"channel_affinity_setting.fallback_channel_ids": `["a"]`}
	_, err := BuildRequestPolicy(options)
	require.Error(t, err)
}

func TestFallbackOptionsRoundTrip(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "policy_test_"}})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previousDB, previousSnapshot := DB, CurrentRequestPolicy()
	common.OptionMapRWMutex.Lock()
	previousOptions := maps.Clone(common.OptionMap)
	common.OptionMap = maps.Clone(previousSnapshot.Options)
	common.OptionMapRWMutex.Unlock()
	DB = db
	t.Cleanup(func() {
		require.NoError(t, db.Migrator().DropTable(&Option{}))
		for k, v := range previousSnapshot.Options {
			require.NoError(t, updateOptionMap(k, v))
		}
		requestPolicySnapshot.Store(previousSnapshot)
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previousOptions
		common.OptionMapRWMutex.Unlock()
		DB = previousDB
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&Option{}))

	require.NoError(t, UpdateRequestPolicyOptions(map[string]string{"channel_affinity_setting.fallback_channel_ids": "[66,55]"}))
	require.Equal(t, []int{66, 55}, CurrentRequestPolicy().Affinity.FallbackChannelIDs)

	require.NoError(t, UpdateRequestPolicyOptions(map[string]string{"channel_affinity_setting.fallback_enabled": "false"}))
	require.False(t, CurrentRequestPolicy().Affinity.FallbackEnabled)

	require.NoError(t, LoadOptionsFromDatabase())
	require.NoError(t, LoadOptionsFromDatabase())
	require.Equal(t, []int{66, 55}, CurrentRequestPolicy().Affinity.FallbackChannelIDs, "fallback pool survives a reload")
	require.False(t, CurrentRequestPolicy().Affinity.FallbackEnabled, "the fallback switch survives a reload")
}
