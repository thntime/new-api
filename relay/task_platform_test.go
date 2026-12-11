package relay

import (
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestGetTaskPlatformPriority(t *testing.T) {
	c, _ := gin.CreateTestContext(nil)
	c.Set("platform", "fallback")
	assert.Equal(t, "fallback", string(GetTaskPlatform(c)))
	c.Set("channel_type", 59)
	assert.Equal(t, "59", string(GetTaskPlatform(c)))
	c.Set("task_plugin_key", "document-parser")
	assert.Equal(t, "document-parser", string(GetTaskPlatform(c)))
}

// 渠道类型本身承载任务插件：settings 没写 task_plugin_key 时按类型兜底，Gemini Veo
// 渠道只由 gemini_video 承接；CodeBuddy 只有媒体接入方式（media/raccoon）的任务走
// workbuddy_video，其余接入方式仍按渠道类型解析。
func TestGetTaskPlatformFallsBackToChannelTypePlugin(t *testing.T) {
	veo, _ := gin.CreateTestContext(nil)
	veo.Set("channel_type", constant.ChannelTypeGeminiVeo)
	assert.Equal(t, "gemini_video", string(GetTaskPlatform(veo)))

	for _, testCase := range []struct {
		region string
		want   string
	}{
		{"media", "workbuddy_video"},
		{"raccoon", "workbuddy_video"},
		{"cn", strconv.Itoa(constant.ChannelTypeCodeBuddy)},
		{"codearts", strconv.Itoa(constant.ChannelTypeCodeBuddy)},
		{"", strconv.Itoa(constant.ChannelTypeCodeBuddy)},
	} {
		c, _ := gin.CreateTestContext(nil)
		c.Set("channel_type", constant.ChannelTypeCodeBuddy)
		common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{CodeBuddyRegion: testCase.region})
		assert.Equal(t, testCase.want, string(GetTaskPlatform(c)), "codebuddy_region=%q", testCase.region)
	}

	// settings 绑定的插件优先于类型兜底。
	bound, _ := gin.CreateTestContext(nil)
	bound.Set("channel_type", constant.ChannelTypeGeminiVeo)
	bound.Set("task_plugin_key", "custom_video")
	assert.Equal(t, "custom_video", string(GetTaskPlatform(bound)))
}
