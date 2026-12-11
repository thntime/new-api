package common

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
)

func TestClineChannelType2APIType(t *testing.T) {
	apiType, ok := ChannelType2APIType(constant.ChannelTypeCline)
	require.True(t, ok)
	require.Equal(t, constant.APITypeCline, apiType)
}

func TestCodeBuddyChannelType2APIType(t *testing.T) {
	apiType, ok := ChannelType2APIType(constant.ChannelTypeCodeBuddy)
	require.True(t, ok)
	require.Equal(t, constant.APITypeCodeBuddy, apiType)
}

func TestSenseNovaChannelType2APIType(t *testing.T) {
	apiType, ok := ChannelType2APIType(constant.ChannelTypeSenseNova)
	require.True(t, ok)
	require.Equal(t, constant.APITypeSenseNova, apiType)
}

// Gemini Veo 渠道没有原生 Go 适配器，请求全部由绑定的任务插件桥接，因此不登记
// APIType：未登记使 /v1/models 回落到插件声明的模型，也避免 OpenAI 适配器被当成
// 它的文本适配器。
func TestGeminiVeoChannelTypeHasNoNativeAPIType(t *testing.T) {
	apiType, ok := ChannelType2APIType(constant.ChannelTypeGeminiVeo)
	require.False(t, ok)
	require.Equal(t, constant.APITypeOpenAI, apiType, "未登记的类型沿用共用的 OpenAI 兜底值")
}
