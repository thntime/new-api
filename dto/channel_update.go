package dto

import "encoding/json"

// ChannelUpdateRequest is the channel edit HTTP contract. It intentionally
// describes the accepted client fields instead of exposing a persistence row.
type ChannelUpdateRequest struct {
	Id                 int                       `json:"id"`
	NewId              *int                      `json:"new_id"`
	Type               int                       `json:"type"`
	Key                string                    `json:"key"`
	OpenAIOrganization *string                   `json:"openai_organization"`
	TestModel          *string                   `json:"test_model"`
	Status             int                       `json:"status"`
	Name               string                    `json:"name"`
	Weight             *uint                     `json:"weight"`
	CreatedTime        int64                     `json:"created_time"`
	TestTime           int64                     `json:"test_time"`
	ResponseTime       int                       `json:"response_time"`
	BaseURL            *string                   `json:"base_url"`
	Other              string                    `json:"other"`
	Balance            float64                   `json:"balance"`
	BalanceUpdatedTime int64                     `json:"balance_updated_time"`
	Models             string                    `json:"models"`
	Group              string                    `json:"group"`
	UsedQuota          int64                     `json:"used_quota"`
	ModelMapping       *string                   `json:"model_mapping"`
	StatusCodeMapping  *string                   `json:"status_code_mapping"`
	Priority           *int64                    `json:"priority"`
	Sort               *int64                    `json:"sort"`
	AutoBan            *int                      `json:"auto_ban"`
	OtherInfo          string                    `json:"other_info"`
	Tag                *string                   `json:"tag"`
	Setting            *string                   `json:"setting"`
	ParamOverride      *string                   `json:"param_override"`
	HeaderOverride     *string                   `json:"header_override"`
	Remark             *string                   `json:"remark"`
	ChannelInfo        *ChannelUpdateRequestInfo `json:"channel_info"`
	OtherSettings      string                    `json:"settings"`
	BalanceDetail      json.RawMessage           `json:"balance_detail"`
	MultiKeyMode       *string                   `json:"multi_key_mode"`
	KeyMode            *string                   `json:"key_mode"`
}

// ChannelUpdateRequestInfo accepts the channel_info object clients already
// send. Only IsFallback can change on an ordinary edit; the service keeps the
// stored values of every other member. The pointer keeps "not sent" distinct
// from an explicit false.
type ChannelUpdateRequestInfo struct {
	IsMultiKey             bool           `json:"is_multi_key"`
	MultiKeySize           int            `json:"multi_key_size"`
	MultiKeyStatusList     map[int]int    `json:"multi_key_status_list"`
	MultiKeyDisabledReason map[int]string `json:"multi_key_disabled_reason,omitempty"`
	MultiKeyDisabledTime   map[int]int64  `json:"multi_key_disabled_time,omitempty"`
	MultiKeyPollingIndex   int            `json:"multi_key_polling_index"`
	MultiKeyMode           string         `json:"multi_key_mode"`
	IsFallback             *bool          `json:"is_fallback"`
}

// ChannelUpdateResponse preserves the established channel edit response shape
// without tying the API to GORM fields.
type ChannelUpdateResponse struct {
	Id                 int                       `json:"id"`
	Type               int                       `json:"type"`
	Key                string                    `json:"key"`
	OpenAIOrganization *string                   `json:"openai_organization"`
	TestModel          *string                   `json:"test_model"`
	Status             int                       `json:"status"`
	Name               string                    `json:"name"`
	Weight             *uint                     `json:"weight"`
	CreatedTime        int64                     `json:"created_time"`
	TestTime           int64                     `json:"test_time"`
	ResponseTime       int                       `json:"response_time"`
	BaseURL            *string                   `json:"base_url"`
	Other              string                    `json:"other"`
	Balance            float64                   `json:"balance"`
	BalanceUpdatedTime int64                     `json:"balance_updated_time"`
	Models             string                    `json:"models"`
	Group              string                    `json:"group"`
	UsedQuota          int64                     `json:"used_quota"`
	ModelMapping       *string                   `json:"model_mapping"`
	StatusCodeMapping  *string                   `json:"status_code_mapping"`
	Priority           *int64                    `json:"priority"`
	Sort               *int64                    `json:"sort"`
	AutoBan            *int                      `json:"auto_ban"`
	OtherInfo          string                    `json:"other_info"`
	Tag                *string                   `json:"tag"`
	Setting            *string                   `json:"setting"`
	ParamOverride      *string                   `json:"param_override"`
	HeaderOverride     *string                   `json:"header_override"`
	Remark             *string                   `json:"remark"`
	ChannelInfo        ChannelUpdateResponseInfo `json:"channel_info"`
	OtherSettings      string                    `json:"settings"`
	BalanceDetail      json.RawMessage           `json:"balance_detail,omitempty"`
	MultiKeyMode       *string                   `json:"multi_key_mode"`
	KeyMode            *string                   `json:"key_mode"`
}

type ChannelUpdateResponseInfo struct {
	IsMultiKey             bool           `json:"is_multi_key"`
	MultiKeySize           int            `json:"multi_key_size"`
	MultiKeyStatusList     map[int]int    `json:"multi_key_status_list"`
	MultiKeyDisabledReason map[int]string `json:"multi_key_disabled_reason,omitempty"`
	MultiKeyDisabledTime   map[int]int64  `json:"multi_key_disabled_time,omitempty"`
	MultiKeyPollingIndex   int            `json:"multi_key_polling_index"`
	MultiKeyMode           string         `json:"multi_key_mode"`
	IsFallback             bool           `json:"is_fallback"`
}
