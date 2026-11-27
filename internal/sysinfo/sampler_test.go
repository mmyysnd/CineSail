package sysinfo

import (
	"sync"
	"testing"
	"time"
)

func TestSampleMath(t *testing.T) {
	at := time.Unix(1000, 0)
	before := counters{cpuBusy: 100, cpuTotal: 1000, hasCPU: true, memoryUsed: 5, memoryTotal: 10, hasMemory: true, sent: 1000, hasNetwork: true}
	after := counters{cpuBusy: 150, cpuTotal: 1200, hasCPU: true, memoryUsed: 6, memoryTotal: 10, hasMemory: true, sent: 4000, hasNetwork: true}
	sample := sampleOf(at, before, after, 3)
	if sample.At != 1000 || sample.CPU == nil || *sample.CPU != 25 || *sample.MemoryUsed != 6 || *sample.UploadBps != 8000 {
		t.Fatalf("sample %+v", sample)
	}
	// 第一次读数：只有内存。
	if first := sampleOf(at, counters{}, after, 0); first.CPU != nil || first.UploadBps != nil || *first.MemoryUsed != 6 {
		t.Fatalf("first sample %+v", first)
	}
	// 网卡计数器被重置：这一个点没有速率。
	reset := after
	reset.sent = 10
	if sample = sampleOf(at, before, reset, 3); sample.UploadBps != nil || sample.CPU == nil {
		t.Fatalf("after counter reset %+v", sample)
	}
	// 这个系统上读不到的指标不出现。
	if none := sampleOf(at, counters{}, counters{}, 3); none.CPU != nil || none.MemoryUsed != nil || none.UploadBps != nil {
		t.Fatalf("unsupported %+v", none)
	}
}

func TestSamplerRunsOnlyWhileWatched(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(5000, 0)
	reads := 0
	sampler := NewSampler()
	sampler.interval = time.Hour // 测试里自己推进，不靠定时器
	sampler.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	sampler.read = func() counters {
		mu.Lock()
		defer mu.Unlock()
		reads++
		return counters{cpuBusy: uint64(reads * 10), cpuTotal: uint64(reads * 100), hasCPU: true, memoryUsed: 4, memoryTotal: 8, hasMemory: true, sent: uint64(reads * 300), hasNetwork: true}
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}
	defer sampler.Close()

	if sampler.Running() {
		t.Fatal("sampling before anyone looked")
	}
	status := sampler.Status()
	if !sampler.Running() || status.MemoryTotal != 8 || len(status.Samples) != 1 || status.Samples[0].CPU != nil {
		t.Fatalf("first status %+v", status)
	}
	for range 3 {
		advance(3 * time.Second)
		if !sampler.tick() {
			t.Fatal("stopped while watched")
		}
		sampler.Status()
	}
	status = sampler.Status()
	if len(status.Samples) != 4 || *status.Samples[3].CPU != 10 || *status.Samples[3].UploadBps != 800 {
		t.Fatalf("samples %+v", status.Samples)
	}
	// 历史只留最近 60 个点。
	for range 70 {
		advance(3 * time.Second)
		sampler.Status()
		sampler.tick()
	}
	if got := len(sampler.Status().Samples); got != historySize {
		t.Fatalf("history = %d", got)
	}
	// 没人看了：59 秒时还在采，满 60 秒就停，历史清空。
	advance(59 * time.Second)
	if !sampler.tick() {
		t.Fatal("stopped too early")
	}
	advance(time.Second)
	before := reads
	if sampler.tick() || sampler.Running() {
		t.Fatal("still sampling 60 seconds after the last request")
	}
	if reads != before {
		t.Fatal("read the system after deciding to stop")
	}
	// 再有人来看就重新开始，不带着旧的折线。
	if status = sampler.Status(); !sampler.Running() || len(status.Samples) != 1 {
		t.Fatalf("restart %+v", status)
	}
}

func TestRealCountersAreSane(t *testing.T) {
	c := readCounters()
	if c.hasMemory && (c.memoryTotal == 0 || c.memoryUsed > c.memoryTotal) {
		t.Fatalf("memory %+v", c)
	}
	if c.hasCPU && (c.cpuTotal == 0 || c.cpuBusy > c.cpuTotal) {
		t.Fatalf("cpu %+v", c)
	}
	if free, err := DiskFree(t.TempDir()); err != nil || free == 0 {
		t.Fatalf("disk free = %d, %v", free, err)
	}
}
