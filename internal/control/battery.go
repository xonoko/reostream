package control

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/VoltTech21/reostream/internal/bcudp"
)

// batteryEvery is how often a battery camera is asked for its level.
const batteryEvery = 2 * time.Minute

// batteryPoll is how often the published levels look for a new reading.
const batteryPoll = 10 * time.Second

// How long one ask may take: a UDP search is answered in well under a second
// even asleep; a session with an awake camera has to log in first.
const (
	batterySearchTimeout  = 3 * time.Second
	batterySessionTimeout = 30 * time.Second
)

var errNoBatteryReport = errors.New("control: the camera gave no battery report")

type batteryReading struct {
	percent int
	got     time.Time // when percent was read; zero before the first reading
	asked   time.Time // when the last ask finished, answered or not
	asking  bool
}

type batteryCache struct {
	mu sync.Mutex
	m  map[string]*batteryReading
}

// level returns the last level read for camera, or -1, and when it was read,
// and starts a fresh read with read in the background when the last ask is
// stale. A read that fails or answers no level leaves the previous one.
func (b *batteryCache) level(camera string, timeout time.Duration, read func(context.Context) (int, error)) (int, time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string]*batteryReading{}
	}
	r := b.m[camera]
	if r == nil {
		r = &batteryReading{percent: -1}
		b.m[camera] = r
	}
	if !r.asking && time.Since(r.asked) > batteryEvery {
		r.asking = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			pct, err := read(ctx)
			b.mu.Lock()
			defer b.mu.Unlock()
			r.asking = false
			r.asked = time.Now()
			if err == nil && pct >= 0 {
				r.percent, r.got = pct, r.asked
			}
		}()
	}
	return r.percent, r.got
}

// batteryLevel returns a battery camera's last level (-1 before the first)
// and when it was read. A sleeping camera is asked with a UDP search, which
// it answers without waking. A camera kept awake (always_on) answers the
// search without a level, so it is asked over a session of its own instead,
// its battery report as the camera page reads it; being awake already, that
// costs it nothing. A camera asleep is never asked that way: the session
// would wake it.
func (s *Server) batteryLevel(name, address string, alwaysOn bool) (int, time.Time) {
	if !alwaysOn {
		return s.batteries.level(name, batterySearchTimeout, func(ctx context.Context) (int, error) {
			info, err := bcudp.Search(ctx, address)
			if err != nil {
				return -1, err
			}
			return info.Battery, nil
		})
	}
	return s.batteries.level(name, batterySessionTimeout, func(ctx context.Context) (int, error) {
		cam, err := s.byName(name)
		if err != nil {
			return -1, err
		}
		conn, err := s.dial(ctx, cam)
		if err != nil {
			return -1, err
		}
		defer conn.Close()
		pct, _, ok := sessionBattery(ctx, conn)
		if !ok {
			return -1, errNoBatteryReport
		}
		return pct, nil
	})
}
