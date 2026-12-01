package control

import "sync"

const telemetryBufferSize = 8

type TelemetryHub struct {
	mu             sync.RWMutex
	latest         Snapshot
	sequence       uint64
	nextSubscriber uint64
	subscribers    map[uint64]chan Snapshot
}

func NewTelemetryHub(initial Snapshot) *TelemetryHub {
	initial = cloneSnapshot(initial)
	initial.SampleID = 1
	return &TelemetryHub{
		latest:      initial,
		sequence:    1,
		subscribers: make(map[uint64]chan Snapshot),
	}
}

func (h *TelemetryHub) Latest() Snapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return cloneSnapshot(h.latest)
}

func (h *TelemetryHub) Publish(snapshot Snapshot) Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sequence++
	snapshot = cloneSnapshot(snapshot)
	snapshot.SampleID = h.sequence
	h.latest = snapshot
	for _, updates := range h.subscribers {
		select {
		case updates <- snapshot:
		default:
			<-updates
			updates <- snapshot
		}
	}
	return cloneSnapshot(snapshot)
}

func (h *TelemetryHub) Subscribe() (Snapshot, <-chan Snapshot, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextSubscriber++
	id := h.nextSubscriber
	updates := make(chan Snapshot, telemetryBufferSize)
	h.subscribers[id] = updates
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subscribers, id)
			h.mu.Unlock()
		})
	}
	return cloneSnapshot(h.latest), updates, cancel
}

func (h *TelemetryHub) Sequence() uint64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sequence
}

func (h *TelemetryHub) SubscriberCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subscribers)
}
