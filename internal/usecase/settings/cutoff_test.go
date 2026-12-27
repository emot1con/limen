package settings

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"
)

func clock(s string) time.Time { t, _ := time.Parse("15:04", s); return t }

func repoWith(cutoff string) *settingsRepoMock {
	s := attendancedomain.SchoolSettings{ID: 1, FirstEntryTime: clock("07:00"), Timezone: "Asia/Jakarta"}
	if cutoff != "" {
		s.AbsentCutoffTime = clock(cutoff)
	}
	return &settingsRepoMock{getResults: []struct {
		value attendancedomain.SchoolSettings
		err   error
	}{{value: s}}}
}

func TestUpdateAbsentCutoff(t *testing.T) {
	ctx := context.Background()
	t.Run("sets cutoff", func(t *testing.T) {
		repo := repoWith("15:00")
		uc := NewUseCase(repo, nil, time.Hour, logrus.New())
		out, err := uc.Update(ctx, UpdateInput{FirstEntryTime: "07:00", AbsentCutoffTime: "14:30", UpdatedBy: "a"})
		if err != nil || repo.updated.AbsentCutoffTime.Format("15:04") != "14:30" {
			t.Fatalf("%v %+v", err, repo.updated)
		}
		_ = out
	})
	t.Run("keeps existing cutoff when omitted", func(t *testing.T) {
		repo := repoWith("15:00")
		uc := NewUseCase(repo, nil, time.Hour, logrus.New())
		if _, err := uc.Update(ctx, UpdateInput{FirstEntryTime: "07:30", UpdatedBy: "a"}); err != nil || repo.updated.AbsentCutoffTime.Format("15:04") != "15:00" {
			t.Fatalf("%v %+v", err, repo.updated)
		}
	})
	t.Run("rejects invalid or not after first entry", func(t *testing.T) {
		for _, in := range []UpdateInput{
			{FirstEntryTime: "07:00", AbsentCutoffTime: "garbage"},
			{FirstEntryTime: "07:00", AbsentCutoffTime: "07:00"},
			{FirstEntryTime: "07:00", AbsentCutoffTime: "06:00"},
		} {
			uc := NewUseCase(repoWith("15:00"), nil, time.Hour, logrus.New())
			if _, err := uc.Update(ctx, in); !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("%+v: %v", in, err)
			}
		}
	})
	t.Run("rejects moving first entry past stored cutoff", func(t *testing.T) {
		uc := NewUseCase(repoWith("15:00"), nil, time.Hour, logrus.New())
		if _, err := uc.Update(ctx, UpdateInput{FirstEntryTime: "16:00"}); !errors.Is(err, domain.ErrInvalid) {
			t.Fatal(err)
		}
	})
	t.Run("output formats cutoff and default is 15:00", func(t *testing.T) {
		repo := &settingsRepoMock{getResults: []struct {
			value attendancedomain.SchoolSettings
			err   error
		}{{err: domain.ErrNotFound}, {value: attendancedomain.SchoolSettings{ID: 1, FirstEntryTime: clock("07:00"), AbsentCutoffTime: clock("15:00")}}}}
		uc := NewUseCase(repo, nil, time.Hour, logrus.New())
		out, err := uc.Get(ctx)
		if err != nil || out.AbsentCutoffTime != "15:00" || repo.created.AbsentCutoffTime.Format("15:04") != "15:00" {
			t.Fatalf("%v %+v %+v", err, out, repo.created)
		}
	})
}

type failingRepo struct {
	settingsRepoMock
	updateErr, createErr error
}

func (f *failingRepo) Update(ctx context.Context, v attendancedomain.SchoolSettings) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	return f.settingsRepoMock.Update(ctx, v)
}
func (f *failingRepo) Create(ctx context.Context, v attendancedomain.SchoolSettings) error {
	if f.createErr != nil {
		return f.createErr
	}
	return f.settingsRepoMock.Create(ctx, v)
}

func TestSettingsErrorPaths(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("db down")
	ok := attendancedomain.SchoolSettings{ID: 1, FirstEntryTime: clock("07:00"), AbsentCutoffTime: clock("15:00")}
	res := func(rs ...struct {
		value attendancedomain.SchoolSettings
		err   error
	}) []struct {
		value attendancedomain.SchoolSettings
		err   error
	} {
		return rs
	}
	type r = struct {
		value attendancedomain.SchoolSettings
		err   error
	}

	// repository read fails
	uc := NewUseCase(&failingRepo{settingsRepoMock: settingsRepoMock{getResults: res(r{err: boom})}}, nil, time.Hour, logrus.New())
	if _, err := uc.Get(ctx); !errors.Is(err, boom) {
		t.Fatalf("get: %v", err)
	}
	if _, err := uc.Update(ctx, UpdateInput{FirstEntryTime: "07:00"}); !errors.Is(err, boom) {
		t.Fatalf("update/read: %v", err)
	}
	// negative tolerance
	neg := -5
	uc = NewUseCase(repoWith("15:00"), nil, time.Hour, logrus.New())
	if _, err := uc.Update(ctx, UpdateInput{FirstEntryTime: "07:00", LateToleranceMinutes: &neg}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("negative: %v", err)
	}
	// write fails
	uc = NewUseCase(&failingRepo{settingsRepoMock: settingsRepoMock{getResults: res(r{value: ok})}, updateErr: boom}, nil, time.Hour, logrus.New())
	if _, err := uc.Update(ctx, UpdateInput{FirstEntryTime: "07:30"}); !errors.Is(err, boom) {
		t.Fatalf("update/write: %v", err)
	}
	// re-read after write fails
	uc = NewUseCase(&failingRepo{settingsRepoMock: settingsRepoMock{getResults: res(r{value: ok}, r{err: boom})}}, nil, time.Hour, logrus.New())
	if _, err := uc.Update(ctx, UpdateInput{FirstEntryTime: "07:30"}); !errors.Is(err, boom) {
		t.Fatalf("update/reread: %v", err)
	}
	// first-run create races with another instance: fall back to the row it wrote
	uc = NewUseCase(&failingRepo{settingsRepoMock: settingsRepoMock{getResults: res(r{err: domain.ErrNotFound}, r{value: ok})}, createErr: boom}, nil, time.Hour, logrus.New())
	if out, err := uc.Get(ctx); err != nil || out.FirstEntryTime != "07:00" {
		t.Fatalf("create race: %v %+v", err, out)
	}
	// create fails and nothing was written
	uc = NewUseCase(&failingRepo{settingsRepoMock: settingsRepoMock{getResults: res(r{err: domain.ErrNotFound}, r{err: domain.ErrNotFound})}, createErr: boom}, nil, time.Hour, logrus.New())
	if _, err := uc.Get(ctx); !errors.Is(err, boom) {
		t.Fatalf("create failure: %v", err)
	}
	// a cache miss stores the value for next time
	c := &cacheMock{}
	uc = NewUseCase(repoWith("15:00"), c, time.Hour, logrus.New())
	if _, err := uc.Get(ctx); err != nil || c.setCalls != 1 {
		t.Fatalf("%v sets=%d", err, c.setCalls)
	}
}
