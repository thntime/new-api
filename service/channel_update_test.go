package service

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	apidto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUpdateChannelThroughApplicationService(t *testing.T) {
	wasMaster := common.IsMasterNode
	common.IsMasterNode = true
	previousRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	originalDB, originalLogDB := model.DB, model.LOG_DB
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.CasbinRule{}, &model.AuthzRole{}, &model.Log{}, &model.AuditLog{}, &model.User{}))
	model.DB = database
	model.LOG_DB = database
	require.NoError(t, authz.Init(database))
	t.Cleanup(func() {
		common.IsMasterNode = wasMaster
		common.RedisEnabled = previousRedisEnabled
		model.DB = originalDB
		model.LOG_DB = originalLogDB
	})

	baseURL := "https://api.example.com"
	setting := `{"proxy":"http://127.0.0.1:7897"}`
	channel := model.Channel{
		Type:          constant.ChannelTypeOpenAI,
		Name:          "service-before",
		Key:           "sk-service-secret",
		BaseURL:       &baseURL,
		Models:        "gpt-4o",
		Group:         "default",
		Setting:       &setting,
		OtherSettings: `{"commandcode_cookie":"stored-secret"}`,
		Status:        common.ChannelStatusEnabled,
	}
	require.NoError(t, channel.Insert())

	result, err := UpdateChannel(ChannelUpdateInput{
		Request: &apidto.ChannelUpdateRequest{
			Id:            channel.Id,
			Name:          "service-after",
			Models:        "gpt-4o-mini",
			Group:         "default",
			OtherSettings: `{"commandcode_cookie":""}`,
		},
		PresentFields: map[string]struct{}{
			"id": {}, "name": {}, "models": {}, "group": {}, "settings": {},
		},
		UserID:   1,
		UserRole: common.RoleRootUser,
		Context:  context.Background(),
		Language: "en",
	})
	require.NoError(t, err)
	require.NotNil(t, result.Channel)

	assert.Empty(t, result.Channel.Key, "the response never carries the stored key")
	assert.Equal(t, "service-after", result.Channel.Name)
	assert.Equal(t, "gpt-4o-mini", result.Channel.Models)
	assert.Equal(t, channel.Id, result.AuditParams["id"])
	assert.Equal(t, []string{"models"}, result.AuditParams["changed_fields"])

	stored, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, "service-after", stored.Name)
	assert.Equal(t, "gpt-4o-mini", stored.Models)
	assert.Equal(t, channel.Key, stored.Key)
	assert.Equal(t, `{"commandcode_cookie":"stored-secret"}`, stored.OtherSettings,
		"an empty submitted credential keeps the stored one")
	require.NotNil(t, stored.Setting)
	assert.Equal(t, setting, *stored.Setting, "an omitted setting keeps its stored value")
}
