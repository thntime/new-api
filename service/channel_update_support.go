package service

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/request_plugin_setting"
)

// ChannelSensitiveFields lists the channel fields whose modification requires
// ChannelSensitiveWrite. Each is checked individually below and excluded from
// the fail-closed scan for unknown fields.
var ChannelSensitiveFields = map[string]struct{}{
	"type":                {},
	"key":                 {},
	"base_url":            {},
	"openai_organization": {},
	"header_override":     {},
	"param_override":      {},
	"setting":             {},
	"other":               {},
	"settings":            {},
	"key_mode":            {},
}

// ChannelOperationalFields are managed by operation endpoints instead of the
// general channel edit endpoint.
var ChannelOperationalFields = map[string]struct{}{
	"status": {},
}

// ChannelReadOnlyFields are server-managed/accounting fields the general edit
// endpoint must ignore when a client sends them.
var ChannelReadOnlyFields = map[string]struct{}{
	"created_time":         {},
	"test_time":            {},
	"response_time":        {},
	"balance":              {},
	"balance_updated_time": {},
	"used_quota":           {},
	"balance_detail":       {},
}

// ChannelNonSensitiveFields lists routing/server-managed fields a ChannelWrite
// admin may edit without ChannelSensitiveWrite. Newly added model.Channel
// fields must be classified here or above, otherwise the fail-closed branch
// treats the field as sensitive.
var ChannelNonSensitiveFields = map[string]struct{}{
	"id":                  {},
	"test_model":          {},
	"name":                {},
	"weight":              {},
	"models":              {},
	"group":               {},
	"model_mapping":       {},
	"status_code_mapping": {},
	"priority":            {},
	"sort":                {},
	"auto_ban":            {},
	"other_info":          {},
	"tag":                 {},
	"remark":              {},
	"channel_info":        {},
	"multi_key_mode":      {},
}

func ChannelHasSensitiveChanges(channel *ChannelUpdatePatch, origin *model.Channel, present map[string]struct{}) bool {
	if _, ok := present["type"]; ok && channel.Type != origin.Type {
		return true
	}
	if _, ok := present["key"]; ok && channel.Key != "" && channel.Key != origin.Key {
		return true
	}
	if _, ok := present["base_url"]; ok && !equalStringPtr(channel.BaseURL, origin.BaseURL) {
		return true
	}
	if _, ok := present["openai_organization"]; ok && !equalStringPtr(channel.OpenAIOrganization, origin.OpenAIOrganization) {
		return true
	}
	if _, ok := present["header_override"]; ok && !equalStringPtr(channel.HeaderOverride, origin.HeaderOverride) {
		return true
	}
	if _, ok := present["param_override"]; ok && !equalStringPtr(channel.ParamOverride, origin.ParamOverride) {
		return true
	}
	if _, ok := present["setting"]; ok && !equalStringPtr(channel.Setting, origin.Setting) {
		return true
	}
	if _, ok := present["other"]; ok && channel.Other != origin.Other {
		return true
	}
	if _, ok := present["settings"]; ok && channel.OtherSettings != origin.OtherSettings {
		return true
	}
	if _, ok := present["key_mode"]; ok && channel.KeyMode != nil {
		return true
	}
	// Fail closed: an unknown field requires ChannelSensitiveWrite until it is
	// consciously classified in one of the field sets above.
	for field := range present {
		if _, ok := ChannelSensitiveFields[field]; ok {
			continue
		}
		if _, ok := ChannelNonSensitiveFields[field]; ok {
			continue
		}
		if _, ok := ChannelOperationalFields[field]; ok {
			continue
		}
		if _, ok := ChannelReadOnlyFields[field]; ok {
			continue
		}
		return true
	}
	return false
}

func ClearChannelReadOnlyFields(channel *ChannelUpdatePatch, present map[string]struct{}) {
	if _, ok := present["created_time"]; ok {
		channel.CreatedTime = 0
	}
	if _, ok := present["test_time"]; ok {
		channel.TestTime = 0
	}
	if _, ok := present["response_time"]; ok {
		channel.ResponseTime = 0
	}
	if _, ok := present["balance"]; ok {
		channel.Balance = 0
	}
	if _, ok := present["balance_updated_time"]; ok {
		channel.BalanceUpdatedTime = 0
	}
	if _, ok := present["used_quota"]; ok {
		channel.UsedQuota = 0
	}
	if _, ok := present["balance_detail"]; ok {
		channel.BalanceDetail = nil
	}
}

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// SanitizeChannelForResponse removes secrets and internal-only channel state
// before a channel is returned by an HTTP endpoint.
func SanitizeChannelForResponse(channel *model.Channel) {
	channel.OtherInfo = common.PublicErrorFieldsJSON(channel.OtherInfo)
	channel.BalanceDetail = channel.GetBalanceDetail()
	if channel.ChannelInfo.IsMultiKey {
		channel.ChannelInfo.MultiKeyDisabledReason = nil
		channel.ChannelInfo.MultiKeyDisabledTime = nil
	}
	channel.MaskSensitiveOtherSettings()
}

func GetVertexArrayKeys(keys string) ([]string, []int, error) {
	if keys == "" {
		return nil, nil, nil
	}
	var keyArray []any
	err := common.Unmarshal([]byte(keys), &keyArray)
	if err != nil {
		return nil, nil, common.NewMessage("Batch-adding Vertex AI keys requires a JSON array, for example {{example}}. Check the input: {{error}}", map[string]any{"example": "[{key1}, {key2}...]", "error": err.Error()})
	}
	cleanKeys := make([]string, 0, len(keyArray))
	inputIndices := make([]int, 0, len(keyArray))
	for i := range keyArray {
		keyStr := ""
		switch value := keyArray[i].(type) {
		case string:
			keyStr = strings.TrimSpace(value)
		default:
			encoded, err := common.Marshal(value)
			if err != nil {
				return nil, nil, common.NewMessage("Failed to encode Vertex AI key JSON: {{error}}", map[string]any{"error": err.Error()})
			}
			keyStr = string(encoded)
		}
		if keyStr != "" {
			cleanKeys = append(cleanKeys, keyStr)
			inputIndices = append(inputIndices, i)
		}
	}
	if len(cleanKeys) == 0 {
		return nil, nil, common.NewMessage("Vertex AI keys for batch adding cannot be empty")
	}
	return cleanKeys, inputIndices, nil
}

// CheckPluginChannelKeys runs a task plugin's key check on the key lines an
// administrator submitted that storedKey does not already hold.
func CheckPluginChannelKeys(ctx context.Context, lang string, channel *model.Channel, key, storedKey string) error {
	if channel == nil || channel.Type != constant.ChannelTypeTaskPlugin {
		return nil
	}
	plugin, ok := jsplugin.DefaultRegistry.Get(channel.GetSetting().TaskPluginKey)
	if !ok {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	config := plugin.ChannelConfigFor(channel.GetOtherSettings().PluginConfig)
	return CheckPluginKeys(ctx, plugin, channel.GetBaseURL(), config, key, storedKey, lang)
}

// MergeSensitiveOtherSettings merges an edit's settings with the stored value,
// encrypting new plaintext credentials and retaining stored credentials when a
// request omits them or sends an empty value.
func MergeSensitiveOtherSettings(requestSettings, originSettings string) (string, error) {
	merged := map[string]any{}
	if requestSettings != "" {
		if err := common.UnmarshalJsonStr(requestSettings, &merged); err != nil {
			return "", err
		}
	}
	origin := map[string]any{}
	if originSettings != "" {
		if err := common.UnmarshalJsonStr(originSettings, &origin); err != nil {
			return "", err
		}
	}

	for _, key := range []string{"commandcode_cookie", "sensenova_username", "sensenova_password", "volc_coding_plan_access_key_id", "volc_coding_plan_secret_access_key"} {
		if raw, ok := merged[key]; ok {
			if value, ok := raw.(string); ok && strings.TrimSpace(value) != "" {
				encrypted, err := common.EncryptSecret(value)
				if err != nil {
					return "", err
				}
				merged[key] = encrypted
			} else if value, ok := origin[key]; ok {
				merged[key] = value
			} else {
				delete(merged, key)
			}
		} else if value, ok := origin[key]; ok {
			merged[key] = value
		}
	}

	encoded, err := common.Marshal(merged)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

const maxTaskExtendPluginKeys = 32

func normalizePluginConfig(channel *model.Channel, plugin *jsplugin.LoadedPlugin) error {
	otherSettings := channel.GetOtherSettings()
	config, err := plugin.ValidateChannelConfig(otherSettings.PluginConfig)
	if err != nil {
		return common.NewMessage("Invalid plugin config: {{error}}", map[string]any{"error": err.Error()})
	}
	if plugin.Meta.ChannelConfig == nil || string(config) == "{}" {
		config = nil
	}
	routes := plugin.Meta.NormalizeRouteToggles(otherSettings.PluginRoutes)
	if !bytes.Equal(config, otherSettings.PluginConfig) || !maps.Equal(routes, otherSettings.PluginRoutes) {
		otherSettings.PluginConfig = config
		otherSettings.PluginRoutes = routes
		channel.SetOtherSettings(otherSettings)
	}
	return nil
}

func channelCarriesTaskPlugin(channel *model.Channel) bool {
	if channel == nil {
		return false
	}
	if channel.Type == constant.ChannelTypeTaskPlugin {
		return true
	}
	return channel.Type != 0 &&
		channel.Type != constant.ChannelTypeNewAPI &&
		strings.TrimSpace(channel.GetSetting().TaskPluginKey) != ""
}

// ValidateChannel is the shared channel validation used by add, update and
// import paths.
func ValidateChannel(channel *model.Channel, isAdd bool) error {
	if channel == nil {
		return fmt.Errorf("channel cannot be empty")
	}
	if err := channel.ValidateSettings(); err != nil {
		return common.NewMessage("Invalid channel settings format: {{error}}", map[string]any{"error": err.Error()})
	}
	if channelCarriesTaskPlugin(channel) {
		pluginKey := strings.TrimSpace(channel.GetSetting().TaskPluginKey)
		if pluginKey == "" {
			return fmt.Errorf("task plugin key is required")
		}
		if len(pluginKey) > 30 {
			return fmt.Errorf("task plugin key must not exceed 30 characters")
		}
		plugin, ok := jsplugin.DefaultRegistry.Get(pluginKey)
		if !ok {
			return fmt.Errorf("task plugin %q is not registered", pluginKey)
		}
		if !plugin.Meta.HasTaskPart() && !plugin.Meta.HasProviderPart() {
			return common.NewMessage("Plugin {{plugin}} only processes requests and cannot be a channel type", map[string]any{"plugin": pluginKey})
		}
		if channel.Type == constant.ChannelTypeTaskPlugin && (channel.BaseURL == nil || strings.TrimSpace(*channel.BaseURL) == "") {
			if plugin.Meta.BaseURL == "" {
				return fmt.Errorf("base URL is required for task plugin channels")
			}
			defaultBaseURL := plugin.Meta.BaseURL
			channel.BaseURL = &defaultBaseURL
		}
		if err := normalizePluginConfig(channel, plugin); err != nil {
			return err
		}
	}

	setting := channel.GetSetting()
	if len(setting.RequestPlugins) > 0 {
		saved := map[string]bool{}
		for _, instance := range request_plugin_setting.GetInstances() {
			saved[instance.ID] = true
		}
		bound := make(map[string]bool, len(setting.RequestPlugins))
		for _, id := range setting.RequestPlugins {
			if !saved[id] {
				return common.NewMessage("Request plugin instance {{id}} does not exist", map[string]any{"id": id})
			}
			if bound[id] {
				return common.NewMessage("Request plugin instance {{id}} is bound more than once", map[string]any{"id": id})
			}
			bound[id] = true
		}
	}
	if channel.Type != constant.ChannelTypeNewAPI && len(setting.TaskExtendPluginKeys) > 0 {
		return fmt.Errorf("task_extend_plugin_keys is only supported on New API channels")
	}
	if channel.Type == constant.ChannelTypeNewAPI {
		if len(setting.TaskExtendPluginKeys) > maxTaskExtendPluginKeys {
			return fmt.Errorf("task_extend_plugin_keys must not exceed %d plugins", maxTaskExtendPluginKeys)
		}
		keys := setting.TaskExtendPluginKeys
		if setting.TaskPluginKey != "" {
			keys = append([]string{setting.TaskPluginKey}, keys...)
		}
		bound := make(map[string]struct{}, len(keys))
		for _, key := range keys {
			if key == "" || key != strings.TrimSpace(key) {
				return fmt.Errorf("task plugin key %q is invalid", key)
			}
			if len(key) > 30 {
				return fmt.Errorf("task plugin key must not exceed 30 characters")
			}
			if _, duplicate := bound[key]; duplicate {
				return fmt.Errorf("task plugin %q is bound more than once", key)
			}
			plugin, ok := jsplugin.DefaultRegistry.Get(key)
			if !ok {
				return fmt.Errorf("task plugin %q is not registered", key)
			}
			if !plugin.Meta.SupportsUpstream(jsplugin.UpstreamKindNewAPI) {
				return fmt.Errorf("task plugin %q does not support a New API upstream and cannot be bound to a New API channel", key)
			}
			bound[key] = struct{}{}
		}
	}

	if channel.Type == constant.ChannelTypeNewAPI && strings.TrimSpace(channel.GetBaseURL()) == "" {
		return fmt.Errorf("New API channel base URL cannot be empty")
	}
	if channel.Type == constant.ChannelTypeVLLM && strings.TrimSpace(channel.GetBaseURL()) == "" {
		return fmt.Errorf("vLLM channel base URL cannot be empty")
	}
	if channel.Type == constant.ChannelTypeSGLang && strings.TrimSpace(channel.GetBaseURL()) == "" {
		return fmt.Errorf("SGLang channel base URL cannot be empty")
	}

	if isAdd {
		if channel.Key == "" && !ChannelSupportsPluginLogin(channel) {
			return fmt.Errorf("channel cannot be empty")
		}
		if err := CheckSubmittedPluginCredentials(channel.Type, channel.GetSetting().TaskPluginKey, channel.Key, ""); err != nil {
			return err
		}
		for _, m := range channel.GetModels() {
			if len(m) > 255 {
				return common.NewMessage("Model name is too long: {{model}}", map[string]any{"model": m})
			}
		}
	}

	if channel.Type == constant.ChannelTypeVertexAi {
		if channel.Other == "" {
			return common.NewMessage("Deployment region cannot be empty")
		}
		regionMap, err := common.StrToMap(channel.Other)
		if err != nil {
			return common.NewMessage("Deployment region must be valid JSON, for example {{example}}", map[string]any{"example": `{"default": "us-central1", "region2": "us-east1"}`})
		}
		if regionMap["default"] == nil {
			return common.NewMessage("Deployment region must include a default field")
		}
		switch channel.GetOtherSettings().VertexAPIVersion {
		case "", "v1", "v1beta1":
		default:
			return common.NewMessage("Vertex AI API version must be v1 or v1beta1")
		}
	}

	if channel.Type == constant.ChannelTypeCodex {
		trimmedKey := strings.TrimSpace(channel.Key)
		if isAdd || trimmedKey != "" {
			if !strings.HasPrefix(trimmedKey, "{") {
				return fmt.Errorf("Codex key must be a valid JSON object")
			}
			var keyMap map[string]any
			if err := common.Unmarshal([]byte(trimmedKey), &keyMap); err != nil {
				return fmt.Errorf("Codex key must be a valid JSON object")
			}
			if v, ok := keyMap["access_token"]; !ok || v == nil || strings.TrimSpace(fmt.Sprintf("%v", v)) == "" {
				return fmt.Errorf("Codex key JSON must include access_token")
			}
			if v, ok := keyMap["account_id"]; !ok || v == nil || strings.TrimSpace(fmt.Sprintf("%v", v)) == "" {
				return fmt.Errorf("Codex key JSON must include account_id")
			}
		}
	}
	return nil
}
