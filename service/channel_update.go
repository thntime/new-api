package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	apidto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaydto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service/authz"
)

// ChannelUpdatePatch is the application-layer value used while merging a
// channel edit with its stored row. HTTP requests use dto.ChannelUpdateRequest.
type ChannelUpdatePatch struct {
	model.Channel
	MultiKeyMode *string `json:"multi_key_mode"`
	KeyMode      *string `json:"key_mode"`
}

type ChannelUpdateInput struct {
	Request       *apidto.ChannelUpdateRequest
	PresentFields map[string]struct{}
	UserID        int
	UserRole      int
	Context       context.Context
	Language      string
}

type ChannelUpdateResult struct {
	Channel     *apidto.ChannelUpdateResponse
	AuditParams map[string]any
}

// UpdateChannel applies the channel edit flow without depending on Gin. The
// HTTP handler decodes the request and maps this result back to a response.
func UpdateChannel(input ChannelUpdateInput) (*ChannelUpdateResult, error) {
	request := input.Request
	if request == nil {
		return nil, errors.New("channel update request is required")
	}
	present := input.PresentFields
	if present == nil {
		present = map[string]struct{}{}
	}
	if _, ok := present["status"]; ok {
		return nil, common.NewMessage("Invalid parameters")
	}

	channel := channelUpdatePatchFromRequest(request)
	ClearChannelReadOnlyFields(&channel, present)

	if channel.Type == constant.ChannelTypeTaskPlugin &&
		!authz.Can(input.UserID, input.UserRole, authz.TaskPluginBind) {
		return nil, errors.New("task plugin channels require the task_plugin.bind permission")
	}

	baseURLFromPluginDefault := channel.Type == constant.ChannelTypeTaskPlugin &&
		(channel.BaseURL == nil || strings.TrimSpace(*channel.BaseURL) == "")
	if err := ValidateChannel(&channel.Channel, false); err != nil {
		return nil, err
	}

	originChannel, err := model.GetChannelById(channel.Id, true)
	if err != nil {
		return nil, err
	}
	originProxy := originChannel.GetSetting().Proxy
	proxyChanged := false
	_, settingProvided := present["setting"]
	if settingProvided {
		newProxy, _ := NormalizeProxyURL(channel.GetSetting().Proxy)
		normalizedOriginProxy, originProxyErr := NormalizeProxyURL(originProxy)
		proxyChanged = originProxyErr != nil || normalizedOriginProxy != newProxy
	}
	if settingProvided &&
		!slices.Equal(channel.GetSetting().TaskPluginBindings(), originChannel.GetSetting().TaskPluginBindings()) &&
		!authz.Can(input.UserID, input.UserRole, authz.TaskPluginBind) {
		return nil, errors.New("task plugin channels require the task_plugin.bind permission")
	}

	channel.ChannelInfo = originChannel.ChannelInfo
	if request.ChannelInfo != nil && request.ChannelInfo.IsFallback != nil {
		channel.ChannelInfo.IsFallback = *request.ChannelInfo.IsFallback
	}

	if ChannelHasSensitiveChanges(&channel, originChannel, present) &&
		!authz.Can(input.UserID, input.UserRole, authz.ChannelSensitiveWrite) {
		return nil, common.NewMessage("Unauthorized, insufficient privileges")
	}
	renameNeeded := request.NewId != nil && *request.NewId != channel.Id
	if request.NewId != nil {
		if err := model.ValidateChannelIDRename(channel.Id, *request.NewId); err != nil {
			return nil, err
		}
	}

	if channel.MultiKeyMode != nil && *channel.MultiKeyMode != "" {
		channel.ChannelInfo.MultiKeyMode = constant.MultiKeyMode(*channel.MultiKeyMode)
	}

	nextKey := func(stored string) (string, error) { return channel.Key, nil }
	if channel.KeyMode != nil && *channel.KeyMode == "append" && channel.ChannelInfo.IsMultiKey {
		nextKey = func(stored string) (string, error) {
			return appendChannelKeys(channel, stored)
		}
	}
	if _, settingsProvided := present["settings"]; settingsProvided {
		merged, err := MergeSensitiveOtherSettings(channel.OtherSettings, originChannel.OtherSettings)
		if err != nil {
			return nil, err
		}
		channel.OtherSettings = merged
	}
	requestedKey, err := nextKey(originChannel.Key)
	if err != nil {
		return nil, err
	}
	keyChanged := requestedKey != "" && requestedKey != originChannel.Key
	keptKey, keptType, keptPluginKey := originChannel.Key, channel.Type, channel.GetSetting().TaskPluginKey
	if keyChanged {
		keptKey = requestedKey
	}
	if keptType == 0 {
		keptType = originChannel.Type
	}
	if !settingProvided {
		keptPluginKey = originChannel.GetSetting().TaskPluginKey
	}
	if err := CheckSubmittedPluginCredentials(keptType, keptPluginKey, keptKey, originChannel.Key); err != nil {
		return nil, err
	}
	if channel.Type == 0 && channel.OtherSettings != "" &&
		keptType != constant.ChannelTypeNewAPI && strings.TrimSpace(keptPluginKey) != "" {
		if plugin, ok := jsplugin.DefaultRegistry.Get(strings.TrimSpace(keptPluginKey)); ok {
			if err := normalizePluginConfig(&channel.Channel, plugin); err != nil {
				return nil, err
			}
		}
	}
	if keyChanged && keptType == constant.ChannelTypeTaskPlugin {
		checked := channel.Channel
		checked.Type = keptType
		checked.SetSetting(relaydto.ChannelSettings{TaskPluginKey: keptPluginKey})
		if checked.OtherSettings == "" {
			checked.OtherSettings = originChannel.OtherSettings
		}
		if checked.BaseURL == nil {
			checked.BaseURL = originChannel.BaseURL
		}
		if err := CheckPluginChannelKeys(input.Context, input.Language, &checked, keptKey, originChannel.Key); err != nil {
			return nil, err
		}
	}

	var keyBefore, keyAfter string
	if keyChanged {
		stored, err := model.UpdateChannelLocked(channel.Id, func(stored *model.Channel) error {
			next, err := nextKey(stored.Key)
			if err != nil {
				return err
			}
			if err := CheckSubmittedPluginCredentials(keptType, keptPluginKey, next, stored.Key); err != nil {
				return err
			}
			keyBefore, stored.Key = stored.Key, next
			return nil
		})
		if err != nil {
			return nil, err
		}
		keyAfter = stored.Key
	}
	if err := channel.Update(); err != nil {
		return nil, err
	}
	if renameNeeded {
		if err := model.RenameChannelID(channel.Id, *request.NewId); err != nil {
			return nil, err
		}
		channel.Id = *request.NewId
		ClearChannelAffinityCacheAll()
	}
	model.InitChannelCache()
	if proxyChanged {
		InvalidateProxyClient(originProxy)
	}
	if keyChanged {
		RevokeRemovedChannelCredentials(originChannel, keyBefore, keyAfter)
	}

	changedFields := make([]string, 0)
	if channel.Models != originChannel.Models {
		changedFields = append(changedFields, "models")
	}
	if channel.Group != originChannel.Group {
		changedFields = append(changedFields, "group")
	}
	if channel.Type != originChannel.Type {
		changedFields = append(changedFields, "type")
	}
	if renameNeeded {
		changedFields = append(changedFields, "id")
	}
	if !equalStringPtr(channel.BaseURL, originChannel.BaseURL) {
		changedFields = append(changedFields, "base_url")
	}
	if keyChanged {
		changedFields = append(changedFields, "key")
	}
	updateAudit := map[string]any{
		"id":             channel.Id,
		"name":           channel.Name,
		"changed_fields": changedFields,
	}
	if baseURLFromPluginDefault {
		updateAudit["base_url_source"] = "plugin_default"
	}
	if renameNeeded {
		updateAudit["previous_id"] = originChannel.Id
	}

	channel.Key = ""
	SanitizeChannelForResponse(&channel.Channel)
	response, err := channelUpdateResponse(&channel)
	if err != nil {
		return nil, err
	}
	return &ChannelUpdateResult{Channel: response, AuditParams: updateAudit}, nil
}

func channelUpdatePatchFromRequest(request *apidto.ChannelUpdateRequest) ChannelUpdatePatch {
	if request == nil {
		return ChannelUpdatePatch{}
	}
	return ChannelUpdatePatch{
		Channel: model.Channel{
			Id:                 request.Id,
			Type:               request.Type,
			Key:                request.Key,
			OpenAIOrganization: request.OpenAIOrganization,
			TestModel:          request.TestModel,
			Status:             request.Status,
			Name:               request.Name,
			Weight:             request.Weight,
			CreatedTime:        request.CreatedTime,
			TestTime:           request.TestTime,
			ResponseTime:       request.ResponseTime,
			BaseURL:            request.BaseURL,
			Other:              request.Other,
			Balance:            request.Balance,
			BalanceUpdatedTime: request.BalanceUpdatedTime,
			Models:             request.Models,
			Group:              request.Group,
			UsedQuota:          request.UsedQuota,
			ModelMapping:       request.ModelMapping,
			StatusCodeMapping:  request.StatusCodeMapping,
			Priority:           request.Priority,
			Sort:               request.Sort,
			AutoBan:            request.AutoBan,
			OtherInfo:          request.OtherInfo,
			Tag:                request.Tag,
			Setting:            request.Setting,
			ParamOverride:      request.ParamOverride,
			HeaderOverride:     request.HeaderOverride,
			Remark:             request.Remark,
			OtherSettings:      request.OtherSettings,
		},
		MultiKeyMode: request.MultiKeyMode,
		KeyMode:      request.KeyMode,
	}
}

func channelUpdateResponse(channel *ChannelUpdatePatch) (*apidto.ChannelUpdateResponse, error) {
	encoded, err := common.Marshal(channel)
	if err != nil {
		return nil, err
	}
	var response apidto.ChannelUpdateResponse
	if err := common.Unmarshal(encoded, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func appendChannelKeys(channel ChannelUpdatePatch, stored string) (string, error) {
	if stored == "" {
		return channel.Key, nil
	}
	var newKeys []string
	var existingKeys []string
	if strings.HasPrefix(strings.TrimSpace(stored), "[") {
		var arr []json.RawMessage
		if err := common.Unmarshal([]byte(strings.TrimSpace(stored)), &arr); err == nil {
			existingKeys = make([]string, len(arr))
			for i, value := range arr {
				existingKeys[i] = string(value)
			}
		}
	} else {
		existingKeys = strings.Split(strings.Trim(stored, "\n"), "\n")
	}

	if channel.Type == constant.ChannelTypeVertexAi && channel.GetOtherSettings().VertexKeyType != relaydto.VertexKeyTypeAPIKey {
		if strings.HasPrefix(strings.TrimSpace(channel.Key), "[") {
			array, _, err := GetVertexArrayKeys(channel.Key)
			if err != nil {
				return "", common.NewMessage("Failed to parse appended keys: {{error}}", map[string]any{"error": err.Error()})
			}
			newKeys = array
		} else {
			newKeys = []string{channel.Key}
		}
	} else {
		inputKeys := strings.SplitSeq(channel.Key, "\n")
		for key := range inputKeys {
			key = strings.TrimSpace(key)
			if key != "" {
				newKeys = append(newKeys, key)
			}
		}
	}

	seen := make(map[string]struct{}, len(existingKeys)+len(newKeys))
	for _, key := range existingKeys {
		normalized := strings.TrimSpace(key)
		if normalized == "" {
			continue
		}
		seen[normalized] = struct{}{}
	}
	dedupedNewKeys := make([]string, 0, len(newKeys))
	for _, key := range newKeys {
		normalized := strings.TrimSpace(key)
		if normalized == "" {
			continue
		}
		if _, ok := seen[normalized]; ok {
			continue
		}
		seen[normalized] = struct{}{}
		dedupedNewKeys = append(dedupedNewKeys, normalized)
	}

	allKeys := append(existingKeys, dedupedNewKeys...)
	return strings.Join(allKeys, "\n"), nil
}
