//go:build linux && cgo

package gpu

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
)

type nvmlSource struct {
	dev    nvml.Device
	name   string
	fans   int
	broken atomic.Bool
}

var (
	initMu sync.Mutex
	inited bool
	// needReinit is set when a source goes broken (driver reloaded / GPU reset):
	// the next OpenNVML must Shutdown+Init to get a fresh NVML session.
	needReinit atomic.Bool
)

func ensureInit() error {
	initMu.Lock()
	defer initMu.Unlock()
	if inited && !needReinit.Swap(false) {
		return nil
	}
	if inited {
		_ = nvml.Shutdown()
		inited = false
	}
	if r := nvml.Init(); r != nvml.SUCCESS {
		return fmt.Errorf("nvml init: %s", nvml.ErrorString(r))
	}
	inited = true
	return nil
}

// OpenNVML opens GPU index via NVML.
func OpenNVML(index int) (Source, error) {
	if err := ensureInit(); err != nil {
		return nil, err
	}
	dev, ret := nvml.DeviceGetHandleByIndex(index)
	if ret != nvml.SUCCESS {
		return nil, fmt.Errorf("nvml device %d: %s", index, nvml.ErrorString(ret))
	}
	s := &nvmlSource{dev: dev}
	if n, ret := dev.GetName(); ret == nvml.SUCCESS {
		s.name = n
	}
	if n, ret := dev.GetNumFans(); ret == nvml.SUCCESS {
		s.fans = n
	}
	return s, nil
}

func (s *nvmlSource) Name() string  { return s.name }
func (s *nvmlSource) FanCount() int { return s.fans }

// Broken reports that every NVML call failed on the last Read (driver gone).
func (s *nvmlSource) Broken() bool { return s.broken.Load() }

func (s *nvmlSource) Read() Reading {
	var r Reading
	ok := false
	if t, ret := s.dev.GetTemperature(nvml.TEMPERATURE_GPU); ret == nvml.SUCCESS {
		v := int(t)
		r.TempC = &v
		ok = true
	}
	if mw, ret := s.dev.GetPowerUsage(); ret == nvml.SUCCESS {
		v := int((mw + 500) / 1000)
		r.PowerW = &v
		ok = true
	}
	if s.fans > 0 {
		fans := make([]int, 0, s.fans)
		for i := 0; i < s.fans; i++ {
			p, ret := s.dev.GetFanSpeed_v2(i)
			if ret != nvml.SUCCESS {
				fans = nil
				break
			}
			fans = append(fans, int(p))
		}
		if fans != nil {
			r.FanPct = fans
			ok = true
		}
	}
	s.broken.Store(!ok)
	if !ok {
		needReinit.Store(true)
	}
	return r
}
