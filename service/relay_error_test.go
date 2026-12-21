package service

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestShouldRetryRelayErrorHonorsChannelPinOnChannelError(t *testing.T) {
	err := types.NewError(errors.New("channel failed"), types.ErrorCodeChannelNoAvailableKey)
	for _, test := range []struct {
		name      string
		pin       *dto.ChannelPin
		wantRetry bool
	}{
		{name: "unrestricted channel error", wantRetry: true},
		{
			name: "single attempt pin suppresses channel error retry",
			pin: &dto.ChannelPin{
				ChannelId: 1, Source: dto.PinSourceToken, Rank: dto.PinRankToken, RetryMode: dto.PinRetrySingleAttempt,
			},
			wantRetry: false,
		},
		{
			name: "origin task pin permits retry on the same channel",
			pin: &dto.ChannelPin{
				ChannelId: 1, Source: dto.PinSourceOriginTask, Rank: dto.PinRankOriginTask, RetryMode: dto.PinRetrySameChannel,
			},
			wantRetry: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			if test.pin != nil {
				GetChannelConstraints(c).AddPin(*test.pin)
			}
			assert.Equal(t, test.wantRetry, ShouldRetryRelayError(c, err, 1))
		})
	}
}

func TestProcessChannelErrorMasksDisableReasonAndNotification(t *testing.T) {
	previousDB, previousType := model.DB, common.MainDatabaseType()
	previousCache, previousRedis := common.MemoryCacheEnabled, common.RedisEnabled
	previousAutoDisable, previousErrorLog := common.AutomaticDisableChannelEnabled, constant.ErrorLogEnabled
	previousNotifyLimit := constant.NotifyLimitCount
	previousClient, previousWorker := httpClient, system_setting.WorkerUrl
	fetch := system_setting.GetFetchSetting()
	previousFetch := *fetch
	t.Cleanup(func() {
		model.DB = previousDB
		common.SetMainDatabaseType(previousType)
		common.MemoryCacheEnabled, common.RedisEnabled = previousCache, previousRedis
		common.AutomaticDisableChannelEnabled, constant.ErrorLogEnabled = previousAutoDisable, previousErrorLog
		constant.NotifyLimitCount = previousNotifyLimit
		httpClient, system_setting.WorkerUrl = previousClient, previousWorker
		*fetch = previousFetch
	})
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, database.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.User{}))
	model.DB = database
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	common.MemoryCacheEnabled, common.RedisEnabled = false, false
	common.AutomaticDisableChannelEnabled, constant.ErrorLogEnabled = true, false
	constant.NotifyLimitCount = 10
	channel := &model.Channel{Name: "relay-review", Key: "fixture-key", Type: 1, Status: common.ChannelStatusEnabled, Group: "default", Models: "test-model"}
	require.NoError(t, channel.Insert())
	notifications := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		notifications <- body
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	httpClient, system_setting.WorkerUrl = server.Client(), ""
	fetch.EnableSSRFProtection = false
	settings, err := common.Marshal(kitdto.UserSetting{NotifyType: kitdto.NotifyTypeWebhook, WebhookUrl: server.URL})
	require.NoError(t, err)
	root := &model.User{Username: "notification-test-root", Role: common.RoleRootUser, Status: common.UserStatusEnabled, Setting: string(settings)}
	require.NoError(t, database.Create(root).Error)
	notifyKey := fmt.Sprintf("%d:%s:%s", root.Id, formatNotifyType(channel.Id, common.ChannelStatusAutoDisabled), time.Now().Format("2006010215"))
	notifyLimitStore.Delete(notifyKey)
	t.Cleanup(func() { notifyLimitStore.Delete(notifyKey) })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "https://private.example.com")
	apiErr := types.NewErrorWithStatusCode(errors.New("upstream https://private.example.com/path?token=review-token api_key:review-secret"), types.ErrorCodeChannelNoAvailableKey, http.StatusUnauthorized)
	ProcessChannelError(c, types.ChannelError{ChannelId: channel.Id, ChannelName: channel.Name, AutoBan: true}, apiErr, nil)
	var notification WebhookPayload
	select {
	case payload := <-notifications:
		require.NoError(t, common.Unmarshal(payload, &notification))
	case <-time.After(5 * time.Second):
		t.Fatal("automatic channel-disable notification was not delivered")
	}
	loaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, common.ChannelStatusAutoDisabled, loaded.Status)
	wantReason := "status_code=401, upstream https://***.com/***?token=*** api_key:***"
	assert.Equal(t, wantReason, loaded.GetOtherInfo()["status_reason"])
	assert.Contains(t, notification.Content, wantReason)
	assert.NotContains(t, notification.Content, "review-token")
	assert.NotContains(t, notification.Content, "review-secret")
	assert.Equal(t, http.StatusUnauthorized, apiErr.StatusCode)
}

// Only addresses the admin configured are masked: a channel on the base URL
// new-api presets reaches a public official endpoint, and so do adaptors that
// build official endpoints themselves.
func TestUpstreamAddressesMaskOnlyConfiguredAddresses(t *testing.T) {
	for _, tc := range []struct {
		name        string
		channelType int
		baseURL     string
		origin      string
		proxyEnv    string
		message     string
		want        string
	}{
		{
			name:        "preset base URL stays readable",
			channelType: constant.ChannelTypeAnthropic,
			baseURL:     "https://api.anthropic.com",
			origin:      "https://api.anthropic.com",
			message:     "request to https://api.anthropic.com/v1/messages failed, see https://platform.claude.com/docs/en/build-with-claude/task-budgets",
			want:        "request to https://api.anthropic.com/v1/messages failed, see https://platform.claude.com/docs/en/build-with-claude/task-budgets",
		},
		{
			name:        "official endpoint built by the adaptor stays readable",
			channelType: constant.ChannelTypeVertexAi,
			origin:      "https://us-central1-aiplatform.googleapis.com",
			message:     "request to https://us-central1-aiplatform.googleapis.com/v1/projects failed",
			want:        "request to https://us-central1-aiplatform.googleapis.com/v1/projects failed",
		},
		{
			name:        "configured base URL is masked",
			channelType: constant.ChannelTypeOpenAI,
			baseURL:     "https://relay.private.example",
			origin:      "https://relay.private.example",
			message:     "request to https://relay.private.example/v1/chat/completions failed",
			want:        "request to https://***.example/***/***/*** failed",
		},
		{
			name:        "absolute Advanced Custom route is masked",
			channelType: constant.ChannelTypeAdvancedCustom,
			origin:      "https://route.private.example",
			message:     "dial tcp: lookup route.private.example: no such host",
			want:        "Network connection failed or server not responding",
		},
		{
			name:        "environment proxy is masked on a preset channel",
			channelType: constant.ChannelTypeAnthropic,
			baseURL:     "https://api.anthropic.com",
			proxyEnv:    "http://egress.private.invalid:8080",
			message:     "proxyconnect tcp: dial tcp: lookup egress.private.invalid: no such host",
			want:        "Network connection failed or server not responding",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HTTPS_PROXY", tc.proxyEnv)
			t.Setenv("HTTP_PROXY", "")
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(c, constant.ContextKeyChannelType, tc.channelType)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, tc.baseURL)
			common.SetContextKey(c, constant.ContextKeyUpstreamRequestOrigin, tc.origin)
			apiErr := types.NewErrorWithStatusCode(errors.New(tc.message), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway)

			assert.Equal(t, tc.want, apiErr.ToOpenAIError(common.UpstreamAddresses(c)...).Message)
		})
	}
}

// seedFallbackPoolChannels inserts enabled channels into the shared test
// database and marks them as fallback channels, so a retry-policy case runs with
// a real configured pool. The rows are removed on cleanup.
func seedFallbackPoolChannels(t *testing.T, ids ...int) {
	t.Helper()
	for _, id := range ids {
		priority := int64(6)
		channel := &model.Channel{
			Id:       id,
			Type:     constant.ChannelTypeOpenAI,
			Key:      fmt.Sprintf("key-%d", id),
			Name:     fmt.Sprintf("fallback-%d", id),
			Status:   common.ChannelStatusEnabled,
			Group:    "default",
			Models:   "retry-policy-model",
			Priority: &priority,
		}
		require.NoError(t, model.DB.Create(channel).Error)
	}
	t.Cleanup(func() { require.NoError(t, model.DB.Where("id IN ?", ids).Delete(&model.Channel{}).Error) })
	markFallbackChannels(t, ids)
}

func TestDecideRelayRetryReasons(t *testing.T) {
	upstream := func(status int) *types.NewAPIError {
		return types.NewOpenAIError(errors.New("upstream"), types.ErrorCodeBadResponseStatusCode, status)
	}
	for _, tc := range []struct {
		name    string
		err     *types.NewAPIError
		retries int
		setup   func(*gin.Context)
		want    PolicyDecision
	}{
		{name: "retry status matched", err: upstream(http.StatusTooManyRequests), retries: 1, want: PolicyDecision{Action: "retry", Reason: "retry_status_matched", Source: "global"}},
		{name: "status outside retry rules", err: upstream(http.StatusBadRequest), retries: 1, want: PolicyDecision{Action: "stop", Reason: "status_not_retryable", Source: "global"}},
		{name: "attempt budget exhausted", err: upstream(http.StatusTooManyRequests), retries: 0, want: PolicyDecision{Action: "stop", Reason: "attempt_budget_exhausted", Source: "global"}},
		{name: "always skipped status", err: upstream(http.StatusGatewayTimeout), retries: 1, want: PolicyDecision{Action: "stop", Reason: "system_retry_exclusion", Source: "system"}},
		{name: "success status never retries", err: upstream(http.StatusOK), retries: 1, want: PolicyDecision{Action: "stop", Reason: "system_retry_exclusion", Source: "system"}},
		{name: "skip retry error", err: types.NewErrorWithStatusCode(errors.New("local"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry()), retries: 1, want: PolicyDecision{Action: "stop", Reason: "non_retryable_error", Source: "system"}},
		{name: "channel error retries without budget", err: types.NewError(errors.New("no key"), types.ErrorCodeChannelNoAvailableKey), retries: 0, want: PolicyDecision{Action: "retry", Reason: "channel_error", Source: "system"}},
		{name: "single attempt pin", err: upstream(http.StatusTooManyRequests), retries: 1, setup: func(c *gin.Context) {
			GetChannelConstraints(c).AddPin(dto.ChannelPin{ChannelId: 1, Source: dto.PinSourceToken, Rank: dto.PinRankToken, RetryMode: dto.PinRetrySingleAttempt})
		}, want: PolicyDecision{Action: "stop", Reason: "pinned_channel", Source: "channel_constraint"}},
		{name: "strict session", err: upstream(http.StatusTooManyRequests), retries: 1, setup: func(c *gin.Context) {
			c.Set(ginKeyChannelAffinitySkipRetry, true)
			RequestPolicy(c).SessionModeSource = "global"
		}, want: PolicyDecision{Action: "stop", Reason: "strict_session", Source: "global"}},
		{name: "nil error", retries: 1, want: PolicyDecision{Action: "stop", Reason: "request_completed", Source: "system"}},
		// Fallback-pool guardrails: DecideRelayRetry must not consult the pool,
		// so the strict stop and the budget stop stay byte-identical.
		{name: "strict session without fallback pool", err: upstream(http.StatusTooManyRequests), retries: 1, setup: func(c *gin.Context) {
			c.Set(ginKeyChannelAffinitySkipRetry, true)
			RequestPolicy(c).SessionModeSource = "global"
			markFallbackChannels(t, nil)
		}, want: PolicyDecision{Action: "stop", Reason: "strict_session", Source: "global"}},
		{name: "strict session with fallback pool still stops at policy layer", err: upstream(http.StatusTooManyRequests), retries: 1, setup: func(c *gin.Context) {
			c.Set(ginKeyChannelAffinitySkipRetry, true)
			RequestPolicy(c).SessionModeSource = "global"
			seedFallbackPoolChannels(t, 8801, 8802)
		}, want: PolicyDecision{Action: "stop", Reason: "strict_session", Source: "global"}},
		{name: "attempt budget exhausted without fallback pool", err: upstream(http.StatusTooManyRequests), retries: 0, setup: func(c *gin.Context) {
			markFallbackChannels(t, nil)
		}, want: PolicyDecision{Action: "stop", Reason: "attempt_budget_exhausted", Source: "global"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			if tc.setup != nil {
				tc.setup(c)
			}
			decision := DecideRelayRetry(c, tc.err, tc.retries)
			assert.Equal(t, tc.want, decision)
			assert.Equal(t, tc.want.Action == "retry", ShouldRetryRelayError(c, tc.err, tc.retries))
		})
	}
}

func TestRequestPolicyEventsReachLogAdminInfo(t *testing.T) {
	previousAutoDisable := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previousAutoDisable })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Set("auto_ban", true)
	c.Set("channel_id", 7)
	state := RequestPolicy(c)
	state.BeginAttempt(&model.Channel{Id: 7}, "default")
	apiErr := types.NewOpenAIError(errors.New("invalid credential"), types.ErrorCodeBadResponseStatusCode, http.StatusUnauthorized)
	RecordPolicyFailure(c, 7, apiErr, DecideRelayRetry(c, apiErr, 0))

	failed := model.NewLogOther()
	AppendRelayLogAdminInfo(c, nil, failed)
	events, ok := failed.Snapshot()["admin_info"].(map[string]any)["request_policy"].([]PolicyEvent)
	require.True(t, ok, "a failed relay exposes its decision events to administrators")
	require.Len(t, events, 3)
	assert.Equal(t, PolicyDecision{Action: "attempt", Reason: "channel_selected", Source: "routing"}, events[0].Decision)
	assert.Equal(t, "default", events[0].Group)
	assert.Equal(t, PolicyDecision{Action: "failure", Reason: "upstream_failure", Source: "upstream"}, events[1].Decision)
	assert.Equal(t, http.StatusUnauthorized, events[1].Status)
	assert.Equal(t, PolicyDecision{Action: "stop", Reason: "attempt_budget_exhausted", Source: "global"}, events[2].Decision)
	assert.Equal(t, "channel_disable_requested", events[2].Health, "the health entry follows the automatic disable rules")
	common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
	RecordPolicyFailure(c, 7, apiErr, DecideRelayRetry(c, apiErr, 0))
	assert.Equal(t, "key_disable_requested", state.Events()[4].Health)

	state.BeginAttempt(&model.Channel{Id: 8}, "default")
	c.Set("channel_id", 8)
	MarkRequestPolicySuccess(c, nil)
	MarkRequestPolicySuccess(c, nil)
	succeeded := model.NewLogOther()
	AppendRelayLogAdminInfo(c, nil, succeeded)
	events, ok = succeeded.Snapshot()["admin_info"].(map[string]any)["request_policy"].([]PolicyEvent)
	require.True(t, ok, "a successful relay exposes its decision events to administrators")
	require.Len(t, events, 7, "the outcome is recorded once")
	assert.Equal(t, PolicyDecision{Action: "success", Reason: "request_completed", Source: "upstream"}, events[6].Decision)
	assert.Equal(t, 8, events[6].ChannelID)
	assert.Equal(t, 2, events[6].Attempt)
	assert.True(t, state.Successful)

	untouched, _ := gin.CreateTestContext(httptest.NewRecorder())
	other := model.NewLogOther()
	AppendRelayLogAdminInfo(untouched, nil, other)
	assert.NotContains(t, other.Snapshot()["admin_info"], "request_policy", "requests without decisions do not carry an empty record")
}

// Automatic disabling only reacts to failures that say something about the
// channel. Errors new-api raised itself before or without an upstream answer
// never disable it, even when their text matches a disable keyword, while
// upstream credential failures and channel errors still do.
func TestShouldDisableChannelIgnoresLocalErrors(t *testing.T) {
	previousAutoDisable := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previousAutoDisable })
	upstreamKeyErr := types.WithOpenAIError(types.OpenAIError{Message: "Incorrect API key provided", Type: "invalid_request_error", Code: "invalid_api_key"}, http.StatusUnauthorized)
	for _, tc := range []struct {
		name        string
		err         *types.NewAPIError
		source      string
		wantDisable bool
		wantRetry   bool
	}{
		{name: "upstream invalid key", err: upstreamKeyErr, source: "upstream", wantDisable: true, wantRetry: true},
		{name: "upstream keyword in a 403 response", err: types.NewOpenAIError(errors.New("Permission denied"), types.ErrorCodeBadResponseStatusCode, http.StatusForbidden), source: "upstream", wantDisable: true, wantRetry: true},
		{name: "upstream keyword in an adaptor-parsed body", err: types.NewError(errors.New("Your credit balance is too low"), types.ErrorCodeBadResponseBody), source: "upstream", wantDisable: true, wantRetry: false},
		{name: "channel key error", err: types.NewError(errors.New("invalid auth"), types.ErrorCodeChannelInvalidKey), source: "channel", wantDisable: true, wantRetry: true},
		{name: "channel model mapping error", err: types.NewError(errors.New("bad mapping"), types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry()), source: "channel", wantDisable: true, wantRetry: true},
		{name: "local 401 from request conversion", err: types.NewErrorWithStatusCode(errors.New("bad image"), types.ErrorCodeConvertRequestFailed, http.StatusUnauthorized), source: "local", wantDisable: false, wantRetry: true},
		{name: "local error carrying a disable keyword from client input", err: types.NewError(errors.New("fetch https://x.invalid/Permission denied failed"), types.ErrorCodeConvertRequestFailed), source: "local", wantDisable: false, wantRetry: true},
		{name: "override condition type mismatch", err: types.NewErrorWithStatusCode(errors.New("comparison failed for path temperature"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry()), source: "local", wantDisable: false, wantRetry: false},
		{name: "local wrapper around an upstream key error", err: types.NewErrorWithStatusCode(upstreamKeyErr, types.ErrorCodeInvalidRequest, http.StatusUnauthorized), source: "upstream", wantDisable: true, wantRetry: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			assert.Equal(t, tc.source, RelayErrorSource(tc.err))
			assert.Equal(t, tc.wantDisable, ShouldDisableChannel(tc.err))
			assert.Equal(t, tc.wantRetry, DecideRelayRetry(c, tc.err, 1).Action == "retry")

			c.Set("auto_ban", true)
			RecordPolicyFailure(c, 7, tc.err, DecideRelayRetry(c, tc.err, 1))
			events := RequestPolicy(c).Events()
			require.Len(t, events, 2)
			assert.Equal(t, tc.source, events[0].ErrorSource)
			wantHealth := "unchanged"
			if tc.wantDisable {
				wantHealth = "channel_disable_requested"
			}
			assert.Equal(t, wantHealth, events[1].Health, "the logged health matches the disable decision")
		})
	}
}

func setupAutoDisableFailureWindowTest(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB, previousType := model.DB, common.MainDatabaseType()
	previousCache, previousRedis := common.MemoryCacheEnabled, common.RedisEnabled
	previousAutoDisable, previousAutoEnable := common.AutomaticDisableChannelEnabled, common.AutomaticEnableChannelEnabled
	previousErrorLog, previousNotifyLimit := constant.ErrorLogEnabled, constant.NotifyLimitCount
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.User{}, &model.Option{}, &model.SystemTask{}))
	model.DB = database
	common.OptionMapRWMutex.Lock()
	previousOptions := maps.Clone(common.OptionMap)
	common.OptionMap = maps.Clone(model.CurrentRequestPolicy().Options)
	common.OptionMapRWMutex.Unlock()
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	common.MemoryCacheEnabled, common.RedisEnabled = false, false
	common.AutomaticDisableChannelEnabled, common.AutomaticEnableChannelEnabled = true, false
	constant.ErrorLogEnabled, constant.NotifyLimitCount = false, 10
	t.Cleanup(func() {
		model.DB = previousDB
		common.SetMainDatabaseType(previousType)
		common.MemoryCacheEnabled, common.RedisEnabled = previousCache, previousRedis
		common.AutomaticDisableChannelEnabled, common.AutomaticEnableChannelEnabled = previousAutoDisable, previousAutoEnable
		constant.ErrorLogEnabled, constant.NotifyLimitCount = previousErrorLog, previousNotifyLimit
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previousOptions
		common.OptionMapRWMutex.Unlock()
		require.NoError(t, sqlDB.Close())
	})
	return database
}

func setAutoDisableFailureWindowForTest(t *testing.T, minutes, count int) {
	t.Helper()
	previous := model.CurrentRequestPolicy().Options
	previousMinutes, previousCount := previous["AutomaticDisableFailureWindowMinutes"], previous["AutomaticDisableFailureCount"]
	require.NotEmpty(t, previousMinutes)
	require.NotEmpty(t, previousCount)
	require.NoError(t, model.UpdateRequestPolicyOptions(map[string]string{
		"AutomaticDisableFailureWindowMinutes": fmt.Sprintf("%d", minutes),
		"AutomaticDisableFailureCount":         fmt.Sprintf("%d", count),
	}))
	t.Cleanup(func() {
		require.NoError(t, model.UpdateRequestPolicyOptions(map[string]string{
			"AutomaticDisableFailureWindowMinutes": previousMinutes,
			"AutomaticDisableFailureCount":         previousCount,
		}))
	})
}

func useAutoDisableFailureWindowClock(t *testing.T, now *time.Time) {
	t.Helper()
	previous := channelFailureWindows
	channelFailureWindows = newChannelFailureWindowStore(func() time.Time { return *now })
	t.Cleanup(func() { channelFailureWindows = previous })
}

func insertAutoDisableFailureWindowChannel(t *testing.T, multiKey bool) *model.Channel {
	t.Helper()
	autoBan := 1
	channel := &model.Channel{
		Name: "failure-window", Type: constant.ChannelTypeOpenAI, Key: "fixture-key", Status: common.ChannelStatusEnabled,
		Group: "default", Models: "test-model", AutoBan: &autoBan,
	}
	if multiKey {
		channel.Key = "key-a\nkey-b"
		channel.ChannelInfo = model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyMode: constant.MultiKeyModePolling}
	}
	require.NoError(t, channel.Insert())
	return channel
}

func autoDisableFailureWindowError(status int) *types.NewAPIError {
	return types.NewOpenAIError(errors.New("upstream failure"), types.ErrorCodeBadResponseStatusCode, status)
}

func TestAutoDisableFailureWindowSlidesAndResets(t *testing.T) {
	t.Run("sliding window keeps later failures", func(t *testing.T) {
		setupAutoDisableFailureWindowTest(t)
		setAutoDisableFailureWindowForTest(t, 10, 3)
		now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
		useAutoDisableFailureWindowClock(t, &now)
		channel := insertAutoDisableFailureWindowChannel(t, false)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		channelError := types.ChannelError{ChannelId: channel.Id, ChannelName: channel.Name, AutoBan: true, UsingKey: channel.Key}
		failure := autoDisableFailureWindowError(http.StatusUnauthorized)

		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
		now = now.Add(6 * time.Minute)
		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
		now = now.Add(5 * time.Minute)
		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil), "the oldest failure is out of window while the other two still count")
		loaded, err := model.GetChannelById(channel.Id, true)
		require.NoError(t, err)
		assert.Equal(t, common.ChannelStatusEnabled, loaded.Status)

		now = now.Add(5 * time.Minute)
		assert.True(t, ProcessChannelError(ctx, channelError, failure, nil), "the failure exactly at the window boundary counts")
		require.Eventually(t, func() bool {
			loaded, err := model.GetChannelById(channel.Id, true)
			return err == nil && loaded.Status == common.ChannelStatusAutoDisabled
		}, 2*time.Second, 10*time.Millisecond)
	})

	t.Run("success clears the streak", func(t *testing.T) {
		setupAutoDisableFailureWindowTest(t)
		setAutoDisableFailureWindowForTest(t, 10, 3)
		now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
		useAutoDisableFailureWindowClock(t, &now)
		channel := insertAutoDisableFailureWindowChannel(t, false)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		channelError := types.ChannelError{ChannelId: channel.Id, ChannelName: channel.Name, AutoBan: true, UsingKey: channel.Key}
		failure := autoDisableFailureWindowError(http.StatusUnauthorized)

		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
		now = now.Add(time.Minute)
		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
		successCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
		successCtx.Set("channel_id", channel.Id)
		MarkRequestPolicySuccess(successCtx, nil)
		now = now.Add(time.Minute)
		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
		now = now.Add(time.Minute)
		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
		now = now.Add(time.Minute)
		assert.True(t, ProcessChannelError(ctx, channelError, failure, nil))
		require.Eventually(t, func() bool {
			loaded, err := model.GetChannelById(channel.Id, true)
			return err == nil && loaded.Status == common.ChannelStatusAutoDisabled
		}, 2*time.Second, 10*time.Millisecond)
	})

	t.Run("non-matching error neither counts nor clears", func(t *testing.T) {
		setupAutoDisableFailureWindowTest(t)
		setAutoDisableFailureWindowForTest(t, 10, 3)
		now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
		useAutoDisableFailureWindowClock(t, &now)
		channel := insertAutoDisableFailureWindowChannel(t, false)
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		channelError := types.ChannelError{ChannelId: channel.Id, ChannelName: channel.Name, AutoBan: true, UsingKey: channel.Key}
		failure := autoDisableFailureWindowError(http.StatusUnauthorized)
		nonMatching := types.NewOpenAIError(errors.New("invalid request"), types.ErrorCodeInvalidRequest, http.StatusBadRequest)
		require.False(t, ShouldDisableChannel(nonMatching))

		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
		now = now.Add(time.Minute)
		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
		now = now.Add(time.Minute)
		assert.False(t, ProcessChannelError(ctx, channelError, nonMatching, nil))
		now = now.Add(time.Minute)
		assert.True(t, ProcessChannelError(ctx, channelError, failure, nil))
		require.Eventually(t, func() bool {
			loaded, err := model.GetChannelById(channel.Id, true)
			return err == nil && loaded.Status == common.ChannelStatusAutoDisabled
		}, 2*time.Second, 10*time.Millisecond)
	})
}

func TestAutoDisableFailureWindowIsolatesMultiKeys(t *testing.T) {
	setupAutoDisableFailureWindowTest(t)
	setAutoDisableFailureWindowForTest(t, 10, 3)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	useAutoDisableFailureWindowClock(t, &now)
	channel := insertAutoDisableFailureWindowChannel(t, true)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	failure := autoDisableFailureWindowError(http.StatusUnauthorized)
	keyError := func(key string) types.ChannelError {
		return types.ChannelError{ChannelId: channel.Id, ChannelName: channel.Name, AutoBan: true, IsMultiKey: true, UsingKey: key}
	}

	for range 2 {
		assert.False(t, ProcessChannelError(ctx, keyError("key-a"), failure, nil))
	}
	assert.True(t, ProcessChannelError(ctx, keyError("key-a"), failure, nil))
	require.Eventually(t, func() bool {
		loaded, err := model.GetChannelById(channel.Id, true)
		return err == nil && loaded.Status == common.ChannelStatusEnabled && loaded.ChannelInfo.MultiKeyStatusList[0] == common.ChannelStatusAutoDisabled
	}, 2*time.Second, 10*time.Millisecond)

	for range 2 {
		assert.False(t, ProcessChannelError(ctx, keyError("key-b"), failure, nil), "failures on another key must not reuse key-a's count")
	}
	assert.True(t, ProcessChannelError(ctx, keyError("key-b"), failure, nil))
	require.Eventually(t, func() bool {
		loaded, err := model.GetChannelById(channel.Id, true)
		return err == nil && loaded.Status == common.ChannelStatusAutoDisabled
	}, 2*time.Second, 10*time.Millisecond)
}

func TestAutoDisableFailureWindowDefaultImmediate(t *testing.T) {
	setupAutoDisableFailureWindowTest(t)
	setAutoDisableFailureWindowForTest(t, 10, 1)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	useAutoDisableFailureWindowClock(t, &now)
	channel := insertAutoDisableFailureWindowChannel(t, false)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	channelError := types.ChannelError{ChannelId: channel.Id, ChannelName: channel.Name, AutoBan: true, UsingKey: channel.Key}
	assert.True(t, ProcessChannelError(ctx, channelError, autoDisableFailureWindowError(http.StatusUnauthorized), nil))
	require.Eventually(t, func() bool {
		loaded, err := model.GetChannelById(channel.Id, true)
		return err == nil && loaded.Status == common.ChannelStatusAutoDisabled
	}, 2*time.Second, 10*time.Millisecond)
}

func TestAutoDisableFailureWindowConcurrentRecordDisablesOnce(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	store := newChannelFailureWindowStore(func() time.Time { return now })
	key := channelFailureKey{channelID: 42}
	assert.False(t, store.record(key, 10*time.Minute, 3))
	assert.False(t, store.record(key, 10*time.Minute, 3))
	results := make(chan bool, 32)
	var workers sync.WaitGroup
	for range 32 {
		workers.Go(func() {
			results <- store.record(key, 10*time.Minute, 3)
		})
	}
	workers.Wait()
	close(results)
	triggered := 0
	for result := range results {
		if result {
			triggered++
		}
	}
	assert.Equal(t, 1, triggered, "a pending disable suppresses the rest of a concurrent burst")
}

func TestAutoDisableFailureWindowPolicyEventsWaitForThreshold(t *testing.T) {
	setupAutoDisableFailureWindowTest(t)
	setAutoDisableFailureWindowForTest(t, 10, 3)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	useAutoDisableFailureWindowClock(t, &now)
	channel := insertAutoDisableFailureWindowChannel(t, false)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("auto_ban", true)
	ctx.Set("channel_id", channel.Id)
	channelError := types.ChannelError{ChannelId: channel.Id, ChannelName: channel.Name, AutoBan: true, UsingKey: channel.Key}
	failure := autoDisableFailureWindowError(http.StatusUnauthorized)
	health := func() string {
		events := RequestPolicy(ctx).Events()
		return events[len(events)-1].Health
	}

	for range 2 {
		RecordPolicyFailure(ctx, channel.Id, failure, DecideRelayRetry(ctx, failure, 0))
		assert.Equal(t, "unchanged", health())
		assert.False(t, ProcessChannelError(ctx, channelError, failure, nil))
	}
	RecordPolicyFailure(ctx, channel.Id, failure, DecideRelayRetry(ctx, failure, 0))
	assert.Equal(t, "channel_disable_requested", health())
	assert.True(t, ProcessChannelError(ctx, channelError, failure, nil))
	require.Eventually(t, func() bool {
		loaded, err := model.GetChannelById(channel.Id, true)
		return err == nil && loaded.Status == common.ChannelStatusAutoDisabled
	}, 2*time.Second, 10*time.Millisecond)
}
