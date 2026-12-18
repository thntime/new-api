package operation_setting

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

type ChannelTestSchedule struct {
	Mode            string `json:"mode"`
	IntervalMinutes int    `json:"interval_minutes"`
}

type MonitorSetting struct {
	AutoTestChannelEnabled bool                  `json:"auto_test_channel_enabled"`
	AutoTestChannelMinutes float64               `json:"auto_test_channel_minutes"`
	ChannelTestMode        string                `json:"channel_test_mode"`
	ChannelTestConcurrency int                   `json:"channel_test_concurrency"`
	ChannelTestSchedules   []ChannelTestSchedule `json:"channel_test_schedules"`
}

const (
	ChannelTestModeScheduledAll    = "scheduled_all"
	ChannelTestModeAutoBanOnly     = "auto_ban_only"
	ChannelTestModePassiveRecovery = "passive_recovery"

	ChannelTestConcurrencyOptionKey = "monitor_setting.channel_test_concurrency"
	ChannelTestSchedulesOptionKey   = "monitor_setting.channel_test_schedules"
	DefaultChannelTestConcurrency   = 1
	MaxChannelTestConcurrency       = 32
	MinChannelTestIntervalMinutes   = 1
	MaxChannelTestIntervalMinutes   = 10080
)

// 默认配置
var monitorSetting = MonitorSetting{
	AutoTestChannelEnabled: false,
	AutoTestChannelMinutes: 10,
	ChannelTestMode:        ChannelTestModeScheduledAll,
	ChannelTestConcurrency: DefaultChannelTestConcurrency,
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("monitor_setting", &monitorSetting)
}

func GetMonitorSetting() *MonitorSetting {
	if os.Getenv("CHANNEL_TEST_FREQUENCY") != "" {
		frequency, err := strconv.Atoi(os.Getenv("CHANNEL_TEST_FREQUENCY"))
		if err == nil && frequency > 0 {
			monitorSetting.AutoTestChannelEnabled = true
			monitorSetting.AutoTestChannelMinutes = float64(frequency)
			monitorSetting.ChannelTestMode = ChannelTestModeScheduledAll
			monitorSetting.ChannelTestSchedules = []ChannelTestSchedule{{
				Mode:            ChannelTestModeScheduledAll,
				IntervalMinutes: min(frequency, MaxChannelTestIntervalMinutes),
			}}
		}
	}
	if enabled, ok := os.LookupEnv("CHANNEL_TEST_ENABLED"); ok {
		parsed, err := strconv.ParseBool(enabled)
		if err == nil {
			monitorSetting.AutoTestChannelEnabled = parsed
		}
	}
	monitorSetting.ChannelTestMode = NormalizeChannelTestMode(monitorSetting.ChannelTestMode)
	monitorSetting.ChannelTestConcurrency = NormalizeChannelTestConcurrency(monitorSetting.ChannelTestConcurrency)
	return &monitorSetting
}

func NormalizeChannelTestMode(mode string) string {
	switch mode {
	case ChannelTestModeAutoBanOnly, ChannelTestModePassiveRecovery:
		return mode
	default:
		return ChannelTestModeScheduledAll
	}
}

// EffectiveChannelTestSchedules returns the configured plans, or derives one
// plan from the legacy single-mode settings when upgrading an old configuration.
func (m *MonitorSetting) EffectiveChannelTestSchedules() []ChannelTestSchedule {
	if len(m.ChannelTestSchedules) > 0 {
		return m.ChannelTestSchedules
	}
	if !m.AutoTestChannelEnabled {
		return nil
	}
	return []ChannelTestSchedule{LegacyChannelTestSchedule(m.ChannelTestMode, m.AutoTestChannelMinutes)}
}

func LegacyChannelTestSchedule(mode string, minutes float64) ChannelTestSchedule {
	interval := int(minutes)
	if minutes <= 0 {
		interval = 10
	} else if interval < MinChannelTestIntervalMinutes {
		interval = MinChannelTestIntervalMinutes
	} else if interval > MaxChannelTestIntervalMinutes {
		interval = MaxChannelTestIntervalMinutes
	}
	return ChannelTestSchedule{
		Mode:            NormalizeChannelTestMode(mode),
		IntervalMinutes: interval,
	}
}

func IsValidChannelTestMode(mode string) bool {
	switch mode {
	case ChannelTestModeScheduledAll, ChannelTestModeAutoBanOnly, ChannelTestModePassiveRecovery:
		return true
	default:
		return false
	}
}

func ValidateChannelTestSchedules(schedules []ChannelTestSchedule) error {
	seen := make(map[string]struct{}, len(schedules))
	for _, schedule := range schedules {
		if !IsValidChannelTestMode(schedule.Mode) {
			return fmt.Errorf("invalid channel test mode %q", schedule.Mode)
		}
		if _, ok := seen[schedule.Mode]; ok {
			return fmt.Errorf("duplicate channel test mode %q", schedule.Mode)
		}
		seen[schedule.Mode] = struct{}{}
		if schedule.IntervalMinutes < MinChannelTestIntervalMinutes || schedule.IntervalMinutes > MaxChannelTestIntervalMinutes {
			return fmt.Errorf("channel test interval for %s must be between %d and %d minutes", schedule.Mode, MinChannelTestIntervalMinutes, MaxChannelTestIntervalMinutes)
		}
	}
	return nil
}

func ParseChannelTestSchedules(value string) ([]ChannelTestSchedule, error) {
	if strings.TrimSpace(value) == "" {
		return nil, fmt.Errorf("channel test schedules must be a JSON array")
	}
	var schedules []ChannelTestSchedule
	if err := common.UnmarshalJsonStr(value, &schedules); err != nil {
		return nil, fmt.Errorf("invalid channel test schedules: %w", err)
	}
	if schedules == nil {
		return nil, fmt.Errorf("channel test schedules must be a JSON array")
	}
	if err := ValidateChannelTestSchedules(schedules); err != nil {
		return nil, err
	}
	return schedules, nil
}

func NormalizeChannelTestConcurrency(concurrency int) int {
	if concurrency < 1 {
		return DefaultChannelTestConcurrency
	}
	if concurrency > MaxChannelTestConcurrency {
		return MaxChannelTestConcurrency
	}
	return concurrency
}

func ValidateChannelTestConcurrency(value string) error {
	concurrency, err := strconv.Atoi(value)
	if err != nil || concurrency < 1 || concurrency > MaxChannelTestConcurrency {
		return fmt.Errorf("channel test concurrency must be between 1 and %d", MaxChannelTestConcurrency)
	}
	return nil
}
