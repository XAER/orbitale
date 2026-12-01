package integrations

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// State of an instance as the UI shows it.
type State string

const (
	StatePending   State = "pending"
	StateOK        State = "ok"
	StateError     State = "error"
	StateUntrusted State = "untrusted_cert"
	StateDisabled  State = "disabled"
)

// Status is the health of one running instance.
type Status struct {
	State       State  `json:"state"`
	Error       string `json:"error,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	LastPoll    int64  `json:"lastPoll,omitempty"`
	LastSuccess int64  `json:"lastSuccess,omitempty"`
	// Hosts and Guests count what the last successful poll reported.
	Hosts      int      `json:"hosts"`
	Guests     int      `json:"guests"`
	Monitors   int      `json:"monitors"`
	Containers int      `json:"containers"`
	Volumes    int      `json:"volumes,omitempty"`
	Disks      int      `json:"disks,omitempty"`
	Streams    int      `json:"streams,omitempty"`
	Queue      int      `json:"queue,omitempty"`
	Torrents   int      `json:"torrents,omitempty"`
	Values     int      `json:"values,omitempty"`
	Routes     int      `json:"routes,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

// Sink receives poll results.
type Sink interface {
	ApplyResult(instance, typ string, res Result, at time.Time)
	// Forget drops what an instance reported, after it is removed.
	Forget(instance string)
}

// Manager runs one poller per enabled instance.
type Manager struct {
	sink Sink
	log  *slog.Logger
	now  func() time.Time

	mu      sync.Mutex
	runners map[string]context.CancelFunc
	status  map[string]Status
	// running holds the instance of every running poller, for on-demand
	// reads such as SpeedtestHistory.
	running map[string]Instance
	// OnStatus, if set, is called after every status change.
	OnStatus func(id string, st Status)
}

// NewManager returns an idle manager.
func NewManager(sink Sink, log *slog.Logger) *Manager {
	return &Manager{sink: sink, log: log, now: time.Now, runners: map[string]context.CancelFunc{}, status: map[string]Status{}, running: map[string]Instance{}}
}

// Start (re)starts polling for an instance, replacing any running poller.
func (m *Manager) Start(parent context.Context, id string, def Definition, inst Instance, interval time.Duration) {
	m.stop(id)
	if interval <= 0 {
		interval = def.DefaultInterval
	}
	ctx, cancel := context.WithCancel(parent)
	m.mu.Lock()
	m.runners[id] = cancel
	m.running[id] = inst
	m.mu.Unlock()
	m.setStatus(id, Status{State: StatePending})
	go m.run(ctx, id, def.Type, inst, interval)
}

// Instance returns the running instance with this id.
func (m *Manager) Instance(id string) (Instance, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	inst, ok := m.running[id]
	return inst, ok
}

// Disable stops polling and marks the instance disabled.
func (m *Manager) Disable(id string) {
	m.stop(id)
	m.setStatus(id, Status{State: StateDisabled})
}

// Remove stops polling and forgets the instance's data and status.
func (m *Manager) Remove(id string) {
	m.stop(id)
	m.mu.Lock()
	delete(m.status, id)
	m.mu.Unlock()
	m.sink.Forget(id)
}

// Fail records a configuration error for an instance that cannot start.
func (m *Manager) Fail(id string, err error) {
	m.stop(id)
	m.setStatus(id, statusFor(err, m.now()))
}

func (m *Manager) stop(id string) {
	m.mu.Lock()
	cancel := m.runners[id]
	delete(m.runners, id)
	delete(m.running, id)
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// StopAll stops every poller.
func (m *Manager) StopAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.runners))
	for id := range m.runners {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.stop(id)
	}
}

// Status returns the status of an instance.
func (m *Manager) Status(id string) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st, ok := m.status[id]; ok {
		return st
	}
	return Status{State: StatePending}
}

func (m *Manager) setStatus(id string, st Status) {
	m.mu.Lock()
	prev := m.status[id]
	if st.LastSuccess == 0 {
		st.LastSuccess = prev.LastSuccess
	}
	m.status[id] = st
	cb := m.OnStatus
	m.mu.Unlock()
	if cb != nil {
		cb(id, st)
	}
}

func statusFor(err error, at time.Time) Status {
	st := Status{State: StateError, Error: err.Error(), LastPoll: at.Unix()}
	var cert *ErrUntrustedCert
	if errors.As(err, &cert) {
		st.State = StateUntrusted
		st.Fingerprint = cert.Fingerprint
	}
	return st
}

func (m *Manager) run(ctx context.Context, id, typ string, inst Instance, interval time.Duration) {
	timeout := min(interval, 20*time.Second)
	poll := func() {
		pctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		res, err := inst.Poll(pctx)
		if ctx.Err() != nil {
			return // stopped while polling: drop the result
		}
		at := m.now()
		if err != nil {
			prev := m.Status(id)
			// Log on transitions only, so a dead service doesn't flood logs.
			if prev.State != StateError || prev.Error != err.Error() {
				m.log.Warn("integration poll failed", "id", id, "type", typ, "err", err)
			}
			m.setStatus(id, statusFor(err, at))
			return
		}
		res.Interval = interval
		m.sink.ApplyResult(id, typ, res, at)
		prev := m.Status(id)
		if prev.State != StateOK {
			m.log.Info("integration connected", "id", id, "type", typ, "hosts", len(res.Hosts), "guests", len(res.Guests),
				"monitors", len(res.Monitors), "containers", len(res.Containers))
		}
		if w := strings.Join(res.Warnings, "; "); w != strings.Join(prev.Warnings, "; ") && w != "" {
			m.log.Warn("integration poll incomplete", "id", id, "type", typ, "warnings", w)
		}
		st := Status{State: StateOK, LastPoll: at.Unix(), LastSuccess: at.Unix(),
			Hosts: len(res.Hosts), Guests: len(res.Guests), Monitors: len(res.Monitors), Containers: len(res.Containers),
			Warnings: res.Warnings}
		for _, s := range res.Storage {
			st.Volumes += len(s.Volumes)
			st.Disks += len(s.Disks)
		}
		st.Values = len(res.Values)
		if res.Proxy != nil {
			st.Routes = len(res.Proxy.Routes)
		}
		if m := res.Media; m != nil {
			st.Streams, st.Queue = len(m.Streams), len(m.Queue)
			if m.Transfer != nil {
				st.Torrents = m.Transfer.Total
			}
		}
		m.setStatus(id, st)
	}
	poll()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			poll()
		}
	}
}
