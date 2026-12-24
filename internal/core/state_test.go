package core

import (
	"testing"
	"time"

	"github.com/marshmallow-mia/Echo-VR-Server-on-Docker/v3/pkg/status"
)

func TestStateOfServer(t *testing.T) {
	st := func(s status.State, age time.Duration) *status.Status {
		return &status.Status{State: s, UpdatedAt: time.Now().Add(-age)}
	}
	for _, c := range []struct {
		name, power string
		st          *status.Status
		want        string
		up          bool
	}{
		{"started, the panel still says offline", "offline", st(status.StateRegistered, time.Second), "registered", true},
		{"killed", "offline", st(status.StateRegistered, time.Minute), "stopped", false},
		{"stopped", "offline", st(status.StateStopped, time.Second), "stopped", false},
		{"never started", "offline", nil, "stopped", false},
		{"no account: never registered", "starting", st(status.StateFailed, time.Second), "failed", true},
		{"waits for its approval", "starting", st(status.StateAwaitingApproval, time.Second), "awaiting_approval", true},
		{"registered", "running", st(status.StateRegistered, time.Second), "registered", true},
	} {
		s := Server{Power: c.power, Status: c.st}
		if got := s.State(); got != c.want || s.Up() != c.up {
			t.Errorf("%s: state %q, up %v; want %q, %v", c.name, got, s.Up(), c.want, c.up)
		}
	}
}
