package model

import (
	"cmp"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

var group2model2channels map[string]map[string][]int // enabled channel
var channelsIDM map[int]*Channel                     // all channels include disabled
// channel2advancedCustomConfig caches parsed Advanced Custom (type 58) configs so
// path-aware selection avoids re-parsing JSON per request. Refreshed on full sync.
var channel2advancedCustomConfig map[int]*kitdto.AdvancedCustomConfig
var channelSyncLock sync.RWMutex

// channelCacheReloadLock runs one channel cache reload at a time, so a reload
// that read the database earlier never publishes over a later one.
var channelCacheReloadLock sync.Mutex

func InitChannelCache() {
	channelCacheReloadLock.Lock()
	defer channelCacheReloadLock.Unlock()
	if !common.MemoryCacheEnabled {
		InvalidatePricingCache()
		rebuildTaskAliasView()
		return
	}
	newChannelId2channel := make(map[int]*Channel)
	newChannel2advancedCustomConfig := make(map[int]*kitdto.AdvancedCustomConfig)
	var channels []*Channel
	if err := DB.Find(&channels).Error; err != nil {
		// Publishing a cache built from no channels would drop every route.
		common.SysError(common.LogText("channel cache: failed to load channels, keeping the previous cache: %v", err))
		return
	}
	for _, channel := range channels {
		newChannelId2channel[channel.Id] = channel
		if constant.IsAdvancedCustomChannelType(channel.Type) {
			if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
				newChannel2advancedCustomConfig[channel.Id] = config
			}
		}
	}
	var abilities []*Ability
	abilitiesErr := DB.Find(&abilities).Error
	if abilitiesErr != nil {
		// Routes below come from channels; abilities only names the groups.
		common.SysError(common.LogText("channel cache: failed to load abilities, building routes from channels only: %v", abilitiesErr))
	}
	groups := make(map[string]bool)
	for _, ability := range abilities {
		groups[ability.Group] = true
	}
	newGroup2model2channels := make(map[string]map[string][]int)
	for group := range groups {
		newGroup2model2channels[group] = make(map[string][]int)
	}
	enabledChannels := make([]*Channel, 0, len(channels))
	for _, channel := range channels {
		if channel.Status == common.ChannelStatusEnabled {
			enabledChannels = append(enabledChannels, channel)
		}
	}
	// Sort enabled channels once by descending priority so every (group, model)
	// bucket is populated in descending priority order without per-bucket sorts.
	slices.SortFunc(enabledChannels, func(a, b *Channel) int {
		return cmp.Compare(b.GetPriority(), a.GetPriority())
	})
	for _, channel := range enabledChannels {
		models := channel.GetModels()
		for group := range strings.SplitSeq(channel.Group, ",") {
			// Channels and abilities are read in two queries without a shared
			// snapshot, and a channel write updates the two tables separately.
			// An edit between the reads can leave a group out of abilities.
			model2channels := newGroup2model2channels[group]
			if model2channels == nil {
				if abilitiesErr == nil {
					common.SysLog(common.LogText("channel cache: group %q of channel #%d has no abilities rows", group, channel.Id))
				}
				model2channels = make(map[string][]int)
				newGroup2model2channels[group] = model2channels
			}
			for _, model := range models {
				model2channels[model] = append(model2channels[model], channel.Id)
			}
		}
	}

	channelSyncLock.Lock()
	group2model2channels = newGroup2model2channels
	//channelsIDM = newChannelId2channel
	for i, channel := range newChannelId2channel {
		if channel.ChannelInfo.IsMultiKey {
			channel.Keys = channel.GetKeys()
			if channel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
				if oldChannel, ok := channelsIDM[i]; ok {
					// 存在旧的渠道，如果是多key且轮询，保留轮询索引信息
					if oldChannel.ChannelInfo.IsMultiKey && oldChannel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
						channel.ChannelInfo.MultiKeyPollingIndex = oldChannel.ChannelInfo.MultiKeyPollingIndex
					}
				}
			}
		}
	}
	channelsIDM = newChannelId2channel
	channel2advancedCustomConfig = newChannel2advancedCustomConfig
	channelSyncLock.Unlock()
	// Lock ordering: InvalidatePricingCache acquires updatePricingLock, and
	// GetPricing (holding updatePricingLock) nests channelSyncLock.RLock via
	// loadPricingAdvancedCustomConfigs. channelSyncLock MUST be released before
	// invalidating the pricing cache, otherwise the reversed order deadlocks.
	InvalidatePricingCache()
	rebuildTaskAliasView()
	common.SysLog(common.LogText("channels synced from database"))
}

func SyncChannelCache(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog(common.LogText("syncing channels from database"))
		InitChannelCache()
	}
}

// descentLayerIndex 返回目标优先级层下标。anchorPriority 为 nil 时保持历史语义
// （retry 即降序层下标，越界 clamp 到最低层）；否则以第一个不高于 anchorPriority
// 的层为锚点，按 retry 环形向下推进。
func descentLayerIndex(prioritiesDesc []int64, anchorPriority *int64, retry int) int {
	if anchorPriority == nil {
		return min(retry, len(prioritiesDesc)-1)
	}
	above := sort.Search(len(prioritiesDesc), func(i int) bool { return prioritiesDesc[i] <= *anchorPriority })
	// shortcut: 锚点低于全部候选层时回退为最高层起算；锚点恒来自同组已选中渠道，故生产不可达
	return (above + retry) % len(prioritiesDesc)
}

func GetRandomSatisfiedChannel(
	group string,
	model string,
	retry int,
	filters []dto.ChannelFilter,
) (*Channel, error) {
	return getRandomSatisfiedChannel(group, model, retry, filters, nil)
}

// GetRandomSatisfiedChannelDescending 与 GetRandomSatisfiedChannel 相同，但从
// anchorPriority 所在的优先级层起，按 retry 环形向下推进（最低层后回绕最高层）。
func GetRandomSatisfiedChannelDescending(
	group string,
	model string,
	anchorPriority int64,
	retry int,
	filters []dto.ChannelFilter,
) (*Channel, error) {
	return getRandomSatisfiedChannel(group, model, retry, filters, &anchorPriority)
}

// GetFallbackChannel selects from the global fallback pool for a single request.
// layerIndex indexes the pool's own priority layers in descending order and is
// never wrapped: an index at or beyond the last layer yields no channel. The
// pool is intersected with the request's group, model and channel constraints.
func GetFallbackChannel(
	group string,
	model string,
	layerIndex int,
	filters []dto.ChannelFilter,
) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return getFallbackChannel(group, model, layerIndex, filters)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	if layerIndex < 0 {
		layerIndex = 0
	}

	// Same candidate source as normal selection: the exact model key first,
	// then the normalized model name when the exact key yields nothing.
	candidateIDs, _ := filterCandidateIDs(fallbackPoolMembers(group2model2channels[group][model]), model, filters)
	if len(candidateIDs) == 0 {
		normalizedModel := ratio_setting.RoutingMatchModelName(model)
		candidateIDs, _ = filterCandidateIDs(fallbackPoolMembers(group2model2channels[group][normalizedModel]), model, filters)
	}
	if len(candidateIDs) == 0 {
		return nil, nil
	}

	uniquePriorities := make(map[int64]bool)
	for _, channelId := range candidateIDs {
		channel, ok := channelsIDM[channelId]
		if !ok {
			return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channelId)
		}
		uniquePriorities[channel.GetPriority()] = true
	}
	sortedUniquePriorities := make([]int64, 0, len(uniquePriorities))
	for priority := range uniquePriorities {
		sortedUniquePriorities = append(sortedUniquePriorities, priority)
	}
	sort.Slice(sortedUniquePriorities, func(i, j int) bool { return sortedUniquePriorities[i] > sortedUniquePriorities[j] })

	if layerIndex >= len(sortedUniquePriorities) {
		return nil, nil
	}
	targetPriority := sortedUniquePriorities[layerIndex]

	targetChannels := make([]*Channel, 0, len(candidateIDs))
	for _, channelId := range candidateIDs {
		if channel, ok := channelsIDM[channelId]; ok && channel.GetPriority() == targetPriority {
			targetChannels = append(targetChannels, channel)
		}
	}
	return pickWeightedChannel(targetChannels), nil
}

// excludeFallbackChannels drops fallback-marked channels from normal candidates.
// The input slice is never mutated. Callers must hold channelSyncLock.
func excludeFallbackChannels(ids []int) []int {
	if len(ids) == 0 {
		return ids
	}
	kept := make([]int, 0, len(ids))
	for _, id := range ids {
		if !isFallbackChannelLocked(id) {
			kept = append(kept, id)
		}
	}
	return kept
}

// fallbackPoolMembers keeps only fallback-marked channels. The input slice is
// never mutated. Callers must hold channelSyncLock.
func fallbackPoolMembers(ids []int) []int {
	return slices.DeleteFunc(slices.Clone(ids), func(id int) bool {
		return !isFallbackChannelLocked(id)
	})
}

func fallbackEnabled() bool {
	return operation_setting.GetChannelAffinitySetting().FallbackEnabled
}

// isFallbackChannelLocked reports whether the cached channel is an active
// fallback channel. Callers must hold channelSyncLock (read or write).
func isFallbackChannelLocked(channelID int) bool {
	if !fallbackEnabled() {
		return false
	}
	channel, ok := channelsIDM[channelID]
	return ok && channel.ChannelInfo.IsFallback
}

// IsFallbackChannel reports whether the channel is marked as a fallback channel.
// A non-positive id, the global fallback switch off, or an unknown channel all
// yield false. The marker lives in the channel's own ChannelInfo, so the global
// option array is no longer consulted.
func IsFallbackChannel(channelID int) bool {
	if channelID <= 0 {
		return false
	}
	if !common.MemoryCacheEnabled {
		if !fallbackEnabled() {
			return false
		}
		flags, err := fallbackFlagsByIDs([]int{channelID})
		if err != nil {
			return false
		}
		return flags[channelID]
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	return isFallbackChannelLocked(channelID)
}

// HasFallbackChannels reports whether the global switch is on and at least one
// enabled channel carries the fallback marker. Marker detection and channel
// availability are separate questions: a disabled marked channel keeps its
// IsFallbackChannel result but does not open the fallback stage.
func HasFallbackChannels() bool {
	if !fallbackEnabled() {
		return false
	}
	if !common.MemoryCacheEnabled {
		// shortcut: without the memory cache this scans every enabled channel once.
		// HasFallbackChannels is a low-frequency guard, not a per-request path, so
		// the scan is acceptable; add an indexed marker column if that changes.
		var channels []Channel
		if err := DB.Select("id", "channel_info").Where("status = ?", common.ChannelStatusEnabled).Find(&channels).Error; err != nil {
			return false
		}
		for i := range channels {
			if channels[i].ChannelInfo.IsFallback {
				return true
			}
		}
		return false
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	for _, channel := range channelsIDM {
		if channel.Status == common.ChannelStatusEnabled && channel.ChannelInfo.IsFallback {
			return true
		}
	}
	return false
}

// fallbackFlagsByIDs reports which of the given channel ids carry the fallback
// marker, using a single IN query. Ids absent from the table are absent from the
// map, which reads as false.
func fallbackFlagsByIDs(ids []int) (map[int]bool, error) {
	flags := make(map[int]bool, len(ids))
	if len(ids) == 0 {
		return flags, nil
	}
	var channels []Channel
	if err := DB.Select("id", "channel_info").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return nil, err
	}
	for i := range channels {
		flags[channels[i].Id] = channels[i].ChannelInfo.IsFallback
	}
	return flags, nil
}

func getRandomSatisfiedChannel(
	group string,
	model string,
	retry int,
	filters []dto.ChannelFilter,
	anchorPriority *int64,
) (*Channel, error) {
	retry = max(retry, 0)

	// if memory cache is disabled, get channel directly from database
	if !common.MemoryCacheEnabled {
		return getChannel(group, model, retry, filters, anchorPriority)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	// First, try to find channels with the exact model name.
	channels, _ := filterCandidateIDs(group2model2channels[group][model], model, filters)
	channels = excludeFallbackChannels(channels)

	// If no channels found, try to find channels with the normalized model name.
	if len(channels) == 0 {
		normalizedModel := ratio_setting.RoutingMatchModelName(model)
		channels, _ = filterCandidateIDs(group2model2channels[group][normalizedModel], model, filters)
		channels = excludeFallbackChannels(channels)
	}

	if len(channels) == 0 {
		return nil, nil
	}

	if len(channels) == 1 {
		if channel, ok := channelsIDM[channels[0]]; ok {
			return channel, nil
		}
		return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channels[0])
	}

	// Cached lists are maintained in descending priority order. Walk once to
	// validate every channel ID and count the distinct priority bands. The
	// anchored descent ring may wrap, so it needs the total band count.
	sorted := true
	var prevPriority int64
	distinctCount := 0
	anchorBand := 0
	anchorFound := anchorPriority == nil
	for i, channelId := range channels {
		channel, ok := channelsIDM[channelId]
		if !ok {
			return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channelId)
		}
		priority := channel.GetPriority()
		if i == 0 {
			prevPriority = priority
			distinctCount = 1
			if anchorPriority != nil && priority <= *anchorPriority {
				anchorBand = 0
				anchorFound = true
			}
			continue
		}
		if priority > prevPriority {
			sorted = false
			continue
		}
		if !sorted {
			continue
		}
		if priority == prevPriority {
			continue
		}
		if anchorPriority != nil && !anchorFound && priority <= *anchorPriority {
			anchorBand = distinctCount
			anchorFound = true
		}
		prevPriority = priority
		distinctCount++
	}
	if anchorPriority != nil && !anchorFound {
		anchorBand = distinctCount
	}

	var candidates []int
	var targetPriority int64
	sumWeight, count := 0, 0
	if sorted {
		targetBand := min(retry, distinctCount-1)
		if anchorPriority != nil {
			targetBand = (anchorBand + retry) % distinctCount
		}
		// Locate the target band in a second linear pass. This keeps the
		// common sorted path allocation-free while supporting ring wrap.
		bandIndex := -1
		bandStart := 0
		var bandPriority int64
		for i, channelId := range channels {
			channel := channelsIDM[channelId]
			priority := channel.GetPriority()
			if i == 0 || priority != bandPriority {
				bandIndex++
				bandPriority = priority
				if bandIndex == targetBand {
					bandStart = i
				}
			}
			if bandIndex == targetBand {
				candidates = channels[bandStart : i+1]
				targetPriority = priority
				sumWeight += channel.GetWeight()
				count++
			}
			if bandIndex > targetBand {
				break
			}
		}
		if count == 1 {
			return channelsIDM[candidates[0]], nil
		}
	} else {
		priorities := make([]int64, 0, len(channels))
		for _, channelId := range channels {
			priorities = append(priorities, channelsIDM[channelId].GetPriority())
		}
		slices.SortFunc(priorities, func(a, b int64) int {
			return cmp.Compare(b, a)
		})
		priorities = slices.Compact(priorities)
		targetPriority = priorities[descentLayerIndex(priorities, anchorPriority, retry)]
		candidates = channels
		for _, channelId := range channels {
			channel := channelsIDM[channelId]
			if channel.GetPriority() == targetPriority {
				sumWeight += channel.GetWeight()
				count++
			}
		}
	}

	if count == 0 {
		return nil, fmt.Errorf("no channel found, group: %s, model: %s, priority: %d", group, model, targetPriority)
	}

	// smoothing factor and adjustment
	smoothingFactor := 1
	smoothingAdjustment := 0

	if sumWeight == 0 {
		// when all channels have weight 0, set sumWeight to the number of channels and set smoothing adjustment to 100
		// each channel's effective weight = 100
		sumWeight = count * 100
		smoothingAdjustment = 100
	} else if sumWeight/count < 10 {
		// when the average weight is less than 10, set smoothing factor to 100
		smoothingFactor = 100
	}

	// Calculate the total weight of all channels in the selected priority band
	totalWeight := sumWeight * smoothingFactor

	// Generate a random value in the range [0, totalWeight)
	randomWeight := rand.Intn(totalWeight)

	// Find a channel based on its weight
	for _, channelId := range candidates {
		channel := channelsIDM[channelId]
		if !sorted && channel.GetPriority() != targetPriority {
			continue
		}
		randomWeight -= channel.GetWeight()*smoothingFactor + smoothingAdjustment
		if randomWeight < 0 {
			return channel, nil
		}
	}
	// return null if no channel is not found
	return nil, errors.New("channel not found")
}

// PickWeightedChannel selects among channels at the same priority. A set
// with only zero weights is distributed uniformly.
func PickWeightedChannel(targetChannels []*Channel) (*Channel, error) {
	if len(targetChannels) == 0 {
		return nil, errors.New("no channel found")
	}
	sumWeight := 0
	for _, channel := range targetChannels {
		sumWeight += channel.GetWeight()
	}
	// smoothing factor and adjustment
	smoothingFactor := 1
	smoothingAdjustment := 0

	if sumWeight == 0 {
		// when all channels have weight 0, set sumWeight to the number of channels and set smoothing adjustment to 100
		// each channel's effective weight = 100
		sumWeight = len(targetChannels) * 100
		smoothingAdjustment = 100
	} else if sumWeight/len(targetChannels) < 10 {
		// when the average weight is less than 10, set smoothing factor to 100
		smoothingFactor = 100
	}

	// Calculate the total weight of all channels up to endIdx
	totalWeight := sumWeight * smoothingFactor

	// Generate a random value in the range [0, totalWeight)
	randomWeight := rand.Intn(totalWeight)

	// Find a channel based on its weight
	for _, channel := range targetChannels {
		randomWeight -= channel.GetWeight()*smoothingFactor + smoothingAdjustment
		if randomWeight < 0 {
			return channel, nil
		}
	}
	// return null if no channel is not found
	return nil, errors.New("channel not found")
}

// pickWeightedChannel keeps the local fallback callers' nullable result while
// sharing the upstream weighted selection implementation.
func pickWeightedChannel(targetChannels []*Channel) *Channel {
	channel, _ := PickWeightedChannel(targetChannels)
	return channel
}

func CacheGetChannel(id int) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetChannelById(id, true)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("channel #%d no longer exists", id)
	}
	return c, nil
}

func CacheGetChannelInfo(id int) (*ChannelInfo, error) {
	if !common.MemoryCacheEnabled {
		channel, err := GetChannelById(id, true)
		if err != nil {
			return nil, err
		}
		return &channel.ChannelInfo, nil
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("channel #%d no longer exists", id)
	}
	return &c.ChannelInfo, nil
}

func CacheUpdateChannelStatus(id int, status int) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel, ok := channelsIDM[id]; ok {
		channel.Status = status
	}
	if status != common.ChannelStatusEnabled {
		// delete the channel from group2model2channels
		for group, model2channels := range group2model2channels {
			for model, channels := range model2channels {
				for i, channelId := range channels {
					if channelId == id {
						// remove the channel from the slice
						group2model2channels[group][model] = append(channels[:i], channels[i+1:]...)
						break
					}
				}
			}
		}
	}
}

func CacheUpdateChannel(channel *Channel) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	if channel == nil {
		channelSyncLock.Unlock()
		return
	}

	if channelsIDM == nil {
		channelsIDM = make(map[int]*Channel)
	}
	if oldChannel, ok := channelsIDM[channel.Id]; ok {
		logger.LogDebug(nil, "CacheUpdateChannel before: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, oldChannel.ChannelInfo.MultiKeyPollingIndex)
	}
	channelsIDM[channel.Id] = channel
	if channel2advancedCustomConfig == nil {
		channel2advancedCustomConfig = make(map[int]*kitdto.AdvancedCustomConfig)
	}
	delete(channel2advancedCustomConfig, channel.Id)
	if constant.IsAdvancedCustomChannelType(channel.Type) {
		if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
			channel2advancedCustomConfig[channel.Id] = config
		}
	}
	logger.LogDebug(nil, "CacheUpdateChannel after: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, channel.ChannelInfo.MultiKeyPollingIndex)
	// Lock ordering: do NOT hold channelSyncLock while calling
	// InvalidatePricingCache. GetPricing acquires updatePricingLock first and then
	// channelSyncLock.RLock (via loadPricingAdvancedCustomConfigs); acquiring
	// updatePricingLock while holding channelSyncLock would be an AB-BA deadlock.
	channelSyncLock.Unlock()
	InvalidatePricingCache()
}
