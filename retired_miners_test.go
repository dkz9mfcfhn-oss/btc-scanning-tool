package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"minerwatch/internal/miner"
)

func TestRetiredMinersPersistReturnAndExpire(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	const removed, reachable, outside = "192.168.1.2", "192.168.1.3", "192.168.2.2"
	a.config.Ranges = "192.168.1.2-3"
	a.devices[removed] = &Device{IP: removed, Note: "A3", ManualPowerW: num(3200), Label: "机位 A3"}
	a.devices[reachable] = &Device{IP: reachable}
	a.devices[outside] = &Device{IP: outside}
	a.discover = func(_ context.Context, ip string) bool { return ip == reachable }
	a.probe = func(context.Context, string, miner.Credentials) (miner.Reading, error) {
		return miner.Reading{}, errors.New("no miner response")
	}
	if err := a.startJob("scan"); err != nil {
		t.Fatal(err)
	}
	a.jobs.Wait()
	rows, days := a.retiredMinerList()
	if days != 7 || len(rows) != 1 || rows[0].Device.IP != removed || a.devices[removed] != nil ||
		a.devices[reachable] == nil || a.devices[outside] == nil {
		t.Fatalf("incorrect inventory: archived=%v, active=%v", rows, a.devices)
	}
	a.db.Close()
	a, err = newApp(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if a.retired[removed].Device == nil || a.retired[removed].Device.Note != "A3" || a.devices[removed] != nil {
		t.Fatal("archived inventory did not survive restart")
	}
	a.config.Ranges = removed
	a.discover = func(context.Context, string) bool { return true }
	a.probe = func(context.Context, string, miner.Credentials) (miner.Reading, error) {
		return miner.Reading{Model: "S19", RealtimeTH: num(95)}, nil
	}
	if err := a.startJob("scan"); err != nil {
		t.Fatal(err)
	}
	a.jobs.Wait()
	d := a.devices[removed]
	if d == nil || d.Note != "A3" || d.ManualPowerW == nil || *d.ManualPowerW != 3200 ||
		d.Model != "S19" || d.Latest == nil || !d.Latest.Online || len(a.retired) != 0 {
		t.Fatalf("restoration lost miner metadata: %+v", d)
	}

	now := time.Now().UTC()
	a.retired["192.168.1.10"] = retiredMiner{Device: &Device{IP: "192.168.1.10"}, At: now.Add(-48 * time.Hour)}
	a.retired["192.168.1.11"] = retiredMiner{Device: &Device{IP: "192.168.1.11"}, At: now.Add(-12 * time.Hour)}
	if err := a.setRetiredMinerDays("1"); err != nil {
		t.Fatal(err)
	}
	if _, found := a.retired["192.168.1.10"]; found || len(a.retired) != 1 {
		t.Fatal("setting the retention should remove only expired records")
	}
	if err := a.sweepRetiredMiners(now.Add(12 * time.Hour)); err != nil || len(a.retired) != 0 {
		t.Fatal("entry was not removed when it reached its retention deadline", err)
	}
}

func TestCancelledScanKeepsActiveInventory(t *testing.T) {
	a, err := newApp(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	a.config.Ranges = "192.168.1.2-3"
	a.config.Concurrency = 1
	a.devices["192.168.1.2"] = &Device{IP: "192.168.1.2"}
	a.devices["192.168.1.3"] = &Device{IP: "192.168.1.3"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.discover = func(context.Context, string) bool { return false }
	a.probe = func(_ context.Context, ip string, _ miner.Credentials) (miner.Reading, error) {
		if ip == "192.168.1.3" {
			cancel()
		}
		return miner.Reading{}, errors.New("no response")
	}
	a.ctx = ctx
	if err := a.startJob("scan"); err != nil {
		t.Fatal(err)
	}
	a.jobs.Wait()
	if len(a.devices) != 2 || len(a.retired) != 0 || a.job.Error != "任务已停止" {
		t.Fatalf("cancelled scan altered inventory: %+v", a.job)
	}
}
