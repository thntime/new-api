package relay

import (
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/constant"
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
// 渠道只由 gemini_video 承接；CodeBuddy 不再按接入方式分流。
func TestGetTaskPlatformFallsBackToChannelTypePlugin(t *testing.T) {
	veo, _ := gin.CreateTestContext(nil)
	veo.Set("channel_type", constant.ChannelTypeGeminiVeo)
	assert.Equal(t, "gemini_video", string(GetTaskPlatform(veo)))

	codebuddy, _ := gin.CreateTestContext(nil)
	codebuddy.Set("channel_type", constant.ChannelTypeCodeBuddy)
	assert.Equal(t, strconv.Itoa(constant.ChannelTypeCodeBuddy), string(GetTaskPlatform(codebuddy)))

	// settings 绑定的插件优先于类型兜底。
	bound, _ := gin.CreateTestContext(nil)
	bound.Set("channel_type", constant.ChannelTypeCodeBuddy)
	bound.Set("task_plugin_key", "custom_video")
	assert.Equal(t, "custom_video", string(GetTaskPlatform(bound)))
}
