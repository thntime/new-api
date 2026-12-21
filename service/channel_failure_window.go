package service

import (
	"sync"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
)

type channelFailureKey struct {
	channelID int
	key       string
}

type channelFailureState struct {
	failedAt       []time.Time
	disablePending bool
}

type channelFailureWindowStore struct {
	mu       sync.Mutex
	now      func() time.Time
	failures map[channelFailureKey]*channelFailureState
}

func newChannelFailureWindowStore(now func() time.Time) *channelFailureWindowStore {
	if now == nil {
		now = time.Now
	}
	return &channelFailureWindowStore{
		now:      now,
		failures: make(map[channelFailureKey]*channelFailureState),
	}
}

var channelFailureWindows = newChannelFailureWindowStore(time.Now)

func channelFailureStateKey(channelID int, isMultiKey bool, usingKey string) channelFailureKey {
	if isMultiKey {
		return channelFailureKey{channelID: channelID, key: usingKey}
	}
	return channelFailureKey{channelID: channelID}
}

func (s *channelFailureWindowStore) record(key channelFailureKey, window time.Duration, threshold int) bool {
	now := s.now()
	cutoff := now.Add(-window)

	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.failures[key]
	if state == nil {
		state = &channelFailureState{}
		s.failures[key] = state
	}
	if state.disablePending {
		return false
	}
	if threshold <= 1 {
		state.failedAt = nil
		state.disablePending = true
		return true
	}
	kept := state.failedAt[:0]
	for _, failedAt := range state.failedAt {
		if !failedAt.Before(cutoff) {
			kept = append(kept, failedAt)
		}
	}
	if len(kept)+1 >= threshold {
		state.failedAt = nil
		state.disablePending = true
		return true
	}
	state.failedAt = append(kept, now)
	return false
}

func (s *channelFailureWindowStore) wouldReach(key channelFailureKey, window time.Duration, threshold int) bool {
	now := s.now()
	cutoff := now.Add(-window)

	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.failures[key]
	if state == nil {
		return threshold <= 1
	}
	if state.disablePending {
		return false
	}
	if threshold <= 1 {
		return true
	}
	count := 0
	for _, failedAt := range state.failedAt {
		if !failedAt.Before(cutoff) {
			count++
		}
	}
	return count+1 >= threshold
}

func (s *channelFailureWindowStore) reset(key channelFailureKey) {
	s.mu.Lock()
	if state := s.failures[key]; state != nil {
		state.failedAt = nil
		if !state.disablePending {
			delete(s.failures, key)
		}
	}
	s.mu.Unlock()
}

func (s *channelFailureWindowStore) finishDisable(key channelFailureKey) {
	s.mu.Lock()
	delete(s.failures, key)
	s.mu.Unlock()
}

func recordChannelFailure(channelError types.ChannelError) bool {
	snapshot := model.CurrentRequestPolicy()
	threshold := snapshot.AutoDisableFailureCount
	if threshold <= 0 {
		threshold = 1
	}
	windowMinutes := snapshot.AutoDisableFailureWindowMinutes
	if windowMinutes <= 0 {
		windowMinutes = 10
	}
	return channelFailureWindows.record(
		channelFailureStateKey(channelError.ChannelId, channelError.IsMultiKey, channelError.UsingKey),
		time.Duration(windowMinutes)*time.Minute,
		threshold,
	)
}

func channelFailureWouldReachThreshold(channelID int, isMultiKey bool, usingKey string) bool {
	snapshot := model.CurrentRequestPolicy()
	threshold := snapshot.AutoDisableFailureCount
	if threshold <= 0 {
		threshold = 1
	}
	windowMinutes := snapshot.AutoDisableFailureWindowMinutes
	if windowMinutes <= 0 {
		windowMinutes = 10
	}
	return channelFailureWindows.wouldReach(
		channelFailureStateKey(channelID, isMultiKey, usingKey),
		time.Duration(windowMinutes)*time.Minute,
		threshold,
	)
}

// ResetChannelFailureWindow clears the consecutive failure count for one
// channel, or for one key of a multi-key channel.
func ResetChannelFailureWindow(channelID int, isMultiKey bool, usingKey string) {
	if channelID <= 0 {
		return
	}
	channelFailureWindows.reset(channelFailureStateKey(channelID, isMultiKey, usingKey))
}

func disableChannelAfterFailure(channelError types.ChannelError, reason string) bool {
	changed := DisableChannel(channelError, reason)
	channelFailureWindows.finishDisable(
		channelFailureStateKey(channelError.ChannelId, channelError.IsMultiKey, channelError.UsingKey),
	)
	return changed
}
