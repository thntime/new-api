package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// channelFallbackStageKey is the per-request gin key holding the index of the
// next fallback pool layer to try. Its presence means the request has entered
// the fallback stage.
const channelFallbackStageKey = "channel_fallback_stage"

func GetChannelConstraints(c *gin.Context) *dto.ChannelConstraints {
	if c == nil {
		return &dto.ChannelConstraints{}
	}
	if existing, ok := common.GetContextKeyType[*dto.ChannelConstraints](c, constant.ContextKeyChannelConstraints); ok && existing != nil {
		return existing
	}
	constraints := &dto.ChannelConstraints{}
	common.SetContextKey(c, constant.ContextKeyChannelConstraints, constraints)
	return constraints
}

func AppendTaskPluginIdentityFilter(c *gin.Context, pluginKey string) {
	if c == nil {
		return
	}
	channelTypes, pluginKeys := pinnedTaskPluginIdentities(c, pluginKey)
	filter := dto.ChannelFilter{
		Kind:                   dto.FilterTaskPluginIdentity,
		TaskPluginKey:          pluginKey,
		TaskPluginChannelTypes: channelTypes,
		TaskPluginKeys:         pluginKeys,
	}
	if c.Request != nil && c.Request.URL != nil {
		// An ordinary request may run on a plugin channel whose relay routes serve its path.
		filter.RequestPath = common.NormalizeRelayPath(c.Request.URL.Path)
	}
	GetChannelConstraints(c).AddFilter(filter)
}

type RetryParam struct {
	Ctx          *gin.Context
	TokenGroup   string
	ModelName    string
	RequestPath  string
	Retry        *int
	resetNextTry bool
}

func (p *RetryParam) GetRetry() int {
	if p.Retry == nil {
		return 0
	}
	return *p.Retry
}

func (p *RetryParam) SetRetry(retry int) {
	p.Retry = &retry
}

func (p *RetryParam) IncreaseRetry() {
	if p.resetNextTry {
		p.resetNextTry = false
		return
	}
	if p.Retry == nil {
		p.Retry = new(int)
	}
	*p.Retry++
}

func (p *RetryParam) ResetRetryNextTry() {
	p.resetNextTry = true
}

// CacheGetRandomSatisfiedChannel tries to get a random channel that satisfies the requirements.
// 尝试获取一个满足要求的随机渠道。转发包装：优先级层索引默认取 param 当前的循环计数，行为与历史一致。
func CacheGetRandomSatisfiedChannel(param *RetryParam) (*model.Channel, string, error) {
	return CacheGetRandomSatisfiedChannelWithPriority(param, param.GetRetry())
}

// CacheGetRandomSatisfiedChannelWithPriority 与 CacheGetRandomSatisfiedChannel 等价，
// 但优先级层索引的起点由显式参数 priorityRetry 控制，与 param 的循环计数/跨组状态机解耦。
// 亲和命中带来的层偏移在函数内部统一叠加（descent 模式除外）；SetRetry(0)、
// ResetRetryNextTry 等跨组状态机变异仍然原样作用于 param 指针（既有行为不变）。
//
// For "auto" tokenGroup with cross-group Retry enabled:
// 对于启用了跨分组重试的 "auto" tokenGroup：
//
//   - Each group will exhaust all its priorities before moving to the next group.
//     每个分组会用完所有优先级后才会切换到下一个分组。
//
//   - Uses ContextKeyAutoGroupIndex to track current group index.
//     使用 ContextKeyAutoGroupIndex 跟踪当前分组索引。
//
//   - Uses ContextKeyAutoGroupRetryIndex to track the global Retry count when current group started.
//     使用 ContextKeyAutoGroupRetryIndex 跟踪当前分组开始时的全局重试次数。
//
//   - priorityRetry = Retry - startRetryIndex, represents the priority level within current group.
//     priorityRetry = Retry - startRetryIndex，表示当前分组内的优先级级别。
//
//   - When GetRandomSatisfiedChannel returns nil (priorities exhausted), moves to next group.
//     当 GetRandomSatisfiedChannel 返回 nil（优先级用完）时，切换到下一个分组。
//
// Example flow (2 groups, each with 2 priorities, RetryTimes=3):
// 示例流程（2个分组，每个有2个优先级，RetryTimes=3）：
//
//	Retry=0: GroupA, priority0 (startRetryIndex=0, priorityRetry=0)
//	         分组A, 优先级0
//
//	Retry=1: GroupA, priority1 (startRetryIndex=0, priorityRetry=1)
//	         分组A, 优先级1
//
//	Retry=2: GroupA exhausted → GroupB, priority0 (startRetryIndex=2, priorityRetry=0)
//	         分组A用完 → 分组B, 优先级0
//
//	Retry=3: GroupB, priority1 (startRetryIndex=2, priorityRetry=1)
//	         分组B, 优先级1
func CacheGetRandomSatisfiedChannelWithPriority(param *RetryParam, priorityRetry int) (*model.Channel, string, error) {
	filters := GetChannelConstraints(param.Ctx).Filters
	anchorGroup, anchorPriority, hasAnchor := descentAnchor(param.Ctx)
	downward := RequestPolicy(param.Ctx).SessionMode == "descent" && hasAnchor
	retryOffset := affinityRetryOffset(param.Ctx)

	if param.TokenGroup == "auto" {
		userGroup := common.GetContextKeyString(param.Ctx, constant.ContextKeyUserGroup)
		autoGroups := GetRequestAutoGroups(param.Ctx, userGroup)
		if len(autoGroups) == 0 {
			return nil, param.TokenGroup, errors.New("auto groups is not enabled")
		}

		// startGroupIndex: the group index to start searching from
		// startGroupIndex: 开始搜索的分组索引
		startGroupIndex := 0
		crossGroupRetry := common.GetContextKeyBool(param.Ctx, constant.ContextKeyTokenCrossGroupRetry)

		if lastGroupIndex, exists := common.GetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex); exists {
			if idx, ok := lastGroupIndex.(int); ok {
				startGroupIndex = idx
			}
		}

		// A later group can still serve the model after an earlier lookup fails.
		var lookupErr error
		for i := startGroupIndex; i < len(autoGroups); i++ {
			autoGroup := autoGroups[i]
			// groupRetry 是循环计数，只驱动跨组状态机；层索引 priorityRetry 由显式参数
			// 控制并叠加亲和偏移，二者互不污染。
			groupRetry := param.GetRetry()
			// 新分组从最高优先级层重新开始，不继承上一分组的层位置与亲和偏移。
			if i > startGroupIndex {
				groupRetry = 0
				priorityRetry = 0
			}
			priorityRetry = max(priorityRetry-retryOffset, 0)
			logger.LogDebug(param.Ctx, "Auto selecting group: %s, priorityRetry: %d", autoGroup, priorityRetry)

			var candidate *model.Channel
			var groupErr error
			if downward && anchorGroup == autoGroup {
				candidate, groupErr = model.GetRandomSatisfiedChannelDescending(
					autoGroup,
					param.ModelName,
					anchorPriority,
					priorityRetry,
					filters,
				)
			} else {
				candidate, groupErr = model.GetRandomSatisfiedChannel(
					autoGroup,
					param.ModelName,
					priorityRetry,
					filters,
				)
			}
			if groupErr != nil {
				lookupErr = groupErr
			}
			if groupErr != nil || candidate == nil {
				// Current group has no available channel for this model, try next group
				// 当前分组没有该模型的可用渠道，尝试下一个分组
				logger.LogDebug(param.Ctx, "No available channel in group %s for model %s at priorityRetry %d, trying next group", autoGroup, param.ModelName, priorityRetry)
				// 重置状态以尝试下一个分组
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupRetryIndex, 0)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				retryOffset = 0
				param.Ctx.Set(ginKeyChannelAffinityRetryOffset, 0)
				continue
			}
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, autoGroup)
			logger.LogDebug(param.Ctx, "Auto selected group: %s", autoGroup)

			// Prepare state for next retry
			// 为下一次重试准备状态
			if crossGroupRetry && groupRetry >= common.RetryTimes {
				// Current group has exhausted all retries, prepare to switch to next group
				// This request still uses current group, but next retry will use next group
				// 当前分组已用完所有重试次数，准备切换到下一个分组
				// 本次请求仍使用当前分组，但下次重试将使用下一个分组
				logger.LogDebug(param.Ctx, "Current group %s retries exhausted (groupRetry=%d >= RetryTimes=%d), preparing switch to next group for next retry", autoGroup, groupRetry, common.RetryTimes)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				param.ResetRetryNextTry()
				retryOffset = 0
				param.Ctx.Set(ginKeyChannelAffinityRetryOffset, 0)
			} else {
				// Stay in current group, save current state
				// 保持在当前分组，保存当前状态
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i)
			}
			rememberDescentAnchor(param.Ctx, autoGroup, candidate)
			return candidate, autoGroup, nil
		}
		return nil, param.TokenGroup, lookupErr
	}
	priorityRetry = AffinityAdjustedRetry(param.Ctx, priorityRetry)
	var channel *model.Channel
	var err error
	if downward && anchorGroup == param.TokenGroup {
		channel, err = model.GetRandomSatisfiedChannelDescending(
			param.TokenGroup,
			param.ModelName,
			anchorPriority,
			priorityRetry,
			filters,
		)
	} else {
		channel, err = model.GetRandomSatisfiedChannel(
			param.TokenGroup,
			param.ModelName,
			priorityRetry,
			filters,
		)
	}
	if err != nil {
		return nil, param.TokenGroup, err
	}
	rememberDescentAnchor(param.Ctx, param.TokenGroup, channel)
	return channel, param.TokenGroup, nil
}

func pinnedTaskPluginIdentities(c *gin.Context, expected string) ([]int, []string) {
	if c == nil || expected == "" {
		return nil, nil
	}
	// A shared host endpoint and a native route several plugins declare both
	// admit a channel of any candidate.
	var generation *jsplugin.RoutingGeneration
	var candidates []*jsplugin.LoadedPlugin
	if value, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint); exists {
		if pinned, ok := value.(jsplugin.PinnedEndpoint); ok && len(pinned.Candidates) > 1 {
			generation = pinned.Generation
			for _, candidate := range pinned.Candidates {
				candidates = append(candidates, candidate.Plugin)
			}
		}
	} else if value, exists := c.Get(jsplugin.ContextKeyPinnedRoute); exists {
		if pinned, ok := value.(jsplugin.PinnedRoute); ok && len(pinned.Candidates) > 1 {
			generation = pinned.Generation
			for _, candidate := range pinned.Candidates {
				candidates = append(candidates, candidate.Plugin)
			}
		}
	}
	if generation != nil {
		expectedFound := false
		channelTypes := make([]int, 0, len(candidates))
		pluginKeys := make([]string, 0, len(candidates))
		seen := make(map[int]struct{}, len(candidates))
		for _, candidate := range candidates {
			if candidate == nil {
				continue
			}
			if candidate.Meta.Key == expected {
				expectedFound = true
			}
			pluginKeys = append(pluginKeys, candidate.Meta.Key)
			for _, channelType := range candidate.Meta.ChannelTypes {
				if _, duplicate := seen[channelType]; duplicate {
					continue
				}
				seen[channelType] = struct{}{}
				channelTypes = append(channelTypes, channelType)
			}
		}
		if expectedFound {
			return channelTypes, pluginKeys
		}
	}
	value, exists := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinned, ok := value.(jsplugin.PinnedPlugin)
	if !exists || !ok || pinned.Generation == nil || pinned.Plugin == nil || pinned.Plugin.Meta.Key != expected {
		return nil, nil
	}
	channelTypes := make([]int, 0, len(pinned.Plugin.Meta.ChannelTypes))
	for _, channelType := range pinned.Plugin.Meta.ChannelTypes {
		if channelType == 0 || channelType == constant.ChannelTypeTaskPlugin {
			continue
		}
		channelTypes = append(channelTypes, channelType)
	}
	return channelTypes, []string{expected}
}

// ChannelSelectError explains why SelectChannelForRequest found no channel.
// Callers render it for their transport: the HTTP distributor localizes
// MessageID with its own helpers and the Responses WebSocket relay wraps it in
// a NewAPIError. Message is set instead of MessageID when the text is a fixed
// error code that clients match on.
type ChannelSelectError struct {
	StatusCode int
	Code       types.ErrorCode
	MessageID  string
	Params     map[string]any
	Message    string
	// FilterKind and Channel identify a candidate rejected by request filters.
	FilterKind dto.ChannelFilterKind
	Channel    *model.Channel
	// NoAvailableChannel lets the distributor log any plugins claiming the model.
	NoAvailableChannel bool
}

// SelectChannelForRequest resolves the channel for one attempt with the rules
// shared by the HTTP distributor and the Responses WebSocket relay: a pinned
// channel wins, then session affinity (first attempt only), then a random
// eligible channel; every candidate must satisfy the request's channel
// filters. The group the channel was chosen from is returned for auto-group
// callers. The caller still applies SetupContextForSelectedChannel.
func SelectChannelForRequest(c *gin.Context, modelName string, retry *RetryParam) (*model.Channel, string, *ChannelSelectError) {
	constraints := GetChannelConstraints(c)
	if pin, found, overridden := constraints.ResolvedPin(); found {
		for _, lost := range overridden {
			logger.LogWarn(c, common.LogText(
				"channel pin overridden: winning_source=%s winning_channel_id=%d overridden_source=%s overridden_channel_id=%d",
				pin.Source, pin.ChannelId, lost.Source, lost.ChannelId,
			))
		}
		channel, err := model.CacheGetChannel(pin.ChannelId)
		if err != nil {
			return nil, "", pinnedChannelUnavailable(pin, http.StatusBadRequest, i18n.MsgDistributorInvalidChannelId)
		}
		if channel.Status != common.ChannelStatusEnabled {
			return nil, "", pinnedChannelUnavailable(pin, http.StatusForbidden, i18n.MsgDistributorChannelDisabled)
		}
		if ok, kind := model.ChannelSatisfiesFilters(channel, modelName, constraints.Filters); !ok {
			return nil, "", &ChannelSelectError{
				StatusCode: http.StatusBadRequest, Code: types.ErrorCode(kind), MessageID: i18n.MsgDistributorNoAvailableChannel,
				Params:     map[string]any{"Group": common.GetContextKeyString(c, constant.ContextKeyUsingGroup), "Model": modelName},
				FilterKind: kind, Channel: channel,
			}
		}
		return channel, "", nil
	}

	usingGroup := retry.TokenGroup
	// Once a request has entered the fallback stage, every later attempt of the
	// same request stays on the fallback pool and never returns to the normal
	// candidate pool. An exhausted pool ends the request.
	if FallbackStageActive(c) {
		if fallback := NextFallbackChannel(c, usingGroup, modelName); fallback != nil {
			return fallback, FallbackGroup(c, usingGroup), nil
		}
		return nil, "", &ChannelSelectError{
			StatusCode: http.StatusServiceUnavailable, Code: types.ErrorCodeModelNotFound, MessageID: i18n.MsgDistributorNoAvailableChannel,
			Params: map[string]any{"Group": usingGroup, "Model": modelName}, NoAvailableChannel: true,
		}
	}
	var channel *model.Channel
	var selectGroup string
	if retry.GetRetry() == 0 {
		if preferredChannelID, found := GetPreferredChannelByAffinity(c, modelName, usingGroup); found {
			affinityUsable := false
			preferred, err := model.CacheGetChannel(preferredChannelID)
			affinitySatisfied := false
			if err == nil && preferred != nil && preferred.Status == common.ChannelStatusEnabled {
				affinitySatisfied, _ = model.ChannelSatisfiesFilters(preferred, modelName, constraints.Filters)
			}
			if affinitySatisfied {
				if usingGroup == "auto" {
					userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
					for _, g := range GetRequestAutoGroups(c, userGroup) {
						if model.IsChannelEnabledForGroupModel(g, modelName, preferred.Id) {
							selectGroup = g
							common.SetContextKey(c, constant.ContextKeyAutoGroup, g)
							channel = preferred
							affinityUsable = true
							MarkChannelAffinityUsed(c, g, preferred.Id)
							break
						}
					}
				} else if model.IsChannelEnabledForGroupModel(usingGroup, modelName, preferred.Id) {
					channel = preferred
					selectGroup = usingGroup
					affinityUsable = true
					MarkChannelAffinityUsed(c, usingGroup, preferred.Id)
				}
			}
			if !affinityUsable && !ShouldKeepChannelAffinityOnChannelDisabled() {
				ClearCurrentChannelAffinityCache(c)
			}
			if !affinityUsable && RequestPolicy(c).SessionMode == "strict" {
				if fallback := NextFallbackChannel(c, usingGroup, modelName); fallback != nil {
					return fallback, FallbackGroup(c, usingGroup), nil
				}
				// A configured pool that cannot serve this request must be
				// distinguishable from no pool at all (design D6/D10).
				if HasFallbackChannels() {
					RequestPolicy(c).AddEvent(PolicyEvent{Decision: PolicyDecision{Action: "stop", Reason: "fallback_exhausted", Source: "global"}})
				}
				return nil, "", &ChannelSelectError{StatusCode: http.StatusServiceUnavailable, Message: "strict_session_binding_unavailable"}
			}
		}
	}

	if channel == nil {
		var err error
		var configured bool
		channel, selectGroup, err = CacheGetRandomSatisfiedChannel(retry)
		if channel == nil && err == nil {
			groups := []string{usingGroup}
			if usingGroup == "auto" {
				groups = GetRequestAutoGroups(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
			}
			configured, err = model.IsModelConfiguredForGroups(groups, modelName)
		}
		if err != nil {
			if fallback := NextFallbackChannel(c, usingGroup, modelName); fallback != nil {
				return fallback, FallbackGroup(c, usingGroup), nil
			}
			showGroup := usingGroup
			if usingGroup == "auto" {
				showGroup = fmt.Sprintf("auto(%s)", selectGroup)
			}
			return nil, selectGroup, &ChannelSelectError{
				StatusCode: http.StatusServiceUnavailable, Code: types.ErrorCodeModelNotFound, MessageID: i18n.MsgDistributorGetChannelFailed,
				Params: map[string]any{"Group": showGroup, "Model": modelName, "Error": err.Error()},
			}
		}
		if channel == nil {
			if fallback := NextFallbackChannel(c, usingGroup, modelName); fallback != nil {
				return fallback, FallbackGroup(c, usingGroup), nil
			}
			// A configured pool that cannot serve this request must be
			// distinguishable from no pool at all (design D6/D10).
			if HasFallbackChannels() {
				RequestPolicy(c).AddEvent(PolicyEvent{Decision: PolicyDecision{Action: "stop", Reason: "fallback_exhausted", Source: "global"}})
			}
			status, messageID := http.StatusNotFound, i18n.MsgDistributorModelNotFound
			if configured {
				status, messageID = http.StatusServiceUnavailable, i18n.MsgDistributorNoAvailableChannel
			}
			return nil, selectGroup, &ChannelSelectError{
				StatusCode: status, Code: types.ErrorCodeModelNotFound, MessageID: messageID,
				Params: map[string]any{"Group": usingGroup, "Model": modelName}, NoAvailableChannel: true,
			}
		}
	}
	if ok, kind := model.ChannelSatisfiesFilters(channel, modelName, constraints.Filters); !ok {
		return nil, selectGroup, &ChannelSelectError{
			StatusCode: http.StatusServiceUnavailable, Code: types.ErrorCodeModelNotFound, MessageID: i18n.MsgDistributorNoAvailableChannel,
			Params:     map[string]any{"Group": common.GetContextKeyString(c, constant.ContextKeyUsingGroup), "Model": modelName},
			FilterKind: kind, Channel: channel, NoAvailableChannel: true,
		}
	}
	rememberDescentAnchor(c, selectGroup, channel)
	return channel, selectGroup, nil
}

// Origin-task pins report a fixed code so task polling can tell a retired
// channel from a malformed request.
func pinnedChannelUnavailable(pin dto.ChannelPin, statusCode int, messageID string) *ChannelSelectError {
	if pin.Source == dto.PinSourceOriginTask {
		return &ChannelSelectError{StatusCode: http.StatusBadRequest, Code: "origin_task_channel_disabled", Message: "origin_task_channel_disabled"}
	}
	return &ChannelSelectError{StatusCode: statusCode, MessageID: messageID}
}

// AppendUsedChannel records an attempted channel in the request's channel
// trail, which the retry log and the consume log's admin_info both read.
func AppendUsedChannel(c *gin.Context, channelID int) {
	c.Set("use_channel", append(c.GetStringSlice("use_channel"), fmt.Sprintf("%d", channelID)))
}

// HasFallbackChannels reports whether a global fallback channel pool is configured.
func HasFallbackChannels() bool {
	return model.HasFallbackChannels()
}

// FallbackStageActive reports whether this request has already entered the
// fallback stage.
func FallbackStageActive(c *gin.Context) bool {
	if c == nil {
		return false
	}
	_, exists := c.Get(channelFallbackStageKey)
	return exists
}

// EnterFallbackStage marks the request as being in the fallback stage, starting
// at the first pool layer. It is idempotent.
func EnterFallbackStage(c *gin.Context) {
	if c == nil {
		return
	}
	if _, exists := c.Get(channelFallbackStageKey); exists {
		return
	}
	c.Set(channelFallbackStageKey, 0)
}

// FallbackGroup resolves the group fallback channels are filtered by: the
// token group, or for an "auto" request the group already selected this
// request and otherwise the first enabled auto group ("" when none is enabled).
func FallbackGroup(c *gin.Context, tokenGroup string) string {
	if tokenGroup != "auto" {
		return tokenGroup
	}
	if group := common.GetContextKeyString(c, constant.ContextKeyAutoGroup); group != "" {
		return group
	}
	autoGroups := GetRequestAutoGroups(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	if len(autoGroups) == 0 {
		return ""
	}
	return autoGroups[0]
}

// NextFallbackChannel returns the next channel from the global fallback pool at
// the request's current fallback layer and advances the layer pointer. It
// returns nil when there is no pool, no eligible group, or the pool is
// exhausted for this group, model and request constraints; the pointer is
// never wrapped, and the caller decides whether to record an event.
func NextFallbackChannel(c *gin.Context, tokenGroup string, modelName string) *model.Channel {
	if c == nil || !HasFallbackChannels() {
		return nil
	}
	group := FallbackGroup(c, tokenGroup)
	if group == "" {
		return nil
	}
	EnterFallbackStage(c)
	idx := 0
	if current, exists := c.Get(channelFallbackStageKey); exists {
		if value, ok := current.(int); ok {
			idx = value
		}
	}
	channel, err := model.GetFallbackChannel(group, modelName, idx, GetChannelConstraints(c).Filters)
	if err != nil || channel == nil {
		return nil
	}
	c.Set(channelFallbackStageKey, idx+1)
	return channel
}
