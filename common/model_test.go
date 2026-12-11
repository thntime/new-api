package common_test

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
)

func TestWanEndpointsDistinguishImagesFromVideos(t *testing.T) {
	for _, name := range []string{
		"wan2.7-image-pro", "wan2.7-image", "wan2.6-image", "wan2.6-t2i",
		"wan2.5-t2i-preview", "wan2.2-t2i-flash", "wan2.2-t2i-plus",
		"wanx2.1-t2i-turbo", "wanx2.1-t2i-plus", "wanx2.0-t2i-turbo",
	} {
		t.Run(name, func(t *testing.T) {
			assert.Contains(t, common.GetEndpointTypesByChannelType(constant.ChannelTypeAli, name), constant.EndpointTypeImageGeneration)
		})
	}
	for _, name := range []string{
		"wanx2.1-t2v-plus", "wanx2.1-t2v-turbo", "wanx2.1-i2v-plus", "wanx2.1-i2v-turbo",
	} {
		t.Run(name, func(t *testing.T) {
			assert.NotContains(t, common.GetEndpointTypesByChannelType(constant.ChannelTypeAli, name), constant.EndpointTypeImageGeneration)
		})
	}
}

func TestCodeBuddyChannelEndpointTypes(t *testing.T) {
	endpoints := common.GetEndpointTypesByChannelType(constant.ChannelTypeCodeBuddy, "any-model")
	assert.Contains(t, endpoints, constant.EndpointTypeOpenAI)
	assert.Contains(t, endpoints, constant.EndpointTypeOpenAIResponse)
	assert.Contains(t, endpoints, constant.EndpointTypeAnthropic)
}

// /v1/models reports the DeepSeek Search and Fetch routing names with their
// own endpoint on the channels that relay them; chat models report every
// protocol DeepSeek serves.
func TestDeepSeekToolRoutingNamesReportTheirEndpoint(t *testing.T) {
	for _, channelType := range []int{constant.ChannelTypeDeepSeek, constant.ChannelTypeNewAPI} {
		assert.Equal(t, []constant.EndpointType{constant.EndpointTypeDeepSeekToolsSearch}, common.GetEndpointTypesByChannelType(channelType, constant.DeepSeekSearchModel))
		assert.Equal(t, []constant.EndpointType{constant.EndpointTypeDeepSeekToolsFetch}, common.GetEndpointTypesByChannelType(channelType, constant.DeepSeekFetchModel))
	}
	assert.Equal(t, []constant.EndpointType{
		constant.EndpointTypeOpenAI,
		constant.EndpointTypeOpenAIResponse,
		constant.EndpointTypeAnthropic,
	}, common.GetEndpointTypesByChannelType(constant.ChannelTypeDeepSeek, "deepseek-flash"))
}

// Gemini Veo 渠道只由任务插件桥接图片与视频生成：它声明这两个端点，没有文本端点；
// 图片模型名不会让图片端点重复出现。
func TestGeminiVeoChannelEndpointTypes(t *testing.T) {
	want := []constant.EndpointType{constant.EndpointTypeImageGeneration, constant.EndpointTypeOpenAIVideo}
	for _, name := range []string{"gemini-4-hydrogen", "gemini-4-neon", "raccoon-image-gen"} {
		assert.Equal(t, want, common.GetEndpointTypesByChannelType(constant.ChannelTypeGeminiVeo, name), name)
	}
}

// CodeBuddy 的媒体接入方式用图片模型名区分生图：这些模型必须拿到图片端点，
// 而对话模型不能。
func TestCodeBuddyMediaModelsReportImageEndpoint(t *testing.T) {
	for _, name := range []string{"hunyuan-image-alpha", "hunyuan-image-v3.0-art", "raccoon-image-gen"} {
		assert.Contains(t, common.GetEndpointTypesByChannelType(constant.ChannelTypeCodeBuddy, name), constant.EndpointTypeImageGeneration, name)
	}
	assert.NotContains(t, common.GetEndpointTypesByChannelType(constant.ChannelTypeCodeBuddy, "glm-4.6"), constant.EndpointTypeImageGeneration)
}
