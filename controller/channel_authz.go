package controller

import (
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

var (
	channelSensitiveFields    = service.ChannelSensitiveFields
	channelOperationalFields  = service.ChannelOperationalFields
	channelReadOnlyFields     = service.ChannelReadOnlyFields
	channelNonSensitiveFields = service.ChannelNonSensitiveFields
)

func channelHasSensitiveChanges(channel *PatchChannel, origin *model.Channel, requestData map[string]any) bool {
	present := make(map[string]struct{}, len(requestData))
	for field := range requestData {
		present[field] = struct{}{}
	}
	return service.ChannelHasSensitiveChanges(channel, origin, present)
}

func clearChannelReadOnlyFields(channel *PatchChannel, requestData map[string]any) {
	present := make(map[string]struct{}, len(requestData))
	for field := range requestData {
		present[field] = struct{}{}
	}
	service.ClearChannelReadOnlyFields(channel, present)
}
