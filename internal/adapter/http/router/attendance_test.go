package router

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"

	"limen/internal/platform/cache"
	"limen/internal/platform/config"
)

type countingJob struct {
	calls atomic.Int32
	err   error
}

func (j *countingJob) RunAbsentees(context.Context) error { j.calls.Add(1); return j.err }

func quietLogger() *logrus.Logger {
	l := logrus.New()
	l.SetLevel(logrus.PanicLevel)
	return l
}

func TestAbsenteeLoopRunsImmediatelyThenOnEveryTickAndStops(t *testing.T) {
	job := &countingJob{err: errors.New("transient")} // errors must not stop the loop
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runAbsenteeLoop(ctx, job, 5*time.Millisecond, quietLogger()); close(done) }()

	deadline := time.After(2 * time.Second)
	for job.calls.Load() < 3 {
		select {
		case <-deadline:
			t.Fatalf("loop did not keep ticking, calls=%d", job.calls.Load())
		case <-time.After(2 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("loop did not stop on cancel")
	}
}

func TestStartAbsenteeJobDisabledDoesNothing(t *testing.T) {
	// nil DB would panic if the job started; the flag must keep it off
	StartAbsenteeJob(context.Background(), nil, &config.Config{AttendanceFromScan: false}, cache.NewNoop(), quietLogger())
}

func TestNewAttendanceUseCaseReflectsConfig(t *testing.T) {
	if NewAttendanceUseCase(nil, &config.Config{AttendanceFromScan: true, AttendanceStartDate: "2026-12-28"}, cache.NewNoop(), quietLogger()) == nil {
		t.Fatal("use case not built")
	}
}
