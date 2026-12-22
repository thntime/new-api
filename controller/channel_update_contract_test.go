package controller

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateChannelContractAndStoredValues(t *testing.T) {
	setupTaskPluginBindChannelTest(t)

	baseURL := "https://api.example.com"
	priority := int64(5)
	tag := "blue"
	setting := `{"proxy":"http://127.0.0.1:7897"}`
	channel := model.Channel{
		Type:          constant.ChannelTypeOpenAI,
		Name:          "contract-before",
		Key:           "sk-secret-value",
		BaseURL:       &baseURL,
		Models:        "gpt-4o",
		Group:         "default",
		Priority:      &priority,
		Tag:           &tag,
		Setting:       &setting,
		OtherSettings: `{"commandcode_cookie":"stored-secret"}`,
		Status:        common.ChannelStatusEnabled,
	}
	require.NoError(t, channel.Insert())

	body := fmt.Sprintf(
		`{"id":%d,"name":"contract-after","models":"gpt-4o","group":"default","settings":"{\"commandcode_cookie\":\"\"}"}`,
		channel.Id,
	)
	recorder := putUpdateChannel(t, 1, common.RoleRootUser, body)
	require.Contains(t, recorder.Body.String(), `"success":true`, recorder.Body.String())

	var envelope struct {
		Success bool                       `json:"success"`
		Data    map[string]json.RawMessage `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &envelope))
	require.True(t, envelope.Success)

	expectedFields := []string{
		"id", "type", "key", "openai_organization", "test_model", "status",
		"name", "weight", "created_time", "test_time", "response_time",
		"base_url", "other", "balance", "balance_updated_time", "models",
		"group", "used_quota", "model_mapping", "status_code_mapping",
		"priority", "sort", "auto_ban", "other_info", "tag", "setting",
		"param_override", "header_override", "remark", "channel_info",
		"settings", "multi_key_mode", "key_mode",
	}
	actualFields := make([]string, 0, len(envelope.Data))
	for field := range envelope.Data {
		actualFields = append(actualFields, field)
	}
	slices.Sort(actualFields)
	slices.Sort(expectedFields)
	assert.Equal(t, expectedFields, actualFields, "the update response field set is part of the HTTP contract")
	assert.JSONEq(t, `""`, string(envelope.Data["key"]), "the response must not expose the submitted key")
	assert.NotContains(t, recorder.Body.String(), "sk-secret-value")

	stored, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, "contract-after", stored.Name)
	assert.Equal(t, "gpt-4o", stored.Models, "an omitted models field keeps its stored value")
	assert.Equal(t, "default", stored.Group, "an omitted group field keeps its stored value")
	assert.Equal(t, &baseURL, stored.BaseURL, "an omitted base URL keeps its stored value")
	require.NotNil(t, stored.Priority)
	assert.Equal(t, priority, *stored.Priority, "an omitted priority keeps its stored value")
	assert.Equal(t, `{"commandcode_cookie":"stored-secret"}`, stored.OtherSettings,
		"an empty sensitive settings field keeps the stored credential")
	require.NotNil(t, stored.Setting)
	assert.Equal(t, setting, *stored.Setting, "an omitted setting keeps its stored value")
}
