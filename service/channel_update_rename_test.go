package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	apidto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func openChannelRenameTestDB(t *testing.T, dialect string) *gorm.DB {
	t.Helper()
	prefix := fmt.Sprintf("cr%x_", time.Now().UnixNano())
	config := &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: prefix}}
	var (
		database *gorm.DB
		err      error
	)
	switch dialect {
	case "sqlite":
		database, err = gorm.Open(sqlite.Open(":memory:"), config)
	case "mysql":
		dsn := os.Getenv("TEST_MYSQL_DSN")
		if dsn == "" {
			t.Skip("TEST_MYSQL_DSN is not configured")
		}
		database, err = gorm.Open(mysql.Open(dsn), config)
	case "postgres":
		dsn := os.Getenv("TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("TEST_POSTGRES_DSN is not configured")
		}
		database, err = gorm.Open(postgres.Open(dsn), config)
	default:
		t.Fatalf("unsupported dialect %s", dialect)
	}
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(
		&model.Channel{}, &model.Ability{}, &model.Log{}, &model.QuotaData{},
		&model.Task{}, &model.Midjourney{}, &model.Option{}, &model.SystemTask{},
	))
	t.Cleanup(func() {
		assert.NoError(t, database.Migrator().DropTable(
			&model.Channel{}, &model.Ability{}, &model.Log{}, &model.QuotaData{},
			&model.Task{}, &model.Midjourney{}, &model.Option{}, &model.SystemTask{},
		))
		assert.NoError(t, sqlDB.Close())
	})
	return database
}

func useChannelRenameTestDB(t *testing.T, database *gorm.DB, dialect common.DatabaseType) {
	t.Helper()
	originalDB, originalLogDB := model.DB, model.LOG_DB
	originalMainType, originalLogType := common.MainDatabaseType(), common.LogDatabaseType()
	originalMaster := common.IsMasterNode
	originalRedis := common.RedisEnabled
	originalMemoryCache := common.MemoryCacheEnabled
	originalOptionMap := common.OptionMap
	model.DB, model.LOG_DB = database, database
	common.SetDatabaseTypes(dialect, dialect)
	common.IsMasterNode = true
	common.RedisEnabled = false
	common.MemoryCacheEnabled = false
	common.OptionMapRWMutex.Lock()
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = originalDB, originalLogDB
		common.SetDatabaseTypes(originalMainType, originalLogType)
		common.IsMasterNode = originalMaster
		common.RedisEnabled = originalRedis
		common.MemoryCacheEnabled = originalMemoryCache
		common.OptionMapRWMutex.Lock()
		common.OptionMap = originalOptionMap
		common.OptionMapRWMutex.Unlock()
	})
}

func seedChannelRenameFixture(t *testing.T, database *gorm.DB) (oldID int, newID int) {
	t.Helper()
	baseURL := "https://api.example.com"
	channel := model.Channel{
		Type:    constant.ChannelTypeOpenAI,
		Name:    "rename-before",
		Key:     "sk-rename-test",
		BaseURL: &baseURL,
		Models:  "gpt-4o,gpt-4o-mini",
		Group:   "default",
		Status:  common.ChannelStatusEnabled,
	}
	require.NoError(t, database.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	oldID = channel.Id
	newID = oldID + 1000

	require.NoError(t, database.Create(&model.Ability{
		Group: "default", Model: "gpt-4o", ChannelId: newID, Enabled: true,
	}).Error)

	oldOther := fmt.Sprintf(
		`{"admin_info":{"use_channel":["%d","7"],"request_policy":[{"channel_id":%d},{"channel_id":7}],"channel_affinity":{"channel_id":%d}},"channel_id":%d}`,
		oldID, oldID, oldID, oldID,
	)
	otherOld := fmt.Sprintf(
		`{"admin_info":{"use_channel":["%d","9"],"request_policy":[{"channel_id":%d}],"channel_affinity":{"channel_id":%d}},"channel_id":%d}`,
		oldID, oldID, oldID, oldID,
	)
	targetOther := fmt.Sprintf(`{"admin_info":{"use_channel":["%d"]}}`, newID)
	targetRef := fmt.Sprintf(
		`{"admin_info":{"use_channel":["%d","8"],"request_policy":[{"channel_id":%d}],"channel_affinity":{"channel_id":%d}},"channel_id":%d}`,
		newID, newID, newID, newID,
	)
	require.NoError(t, database.Create(&model.Log{ChannelId: oldID, Other: oldOther, ModelName: "gpt-4o"}).Error)
	require.NoError(t, database.Create(&model.Log{ChannelId: oldID, Other: "", ModelName: "gpt-4o"}).Error)
	require.NoError(t, database.Create(&model.Log{ChannelId: oldID, Other: fmt.Sprintf(`{"channel_id":%d}`, oldID), ModelName: "gpt-4o"}).Error)
	require.NoError(t, database.Create(&model.Log{ChannelId: 7, Other: otherOld, ModelName: "gpt-4o"}).Error)
	require.NoError(t, database.Create(&model.Log{ChannelId: newID, Other: targetOther, ModelName: "gpt-4o"}).Error)
	require.NoError(t, database.Create(&model.Log{ChannelId: 7, Other: targetRef, ModelName: "gpt-4o"}).Error)
	require.NoError(t, database.Create(&model.Log{ChannelId: 7, Other: fmt.Sprintf(`{"channel_id":%d}`, newID), ModelName: "gpt-4o"}).Error)

	require.NoError(t, database.Create(&model.QuotaData{ChannelID: oldID, ModelName: "gpt-4o", Username: "old"}).Error)
	require.NoError(t, database.Create(&model.QuotaData{ChannelID: newID, ModelName: "gpt-4o", Username: "target"}).Error)
	require.NoError(t, database.Create(&model.Task{TaskID: "old-task", ChannelId: oldID, Status: model.TaskStatusSuccess}).Error)
	require.NoError(t, database.Create(&model.Task{TaskID: "target-task", ChannelId: newID, Status: model.TaskStatusSuccess}).Error)
	require.NoError(t, database.Create(&model.Midjourney{ChannelId: oldID, BillingChannelId: oldID}).Error)
	require.NoError(t, database.Create(&model.Midjourney{ChannelId: oldID, BillingChannelId: 7}).Error)
	require.NoError(t, database.Create(&model.Midjourney{ChannelId: newID}).Error)
	require.NoError(t, database.Create(&model.Midjourney{ChannelId: 7, BillingChannelId: newID}).Error)

	require.NoError(t, database.Create(&model.Option{
		Key:   "channel_affinity_setting.fallback_channel_ids",
		Value: fmt.Sprintf("[%d,7,%d]", newID, oldID),
	}).Error)
	require.NoError(t, database.Create(&model.Option{
		Key:   "global.chat_completions_to_responses_policy",
		Value: fmt.Sprintf(`{"enabled":true,"channel_ids":[%d,%d,9],"all_channels":false}`, newID, oldID),
	}).Error)
	return oldID, newID
}

func channelIDCount(t *testing.T, database *gorm.DB, table string, id int) int64 {
	t.Helper()
	var value any
	switch table {
	case "abilities":
		value = &model.Ability{}
	case "logs":
		value = &model.Log{}
	case "quota_data":
		value = &model.QuotaData{}
	case "tasks":
		value = &model.Task{}
	case "midjourneys":
		value = &model.Midjourney{}
	default:
		t.Fatalf("unknown channel reference table %s", table)
	}
	var count int64
	require.NoError(t, database.Model(value).Where("channel_id = ?", id).Count(&count).Error)
	return count
}

func channelRenameTableFingerprint(t *testing.T, database *gorm.DB) string {
	t.Helper()
	var fingerprint []string
	for _, name := range []string{"Channel", "Ability", "Log", "QuotaData", "Task", "Midjourney", "Option"} {
		var rows []map[string]any
		require.NoError(t, database.Table(database.NamingStrategy.TableName(name)).Find(&rows).Error)
		for _, row := range rows {
			encoded, err := json.Marshal(row)
			require.NoError(t, err)
			fingerprint = append(fingerprint, name+":"+string(encoded))
		}
	}
	slices.Sort(fingerprint)
	return fmt.Sprint(fingerprint)
}

func TestUpdateChannelRenameMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			database := openChannelRenameTestDB(t, dialect)
			useChannelRenameTestDB(t, database, common.DatabaseType(dialect))
			oldID, newID := seedChannelRenameFixture(t, database)

			// 已有渠道 ID 是冲突，整次保存必须不动任何表。
			blocker := model.Channel{Name: "blocker", Key: "sk-blocker", Models: "m", Group: "default", Status: common.ChannelStatusEnabled}
			require.NoError(t, database.Create(&blocker).Error)
			blockerID := blocker.Id
			beforeLogs := channelIDCount(t, database, "logs", oldID)
			conflictID := blockerID
			beforeFingerprint := channelRenameTableFingerprint(t, database)
			_, err := UpdateChannel(ChannelUpdateInput{
				Request: &apidto.ChannelUpdateRequest{Id: oldID, NewId: &conflictID, Name: "must-not-save"},
				PresentFields: map[string]struct{}{
					"id": {}, "new_id": {}, "name": {},
				},
				UserID: 1, UserRole: common.RoleRootUser, Context: context.Background(), Language: "en",
			})
			require.ErrorIs(t, err, model.ErrChannelIDConflict)
			stored, err := model.GetChannelById(oldID, true)
			require.NoError(t, err)
			assert.Equal(t, "rename-before", stored.Name)
			assert.Equal(t, beforeFingerprint, channelRenameTableFingerprint(t, database))

			newIDValue := newID
			result, err := UpdateChannel(ChannelUpdateInput{
				Request: &apidto.ChannelUpdateRequest{
					Id: oldID, NewId: &newIDValue, Name: "rename-after",
					Models: "gpt-4o,gpt-4o-mini", Group: "default",
				},
				PresentFields: map[string]struct{}{
					"id": {}, "new_id": {}, "name": {}, "models": {}, "group": {},
				},
				UserID: 1, UserRole: common.RoleRootUser, Context: context.Background(), Language: "en",
			})
			require.NoError(t, err)
			require.NotNil(t, result.Channel)
			assert.Equal(t, newID, result.Channel.Id)
			assert.Equal(t, "rename-after", result.Channel.Name)

			_, err = model.GetChannelById(oldID, true)
			require.ErrorIs(t, err, gorm.ErrRecordNotFound)
			stored, err = model.GetChannelById(newID, true)
			require.NoError(t, err)
			assert.Equal(t, "rename-after", stored.Name)

			for _, table := range []string{"abilities", "logs", "quota_data", "tasks"} {
				assert.Zero(t, channelIDCount(t, database, table, oldID), "%s 残留旧 ID", table)
			}
			var billingOld, billingNew int64
			require.NoError(t, database.Model(&model.Midjourney{}).Where("billing_channel_id = ?", oldID).Count(&billingOld).Error)
			require.NoError(t, database.Model(&model.Midjourney{}).Where("billing_channel_id = ?", newID).Count(&billingNew).Error)
			assert.Zero(t, billingOld)
			assert.EqualValues(t, 1, billingNew)
			assert.EqualValues(t, 2, channelIDCount(t, database, "midjourneys", newID))
			assert.EqualValues(t, 2, channelIDCount(t, database, "abilities", newID))
			assert.EqualValues(t, beforeLogs, channelIDCount(t, database, "logs", newID))
			assert.EqualValues(t, 1, channelIDCount(t, database, "quota_data", newID))
			assert.EqualValues(t, 1, channelIDCount(t, database, "tasks", newID))

			var oldLog model.Log
			require.NoError(t, database.Where("other <> '' AND channel_id = ?", newID).Order("id").First(&oldLog).Error)
			assert.JSONEq(t, fmt.Sprintf(
				`{"admin_info":{"use_channel":["%d","7"],"request_policy":[{"channel_id":%d},{"channel_id":7}],"channel_affinity":{"channel_id":%d}},"channel_id":%d}`,
				newID, newID, newID, newID,
			), oldLog.Other)
			var otherOldLog model.Log
			require.NoError(t, database.Where("channel_id = ? AND other LIKE ?", 7, "%admin_info%").Order("id").First(&otherOldLog).Error)
			assert.JSONEq(t, fmt.Sprintf(
				`{"admin_info":{"use_channel":["%d","9"],"request_policy":[{"channel_id":%d}],"channel_affinity":{"channel_id":%d}},"channel_id":%d}`,
				newID, newID, newID, newID,
			), otherOldLog.Other)
			var cleanedTargetRef model.Log
			require.NoError(t, database.Where("channel_id = ? AND other LIKE ?", 7, `%"8"%`).First(&cleanedTargetRef).Error)
			assert.JSONEq(t,
				`{"admin_info":{"use_channel":["8"],"request_policy":[{}],"channel_affinity":{}}}`,
				cleanedTargetRef.Other,
			)
			var topLevelOnly model.Log
			require.NoError(t, database.Where("other = ?", fmt.Sprintf(`{"channel_id":%d}`, newID)).First(&topLevelOnly).Error)
			assert.Equal(t, newID, topLevelOnly.ChannelId)
			var clearedTopLevel model.Log
			require.NoError(t, database.Where("channel_id = ? AND other = ?", 7, "{}").First(&clearedTopLevel).Error)
			assert.NotZero(t, clearedTopLevel.Id)

			var options []model.Option
			require.NoError(t, database.Find(&options).Error)
			for _, option := range options {
				switch option.Key {
				case "channel_affinity_setting.fallback_channel_ids":
					assert.JSONEq(t, fmt.Sprintf("[7,%d]", newID), option.Value)
				case "global.chat_completions_to_responses_policy":
					var policy map[string]any
					require.NoError(t, json.Unmarshal([]byte(option.Value), &policy))
					assert.Equal(t, []any{float64(newID), float64(9)}, policy["channel_ids"])
				}
			}

			next := model.Channel{Name: "next", Key: "sk-next", Models: "m", Group: "default", Status: common.ChannelStatusEnabled}
			require.NoError(t, database.Create(&next).Error)
			assert.Greater(t, next.Id, newID)
		})
	}
}

func TestUpdateChannelRejectsInvalidOrUnsupportedChannelIDRename(t *testing.T) {
	database := openChannelRenameTestDB(t, "sqlite")
	useChannelRenameTestDB(t, database, common.DatabaseTypeSQLite)
	channel := model.Channel{Name: "keep", Key: "sk-keep", Models: "m", Group: "default", Status: common.ChannelStatusEnabled}
	require.NoError(t, database.Create(&channel).Error)

	for _, invalidID := range []int{0, -1, channel.Id} {
		id := invalidID
		_, err := UpdateChannel(ChannelUpdateInput{
			Request:       &apidto.ChannelUpdateRequest{Id: channel.Id, NewId: &id, Name: "changed"},
			PresentFields: map[string]struct{}{"id": {}, "new_id": {}, "name": {}},
			UserID:        1, UserRole: common.RoleRootUser, Context: context.Background(), Language: "en",
		})
		require.ErrorIs(t, err, model.ErrChannelIDInvalid)
	}
	stored, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, "keep", stored.Name)

	newID := channel.Id + 100
	previousLogType := common.LogDatabaseType()
	common.SetLogDatabaseType(common.DatabaseTypeClickHouse)
	_, err = UpdateChannel(ChannelUpdateInput{
		Request:       &apidto.ChannelUpdateRequest{Id: channel.Id, NewId: &newID, Name: "changed"},
		PresentFields: map[string]struct{}{"id": {}, "new_id": {}, "name": {}},
		UserID:        1, UserRole: common.RoleRootUser, Context: context.Background(), Language: "en",
	})
	require.ErrorIs(t, err, model.ErrChannelIDRenameUnsupported)
	common.SetLogDatabaseType(previousLogType)

	separateLogDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	separateSQLDB, err := separateLogDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = separateSQLDB.Close() })
	model.LOG_DB = separateLogDB
	_, err = UpdateChannel(ChannelUpdateInput{
		Request:       &apidto.ChannelUpdateRequest{Id: channel.Id, NewId: &newID, Name: "changed"},
		PresentFields: map[string]struct{}{"id": {}, "new_id": {}, "name": {}},
		UserID:        1, UserRole: common.RoleRootUser, Context: context.Background(), Language: "en",
	})
	require.ErrorIs(t, err, model.ErrChannelIDRenameUnsupported)

	stored, err = model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, "keep", stored.Name)
	_, err = model.GetChannelById(newID, true)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestRenameChannelIDRollsBackOnFailure(t *testing.T) {
	database := openChannelRenameTestDB(t, "sqlite")
	useChannelRenameTestDB(t, database, common.DatabaseTypeSQLite)
	oldID, newID := seedChannelRenameFixture(t, database)
	require.NoError(t, database.Model(&model.Option{}).
		Where("key = ?", "channel_affinity_setting.fallback_channel_ids").
		Update("value", "not-json").Error)

	beforeLogs := channelIDCount(t, database, "logs", oldID)
	beforeTargetLogs := channelIDCount(t, database, "logs", newID)
	beforeAbilities := channelIDCount(t, database, "abilities", oldID)

	err := model.RenameChannelID(oldID, newID)
	require.Error(t, err)

	_, err = model.GetChannelById(oldID, true)
	require.NoError(t, err)
	_, err = model.GetChannelById(newID, true)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	assert.Equal(t, beforeLogs, channelIDCount(t, database, "logs", oldID))
	assert.Equal(t, beforeTargetLogs, channelIDCount(t, database, "logs", newID))
	assert.Equal(t, beforeAbilities, channelIDCount(t, database, "abilities", oldID))
	assert.EqualValues(t, 1, channelIDCount(t, database, "abilities", newID))
}
