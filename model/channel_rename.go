package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

var (
	ErrChannelIDInvalid           = errors.New("invalid channel id")
	ErrChannelIDConflict          = errors.New("channel id is already in use")
	ErrChannelIDRenameUnsupported = errors.New("channel id change requires the log database to be the main SQL database")
)

const (
	channelAffinityFallbackIDsOptionKey       = "channel_affinity_setting.fallback_channel_ids"
	chatCompletionsToResponsesPolicyOptionKey = "global.chat_completions_to_responses_policy"
)

// ValidateChannelIDRename 在普通渠道编辑写入前只读校验改 ID 的前提条件。
func ValidateChannelIDRename(oldID int, newID int) error {
	if oldID <= 0 || newID <= 0 || oldID == newID {
		return fmt.Errorf("%w: %d -> %d", ErrChannelIDInvalid, oldID, newID)
	}
	if LOG_DB != DB || common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return ErrChannelIDRenameUnsupported
	}
	var count int64
	if err := DB.Model(&Channel{}).Where("id = ?", newID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("%w: %d", ErrChannelIDConflict, newID)
	}
	return nil
}

// RenameChannelID 在一个主库事务中把渠道及其全部结构化引用从 oldID 改到
// newID。冲突只以 channels 表为准：其它表中指向 newID 的旧引用属于已删渠道，
// 先清掉再迁移。
func RenameChannelID(oldID int, newID int) error {
	if err := ValidateChannelIDRename(oldID, newID); err != nil {
		return err
	}
	optionsChanged := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		var channel Channel
		if err := lockForUpdate(tx).Where("id = ?", oldID).First(&channel).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Channel{}).Where("id = ?", newID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("%w: %d", ErrChannelIDConflict, newID)
		}
		if err := deleteChannelIDReferences(tx, newID); err != nil {
			return err
		}
		if err := moveChannelIDReferences(tx, oldID, newID); err != nil {
			return err
		}
		var err error
		optionsChanged, err = renameChannelIDsInOptions(tx, oldID, newID)
		if err != nil {
			return err
		}
		if err := rewriteChannelIDsInLogsOther(tx, oldID, newID); err != nil {
			return err
		}
		if err := tx.Model(&Channel{}).Where("id = ?", oldID).UpdateColumn("id", newID).Error; err != nil {
			return err
		}
		channel.Id = newID
		if err := channel.UpdateAbilities(tx); err != nil {
			return err
		}
		return syncChannelIDSequence(tx)
	})
	if err != nil {
		return err
	}
	if optionsChanged {
		if err := LoadOptionsFromDatabase(); err != nil {
			common.SysError(common.LogText("failed to reload options after channel id change: %s", err.Error()))
		}
		BumpSyncTopic(SyncTopicOptions)
	}
	BumpSyncTopic(SyncTopicChannels)
	return nil
}

func deleteChannelIDReferences(tx *gorm.DB, channelID int) error {
	for _, value := range []any{&Ability{}, &Log{}, &QuotaData{}, &Task{}, &Midjourney{}} {
		if err := tx.Where("channel_id = ?", channelID).Delete(value).Error; err != nil {
			return err
		}
	}
	// billing_channel_id 指向替别的渠道付款的渠道；只清掉目标 ID 的旧值，
	// 保留其它渠道自己的任务。
	return tx.Model(&Midjourney{}).Where("billing_channel_id = ?", channelID).
		UpdateColumn("billing_channel_id", 0).Error
}

func moveChannelIDReferences(tx *gorm.DB, oldID int, newID int) error {
	if err := tx.Model(&Ability{}).Where("channel_id = ?", oldID).UpdateColumn("channel_id", newID).Error; err != nil {
		return err
	}
	if err := tx.Model(&Log{}).Where("channel_id = ?", oldID).UpdateColumn("channel_id", newID).Error; err != nil {
		return err
	}
	if err := tx.Model(&QuotaData{}).Where("channel_id = ?", oldID).UpdateColumn("channel_id", newID).Error; err != nil {
		return err
	}
	if err := tx.Model(&Task{}).Where("channel_id = ?", oldID).UpdateColumn("channel_id", newID).Error; err != nil {
		return err
	}
	if err := tx.Model(&Midjourney{}).Where("channel_id = ?", oldID).UpdateColumn("channel_id", newID).Error; err != nil {
		return err
	}
	return tx.Model(&Midjourney{}).Where("billing_channel_id = ?", oldID).
		UpdateColumn("billing_channel_id", newID).Error
}

func renameChannelIDsInOptions(tx *gorm.DB, oldID int, newID int) (bool, error) {
	var options []Option
	if err := tx.Find(&options).Error; err != nil {
		return false, err
	}
	changed := false
	for i := range options {
		option := &options[i]
		var (
			next   string
			update bool
			err    error
		)
		switch option.Key {
		case channelAffinityFallbackIDsOptionKey:
			next, update, err = rewriteChannelIDsInListOption(option.Value, oldID, newID)
		case chatCompletionsToResponsesPolicyOptionKey:
			next, update, err = rewriteChannelIDsInResponsesPolicyOption(option.Value, oldID, newID)
		}
		if err != nil {
			return false, err
		}
		if !update {
			continue
		}
		option.Value = next
		if err := tx.Save(option).Error; err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

func rewriteChannelIDsInListOption(value string, oldID int, newID int) (string, bool, error) {
	var ids []int
	if err := common.UnmarshalJsonStr(value, &ids); err != nil {
		return value, false, err
	}
	next, changed := rewriteChannelIDSlice(ids, oldID, newID)
	if !changed {
		return value, false, nil
	}
	encoded, err := common.Marshal(next)
	if err != nil {
		return value, false, err
	}
	return string(encoded), true, nil
}

func rewriteChannelIDsInResponsesPolicyOption(value string, oldID int, newID int) (string, bool, error) {
	var fields map[string]json.RawMessage
	if err := common.UnmarshalJsonStr(value, &fields); err != nil {
		return value, false, err
	}
	rawIDs, ok := fields["channel_ids"]
	if !ok {
		return value, false, nil
	}
	var ids []int
	if err := common.Unmarshal(rawIDs, &ids); err != nil {
		return value, false, err
	}
	next, changed := rewriteChannelIDSlice(ids, oldID, newID)
	if !changed {
		return value, false, nil
	}
	encodedIDs, err := common.Marshal(next)
	if err != nil {
		return value, false, err
	}
	fields["channel_ids"] = encodedIDs
	encoded, err := common.Marshal(fields)
	if err != nil {
		return value, false, err
	}
	return string(encoded), true, nil
}

func rewriteChannelIDSlice(ids []int, oldID int, newID int) ([]int, bool) {
	next := make([]int, 0, len(ids))
	seen := make(map[int]struct{}, len(ids))
	changed := false
	for _, id := range ids {
		if id == newID {
			changed = true
			continue
		}
		if id == oldID {
			id = newID
			changed = true
		}
		if _, ok := seen[id]; ok {
			changed = true
			continue
		}
		seen[id] = struct{}{}
		next = append(next, id)
	}
	return next, changed
}

func rewriteChannelIDsInLogsOther(tx *gorm.DB, oldID int, newID int) error {
	rows, err := tx.Model(&Log{}).Select("id", "other").
		Where("other <> '' AND (other LIKE ? OR other LIKE ?)",
			"%"+strconv.Itoa(oldID)+"%", "%"+strconv.Itoa(newID)+"%").
		Rows()
	if err != nil {
		return err
	}
	type update struct {
		id    int
		other string
	}
	var updates []update
	for rows.Next() {
		var id int
		var other string
		if err := rows.Scan(&id, &other); err != nil {
			rows.Close()
			return err
		}
		next, changed, err := rewriteLogOtherChannelIDs(other, oldID, newID)
		if err != nil {
			rows.Close()
			return err
		}
		if changed {
			updates = append(updates, update{id: id, other: next})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range updates {
		if err := tx.Model(&Log{}).Where("id = ?", item.id).UpdateColumn("other", item.other).Error; err != nil {
			return err
		}
	}
	return nil
}

func rewriteLogOtherChannelIDs(raw string, oldID int, newID int) (string, bool, error) {
	if strings.TrimSpace(raw) == "" {
		return raw, false, nil
	}
	var top map[string]json.RawMessage
	if err := common.UnmarshalJsonStr(raw, &top); err != nil {
		return raw, false, nil
	}
	changed := false
	if rawTopID, ok := top["channel_id"]; ok {
		if id, ok := channelIDFromRawJSON(rawTopID); ok {
			switch id {
			case newID:
				delete(top, "channel_id")
				changed = true
			case oldID:
				encoded, err := common.Marshal(newID)
				if err != nil {
					return raw, false, err
				}
				top["channel_id"] = encoded
				changed = true
			}
		}
	}
	rawAdmin, ok := top["admin_info"]
	if !ok {
		if !changed {
			return raw, false, nil
		}
		encoded, err := common.Marshal(top)
		if err != nil {
			return raw, false, err
		}
		return string(encoded), true, nil
	}
	var admin map[string]json.RawMessage
	if err := common.Unmarshal(rawAdmin, &admin); err != nil {
		if !changed {
			return raw, false, nil
		}
		encoded, err := common.Marshal(top)
		if err != nil {
			return raw, false, err
		}
		return string(encoded), true, nil
	}

	if rawIDs, ok := admin["use_channel"]; ok {
		var ids []string
		if err := common.Unmarshal(rawIDs, &ids); err == nil {
			next := make([]string, 0, len(ids))
			seen := make(map[string]struct{}, len(ids))
			localChanged := false
			for _, value := range ids {
				id, err := strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					next = append(next, value)
					continue
				}
				if id == newID {
					localChanged = true
					continue
				}
				if id == oldID {
					id = newID
					localChanged = true
				}
				encoded := strconv.Itoa(id)
				if _, ok := seen[encoded]; ok {
					localChanged = true
					continue
				}
				seen[encoded] = struct{}{}
				next = append(next, encoded)
			}
			if localChanged {
				encoded, err := common.Marshal(next)
				if err != nil {
					return raw, false, err
				}
				admin["use_channel"] = encoded
				changed = true
			}
		}
	}

	if rawPolicy, ok := admin["request_policy"]; ok {
		var events []json.RawMessage
		if err := common.Unmarshal(rawPolicy, &events); err == nil {
			localChanged := false
			for i := range events {
				var fields map[string]json.RawMessage
				if err := common.Unmarshal(events[i], &fields); err != nil {
					continue
				}
				channelID, ok := channelIDFromRawJSON(fields["channel_id"])
				if !ok {
					continue
				}
				eventChanged := false
				switch channelID {
				case newID:
					delete(fields, "channel_id")
					eventChanged = true
				case oldID:
					encoded, err := common.Marshal(newID)
					if err != nil {
						return raw, false, err
					}
					fields["channel_id"] = encoded
					eventChanged = true
				}
				if !eventChanged {
					continue
				}
				encoded, err := common.Marshal(fields)
				if err != nil {
					return raw, false, err
				}
				events[i] = encoded
				localChanged = true
			}
			if localChanged {
				encoded, err := common.Marshal(events)
				if err != nil {
					return raw, false, err
				}
				admin["request_policy"] = encoded
				changed = true
			}
		}
	}

	if rawAffinity, ok := admin["channel_affinity"]; ok {
		var fields map[string]json.RawMessage
		if err := common.Unmarshal(rawAffinity, &fields); err == nil {
			channelID, ok := channelIDFromRawJSON(fields["channel_id"])
			if ok {
				affinityChanged := false
				switch channelID {
				case newID:
					delete(fields, "channel_id")
					affinityChanged = true
				case oldID:
					encoded, err := common.Marshal(newID)
					if err != nil {
						return raw, false, err
					}
					fields["channel_id"] = encoded
					affinityChanged = true
				}
				if affinityChanged {
					encoded, err := common.Marshal(fields)
					if err != nil {
						return raw, false, err
					}
					admin["channel_affinity"] = encoded
					changed = true
				}
			}
		}
	}

	if !changed {
		return raw, false, nil
	}
	encodedAdmin, err := common.Marshal(admin)
	if err != nil {
		return raw, false, err
	}
	top["admin_info"] = encodedAdmin
	encoded, err := common.Marshal(top)
	if err != nil {
		return raw, false, err
	}
	return string(encoded), true, nil
}

func channelIDFromRawJSON(raw json.RawMessage) (int, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var id int
	if err := common.Unmarshal(raw, &id); err == nil {
		return id, true
	}
	var value string
	if err := common.Unmarshal(raw, &value); err != nil {
		return 0, false
	}
	id, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, false
	}
	return id, true
}

func syncChannelIDSequence(tx *gorm.DB) error {
	if !common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		return nil
	}
	table := tx.NamingStrategy.TableName("Channel")
	statement := fmt.Sprintf(
		"SELECT setval(pg_get_serial_sequence('%s', 'id'), (SELECT COALESCE(MAX(id), 0) FROM %s), true)",
		table, table,
	)
	return tx.Exec(statement).Error
}
