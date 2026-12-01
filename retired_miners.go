package main

import (
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultRetiredMinerDays = 7

type retiredMiner struct {
	Device *Device   `json:"device"`
	At     time.Time `json:"retiredAt"`
}

func (c Config) retiredMinerDays() int {
	if c.RetiredMinerDays == 0 {
		return defaultRetiredMinerDays
	}
	return c.RetiredMinerDays
}

// The scan result is committed with the active device settings, so an IP
// cannot appear in both lists after a restart.
func (a *App) finishScanInventoryLocked(missing map[string]bool, restored map[string]*Device, now time.Time) error {
	if a.retired == nil {
		a.retired = make(map[string]retiredMiner)
	}
	var archived, reactivated []retiredMiner
	for ip := range missing {
		if d := a.devices[ip]; d != nil {
			entry := retiredMiner{Device: d, At: now.UTC()}
			a.retired[ip] = entry
			delete(a.devices, ip)
			archived = append(archived, entry)
		}
	}
	for ip, d := range restored {
		if entry, ok := a.retired[ip]; ok {
			reactivated = append(reactivated, entry)
			delete(a.retired, ip)
		}
		a.devices[ip] = d
	}
	if err := a.saveLocked(); err != nil {
		for _, entry := range archived {
			ip := entry.Device.IP
			a.devices[ip] = entry.Device
			delete(a.retired, ip)
		}
		for ip := range restored {
			delete(a.devices, ip)
		}
		for _, entry := range reactivated {
			a.retired[entry.Device.IP] = entry
		}
		return err
	}
	return nil
}

func (a *App) sweepRetiredMiners(now time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.saveRetiredRetentionLocked(now, a.config.RetiredMinerDays)
}

func (a *App) setRetiredMinerDays(raw string) error {
	days, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || days < 1 || days > 365 {
		return errors.New("请输入 1–365 天的下机记录保留期限")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.saveRetiredRetentionLocked(time.Now(), days)
}

func (a *App) saveRetiredRetentionLocked(now time.Time, days int) error {
	oldDays, oldOrder := a.config.RetiredMinerDays, a.config.ManualOrder
	a.config.RetiredMinerDays = days
	cutoff := now.Add(-time.Duration(a.config.retiredMinerDays()) * 24 * time.Hour)
	expired := make(map[string]retiredMiner)
	for ip, entry := range a.retired {
		if !entry.At.After(cutoff) {
			expired[ip] = entry
			delete(a.retired, ip)
		}
	}
	if len(expired) == 0 && days == oldDays {
		return nil
	}
	if len(expired) > 0 {
		a.config.ManualOrder = slices.DeleteFunc(slices.Clone(oldOrder), func(ip string) bool {
			_, remove := expired[ip]
			return remove
		})
	}
	if err := a.saveLocked(); err != nil {
		a.config.RetiredMinerDays, a.config.ManualOrder = oldDays, oldOrder
		for ip, entry := range expired {
			a.retired[ip] = entry
		}
		return err
	}
	for ip := range expired {
		delete(a.pushStates, ip)
		delete(a.ntfyPushStates, ip)
	}
	return nil
}

func (a *App) retiredMinerList() ([]retiredMiner, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rows := make([]retiredMiner, 0, len(a.retired))
	for _, entry := range a.retired {
		d := *entry.Device
		rows = append(rows, retiredMiner{Device: &d, At: entry.At})
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].At.Equal(rows[j].At) {
			return rows[i].At.After(rows[j].At)
		}
		return ipLess(rows[i].Device.IP, rows[j].Device.IP)
	})
	return rows, a.config.retiredMinerDays()
}
