package model

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestQuotaDataRecordConsumeLogWritesPromptCompletion(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM quota_data").Error)
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()

	oldDataExportEnabled := common.DataExportEnabled
	oldLogConsumeEnabled := common.LogConsumeEnabled
	oldNodeName := common.NodeName
	common.DataExportEnabled = true
	common.LogConsumeEnabled = true
	common.NodeName = "node-a"
	t.Cleanup(func() {
		common.DataExportEnabled = oldDataExportEnabled
		common.LogConsumeEnabled = oldLogConsumeEnabled
		common.NodeName = oldNodeName
	})

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("username", "alice")
	RecordConsumeLog(c, 1, RecordConsumeLogParams{
		ChannelId:        1,
		PromptTokens:     80,
		CompletionTokens: 20,
		ModelName:        "gpt-a",
		Quota:            100,
		TokenId:          11,
		Group:            "vip",
		Other:            NewLogOther(),
	})
	saveQuotaDataCache(t.Context())

	var row QuotaData
	require.NoError(t, DB.Where("node_name = ?", "node-a").First(&row).Error)
	assert.EqualValues(t, 1, row.Count)
	assert.EqualValues(t, 100, row.TokenUsed)
	assert.EqualValues(t, 80, row.PromptTokens)
	assert.EqualValues(t, 20, row.CompletionTokens)
}

func TestQuotaDataTaskBillingLeavesTokenBreakdownZero(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM quota_data").Error)
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()

	oldDataExportEnabled := common.DataExportEnabled
	oldLogConsumeEnabled := common.LogConsumeEnabled
	oldNodeName := common.NodeName
	common.DataExportEnabled = true
	common.LogConsumeEnabled = true
	common.NodeName = "node-task"
	t.Cleanup(func() {
		common.DataExportEnabled = oldDataExportEnabled
		common.LogConsumeEnabled = oldLogConsumeEnabled
		common.NodeName = oldNodeName
	})

	RecordTaskBillingLog(RecordTaskBillingLogParams{
		UserId:    1,
		LogType:   LogTypeConsume,
		ChannelId: 1,
		ModelName: "task-model",
		Quota:     100,
		TokenId:   11,
		Group:     "vip",
		Other:     NewLogOther(),
	})
	saveQuotaDataCache(t.Context())

	var row QuotaData
	require.NoError(t, DB.Where("node_name = ?", "node-task").First(&row).Error)
	assert.EqualValues(t, 0, row.TokenUsed)
	assert.EqualValues(t, 0, row.PromptTokens)
	assert.EqualValues(t, 0, row.CompletionTokens)
}

func TestQuotaDataRecordsPromptCompletionTokens(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM quota_data").Error)
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()

	LogQuotaData(QuotaDataLogParams{
		UserID:           1,
		Username:         "alice",
		ModelName:        "gpt-a",
		Quota:            100,
		CreatedAt:        3661,
		TokenUsed:        100,
		PromptTokens:     80,
		CompletionTokens: 20,
		UseGroup:         "vip",
		TokenID:          11,
		ChannelID:        1,
		NodeName:         "node-a",
	})

	LogQuotaData(QuotaDataLogParams{
		UserID:           1,
		Username:         "alice",
		ModelName:        "gpt-a",
		Quota:            50,
		CreatedAt:        3700,
		TokenUsed:        50,
		PromptTokens:     40,
		CompletionTokens: 10,
		UseGroup:         "vip",
		TokenID:          11,
		ChannelID:        1,
		NodeName:         "node-a",
	})
	saveQuotaDataCache(t.Context())

	var merged QuotaData
	require.NoError(t, DB.Where("node_name = ?", "node-a").First(&merged).Error)
	assert.EqualValues(t, 2, merged.Count)
	assert.EqualValues(t, 150, merged.TokenUsed)
	assert.EqualValues(t, 120, merged.PromptTokens)
	assert.EqualValues(t, 30, merged.CompletionTokens)

	LogQuotaData(QuotaDataLogParams{
		UserID:           1,
		Username:         "alice",
		ModelName:        "gpt-a",
		Quota:            30,
		CreatedAt:        3661,
		TokenUsed:        30,
		PromptTokens:     20,
		CompletionTokens: 10,
		UseGroup:         "vip",
		TokenID:          11,
		ChannelID:        1,
		NodeName:         "node-a",
	})
	saveQuotaDataCache(t.Context())

	var updated QuotaData
	require.NoError(t, DB.Where("node_name = ?", "node-a").First(&updated).Error)
	assert.EqualValues(t, 3, updated.Count)
	assert.EqualValues(t, 180, updated.TokenUsed)
	assert.EqualValues(t, 140, updated.PromptTokens)
	assert.EqualValues(t, 40, updated.CompletionTokens)

	require.NoError(t, DB.Create(&[]QuotaData{
		{
			UserID:           1,
			Username:         "alice",
			ModelName:        "gpt-a",
			CreatedAt:        3600,
			UseGroup:         "vip",
			TokenID:          11,
			ChannelID:        1,
			NodeName:         "node-b",
			TokenUsed:        15,
			Count:            1,
			Quota:            10,
			PromptTokens:     10,
			CompletionTokens: 5,
		},
		{
			UserID:           2,
			Username:         "bob",
			ModelName:        "gpt-a",
			CreatedAt:        3600,
			UseGroup:         "vip",
			TokenID:          11,
			ChannelID:        1,
			NodeName:         "node-c",
			TokenUsed:        10,
			Count:            1,
			Quota:            5,
			PromptTokens:     7,
			CompletionTokens: 3,
		},
	}).Error)

	byUsername, err := GetQuotaDataByUsername("alice", 3600, 3600)
	require.NoError(t, err)
	require.Len(t, byUsername, 1)
	assert.EqualValues(t, 150, byUsername[0].PromptTokens)
	assert.EqualValues(t, 45, byUsername[0].CompletionTokens)
	assert.EqualValues(t, 195, byUsername[0].TokenUsed)

	byUserID, err := GetQuotaDataByUserId(1, 3600, 3600)
	require.NoError(t, err)
	require.Len(t, byUserID, 1)
	assert.EqualValues(t, 150, byUserID[0].PromptTokens)
	assert.EqualValues(t, 45, byUserID[0].CompletionTokens)
	assert.EqualValues(t, 195, byUserID[0].TokenUsed)

	allRows, err := GetAllQuotaDates(3600, 3600, "")
	require.NoError(t, err)
	require.Len(t, allRows, 1)
	assert.EqualValues(t, 157, allRows[0].PromptTokens)
	assert.EqualValues(t, 48, allRows[0].CompletionTokens)
	assert.EqualValues(t, 205, allRows[0].TokenUsed)

	groupedRows, err := GetQuotaDataGroupByUser(3600, 3600)
	require.NoError(t, err)
	require.Len(t, groupedRows, 2)
	byUser := make(map[string]*QuotaData, len(groupedRows))
	for _, row := range groupedRows {
		byUser[row.Username] = row
	}
	require.Contains(t, byUser, "alice")
	require.Contains(t, byUser, "bob")
	assert.EqualValues(t, 150, byUser["alice"].PromptTokens)
	assert.EqualValues(t, 45, byUser["alice"].CompletionTokens)
	assert.EqualValues(t, 7, byUser["bob"].PromptTokens)
	assert.EqualValues(t, 3, byUser["bob"].CompletionTokens)
}

type legacyQuotaData struct {
	Id                  int
	UserID              int
	Username            string
	ModelName           string
	CreatedAt           int64
	UseGroup            string
	TokenID             int
	ChannelID           int
	NodeName            string
	TokenUsed           int
	Count               int
	Quota               int
	CacheReadTokens     int64
	CacheCreationTokens int64
}

func testQuotaDataAutoMigrate(t *testing.T, db *gorm.DB) {
	t.Helper()
	tableName := fmt.Sprintf("quota_data_migration_%d", time.Now().UnixNano())
	t.Cleanup(func() { _ = db.Migrator().DropTable(tableName) })

	require.NoError(t, db.Table(tableName).AutoMigrate(&legacyQuotaData{}))
	require.False(t, db.Migrator().HasColumn(tableName, "prompt_tokens"))
	require.NoError(t, db.Table(tableName).Create(&legacyQuotaData{
		UserID:              7,
		Username:            "legacy",
		ModelName:           "old-model",
		CreatedAt:           3600,
		TokenUsed:           99,
		Count:               1,
		Quota:               42,
		CacheReadTokens:     30,
		CacheCreationTokens: 3,
	}).Error)

	for range 2 {
		require.NoError(t, db.Table(tableName).AutoMigrate(&QuotaData{}))
	}
	assert.True(t, db.Migrator().HasColumn(tableName, "prompt_tokens"))
	assert.True(t, db.Migrator().HasColumn(tableName, "completion_tokens"))

	var saved QuotaData
	require.NoError(t, db.Table(tableName).First(&saved).Error)
	assert.EqualValues(t, 99, saved.TokenUsed)
	assert.EqualValues(t, 42, saved.Quota)
	assert.EqualValues(t, 30, saved.CacheReadTokens)
	assert.EqualValues(t, 3, saved.CacheCreationTokens)
	assert.Zero(t, saved.PromptTokens)
	assert.Zero(t, saved.CompletionTokens)
}

func TestQuotaDataAutoMigrate(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		require.NoError(t, err)
		testQuotaDataAutoMigrate(t, db)
	})

	if dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN")); dsn != "" {
		t.Run("mysql", func(t *testing.T) {
			db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			testQuotaDataAutoMigrate(t, db)
		})
	}

	if dsn := strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN")); dsn != "" {
		t.Run("postgres", func(t *testing.T) {
			db, err := gorm.Open(postgres.New(postgres.Config{
				DSN:                  dsn,
				PreferSimpleProtocol: true,
			}), &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			testQuotaDataAutoMigrate(t, db)
		})
	}
}
