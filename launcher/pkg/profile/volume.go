package profile

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"sync"
)

type VolumePreference struct {
	Volume     float64 `json:"volume"`
	LastVolume float64 `json:"lastVolume"`
}

type volumeRecord struct {
	Version    int      `json:"version"`
	Volume     *float64 `json:"volume"`
	LastVolume *float64 `json:"lastVolume,omitempty"`
}

type VolumeStore struct {
	mu    sync.Mutex
	path  string
	value *VolumePreference
}

var ErrVolume = errors.New("音量必须是 0 到 1 之间的有限数字")

func validVolume(v float64) bool { return v >= 0 && v <= 1 }

func DecodeVolume(data []byte) (VolumePreference, error) {
	var record volumeRecord
	if json.Unmarshal(data, &record) != nil || record.Version != 1 {
		return VolumePreference{}, errors.New("本机音量记忆格式不正确")
	}
	return normalizeVolume(record.Volume, record.LastVolume, 0.5)
}

func normalizeVolume(volume, last *float64, previous float64) (VolumePreference, error) {
	if volume == nil || !validVolume(*volume) || (last != nil && (!validVolume(*last) || *last == 0)) {
		return VolumePreference{}, ErrVolume
	}
	value := VolumePreference{Volume: math.Round(*volume*1000) / 1000, LastVolume: previous}
	if value.Volume > 0 {
		value.LastVolume = value.Volume
	} else if last != nil {
		value.LastVolume = max(0.001, math.Round(*last*1000)/1000)
	}
	return value, nil
}

func OpenVolumeStore(path string) (*VolumeStore, error) {
	store := &VolumeStore{path: path}
	if path == "" {
		return store, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return store, nil
	}
	if err != nil {
		return store, errors.New("无法读取本机音量记忆")
	}
	value, err := DecodeVolume(data)
	if err == nil {
		store.value = &value
	}
	return store, err
}

func (s *VolumeStore) Get() *VolumePreference {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.value == nil {
		return nil
	}
	value := *s.value
	return &value
}

func (s *VolumeStore) Set(volume, last *float64, onlyIfEmpty bool) (VolumePreference, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := 0.5
	if s.value != nil {
		previous = s.value.LastVolume
	}
	value, err := normalizeVolume(volume, last, previous)
	if err != nil {
		return VolumePreference{}, err
	}
	if s.value != nil && (onlyIfEmpty || value == *s.value) {
		return *s.value, nil
	}
	if s.path != "" {
		data, err := json.Marshal(volumeRecord{Version: 1, Volume: &value.Volume, LastVolume: &value.LastVolume})
		if err != nil {
			return VolumePreference{}, err
		}
		if err := Replace(s.path, data); err != nil {
			return VolumePreference{}, err
		}
	}
	s.value = &value
	return value, nil
}

// ImportRecord keeps the open gateways in sync with the vault transaction.
func (s *VolumeStore) ImportRecord(data []byte, commit func() error) error {
	value, err := DecodeVolume(data)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := commit(); err != nil {
		return err
	}
	s.value = &value
	return nil
}
