package sysinfo

import (
	"sync"
	"time"
)

// 采样的节奏：与概览页的轮询间隔一致。
const (
	sampleInterval = 3 * time.Second
	// idleStop：这么久没有人来取数据就停止采样（概览页已经关掉了）。
	idleStop = 60 * time.Second
	// historySize 是保留的采样点数：折线图画最近三分钟。
	historySize = 60
)

// counters 是从系统读到的累计值；两次读数相减才得到占用率与速率。
type counters struct {
	// cpuBusy 与 cpuTotal 是全部处理器累计的忙碌时间与总时间，单位不限，只用它们的比值。
	cpuBusy, cpuTotal uint64
	hasCPU            bool
	memoryUsed        uint64
	memoryTotal       uint64
	hasMemory         bool
	// sent 是全部网卡累计发出的字节数。
	sent       uint64
	hasNetwork bool
}

// Sample 是一个采样点。读不到的指标不出现（这个系统上不支持）。
type Sample struct {
	// At 是采样时间（Unix 秒）。
	At int64 `json:"at"`
	// CPU 是全部处理器的占用率，0–100。
	CPU *float64 `json:"cpu,omitempty"`
	// MemoryUsed 是已用内存的字节数。
	MemoryUsed *uint64 `json:"memoryUsed,omitempty"`
	// UploadBps 是上行速率，bit/s。
	UploadBps *float64 `json:"uploadBps,omitempty"`
}

// Status 是概览页"服务器"模块要的全部内容。
type Status struct {
	// MemoryTotal 是内存总量的字节数；读不到时为 0。
	MemoryTotal uint64 `json:"memoryTotal"`
	// Samples 从旧到新，最多 60 个；刚打开概览时只有很少几个。
	Samples []Sample `json:"samples"`
}

// Sampler 只在有人查看时采样：第一次有人来取数据时开始，最后一次取数据 60 秒后自己停下。
// 平时没有任何定时器在跑。
type Sampler struct {
	read     func() counters
	now      func() time.Time
	interval time.Duration
	idle     time.Duration

	mu      sync.Mutex
	running bool
	stop    chan struct{}
	done    chan struct{}
	lastUse time.Time
	last    counters
	lastAt  time.Time
	total   uint64
	samples []Sample
}

// NewSampler 建立采样器；它什么都不做，直到第一次调用 Status。
func NewSampler() *Sampler {
	return &Sampler{read: readCounters, now: time.Now, interval: sampleInterval, idle: idleStop}
}

// Status 返回最近的采样，并把采样器记为"有人在看"；采样没在进行时立即开始。
func (s *Sampler) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.lastUse = now
	if !s.running {
		s.running = true
		s.last, s.lastAt = s.read(), now
		s.total = s.last.memoryTotal
		// 先放一个只有内存的点：占用率与速率要等第二次读数才算得出来。
		s.samples = []Sample{sampleOf(now, counters{}, s.last, 0)}
		s.stop, s.done = make(chan struct{}), make(chan struct{})
		go s.loop(s.stop, s.done)
	}
	return Status{MemoryTotal: s.total, Samples: append([]Sample{}, s.samples...)}
}

// Running 表示采样正在进行。
func (s *Sampler) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Close 停止采样。之后再调用 Status 会重新开始。
func (s *Sampler) Close() {
	s.mu.Lock()
	stop, done := s.stop, s.done
	running := s.running
	s.running = false
	s.mu.Unlock()
	if running {
		close(stop)
	}
	if done != nil {
		<-done
	}
}

func (s *Sampler) loop(stop, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if !s.tick() {
				return
			}
		}
	}
}

// tick 采一次样；没人看了就返回假，采样随之停止。
func (s *Sampler) tick() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return false
	}
	now := s.now()
	if now.Sub(s.lastUse) >= s.idle {
		s.running = false
		s.samples = nil
		return false
	}
	current := s.read()
	elapsed := now.Sub(s.lastAt).Seconds()
	s.samples = append(s.samples, sampleOf(now, s.last, current, elapsed))
	if len(s.samples) > historySize {
		s.samples = append([]Sample{}, s.samples[len(s.samples)-historySize:]...)
	}
	if current.hasMemory {
		s.total = current.memoryTotal
	}
	s.last, s.lastAt = current, now
	return true
}

// sampleOf 由前后两次读数算出一个采样点。elapsed 是两次读数相隔的秒数；为 0 时只有内存。
func sampleOf(at time.Time, previous, current counters, elapsed float64) Sample {
	sample := Sample{At: at.Unix()}
	if current.hasMemory {
		used := current.memoryUsed
		sample.MemoryUsed = &used
	}
	if elapsed <= 0 {
		return sample
	}
	if previous.hasCPU && current.hasCPU && current.cpuTotal > previous.cpuTotal && current.cpuBusy >= previous.cpuBusy {
		usage := 100 * float64(current.cpuBusy-previous.cpuBusy) / float64(current.cpuTotal-previous.cpuTotal)
		usage = min(100, max(0, usage))
		sample.CPU = &usage
	}
	// 计数器变小说明网卡重置过，这一个点不算。
	if previous.hasNetwork && current.hasNetwork && current.sent >= previous.sent {
		rate := float64(current.sent-previous.sent) * 8 / elapsed
		sample.UploadBps = &rate
	}
	return sample
}
