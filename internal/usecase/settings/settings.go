package settings

import (
	"context"
	"time"

	"github.com/sirupsen/logrus"
	"limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"
	"limen/internal/platform/cache"
)

type UseCase struct {
	repo   attendancedomain.SchoolSettingsRepository
	cache  cache.Cache
	ttl    time.Duration
	now    func() time.Time
	logger *logrus.Logger
}

func NewUseCase(repo attendancedomain.SchoolSettingsRepository, c cache.Cache, ttl time.Duration, logger *logrus.Logger) *UseCase {
	if logger == nil {
		logger = logrus.StandardLogger()
	}
	return &UseCase{repo: repo, cache: c, ttl: ttl, now: time.Now, logger: logger}
}

type Output struct {
	ID                   int16
	FirstEntryTime       string
	Timezone             string
	LateToleranceMinutes int
	AbsentCutoffTime     string
	UpdatedBy            *string
	UpdatedAt            time.Time
}

type UpdateInput struct {
	FirstEntryTime       string
	LateToleranceMinutes *int
	AbsentCutoffTime     string
	UpdatedBy            string
}

const groupSchoolSettings = "school-settings"

func (uc *UseCase) Get(ctx context.Context) (Output, error) {
	if uc.cache != nil {
		ver, _ := uc.cache.GetVersion(ctx, groupSchoolSettings)
		key := cache.Key(groupSchoolSettings, ver, "singleton")

		var cached Output
		if hit, err := uc.cache.Get(ctx, key, &cached); err == nil && hit {
			return cached, nil
		}
	}

	settings, err := uc.ensure(ctx)
	if err != nil {
		uc.logError(err, "settings_get")
		return Output{}, err
	}

	out := toOutput(settings)
	if uc.cache != nil {
		ver, _ := uc.cache.GetVersion(ctx, groupSchoolSettings)
		key := cache.Key(groupSchoolSettings, ver, "singleton")
		_ = uc.cache.Set(ctx, key, out, uc.ttl)
	}

	return out, nil
}

func (uc *UseCase) Update(ctx context.Context, input UpdateInput) (Output, error) {
	entry, err := time.Parse("15:04", input.FirstEntryTime)
	if err != nil {
		return Output{}, domain.ErrInvalid
	}
	settings, err := uc.ensure(ctx)
	if err != nil {
		uc.logError(err, "settings_get")
		return Output{}, err
	}
	settings.FirstEntryTime = entry
	if input.LateToleranceMinutes != nil {
		if *input.LateToleranceMinutes < 0 {
			return Output{}, domain.ErrInvalid
		}
		settings.LateToleranceMinutes = *input.LateToleranceMinutes
	}
	if input.AbsentCutoffTime != "" {
		cutoff, err := time.Parse("15:04", input.AbsentCutoffTime)
		if err != nil || !cutoff.After(entry) {
			return Output{}, domain.ErrInvalid
		}
		settings.AbsentCutoffTime = cutoff
	}
	if !settings.AbsentCutoffTime.IsZero() && !settings.AbsentCutoffTime.After(entry) {
		return Output{}, domain.ErrInvalid
	}
	settings.UpdatedBy = &input.UpdatedBy
	settings.UpdatedAt = uc.now()
	if err := uc.repo.Update(ctx, settings); err != nil {
		uc.logError(err, "settings_update")
		return Output{}, err
	}

	if uc.cache != nil {
		if _, err := uc.cache.BumpVersion(ctx, groupSchoolSettings); err != nil {
			uc.logger.WithError(err).Warn("cache invalidation failed")
		}
	}

	updated, err := uc.repo.Get(ctx)
	if err != nil {
		uc.logError(err, "settings_get_updated")
		return Output{}, err
	}
	return toOutput(updated), nil
}

func (uc *UseCase) ensure(ctx context.Context) (attendancedomain.SchoolSettings, error) {
	settings, err := uc.repo.Get(ctx)
	if err == nil {
		return settings, nil
	}
	if err != domain.ErrNotFound {
		return attendancedomain.SchoolSettings{}, err
	}
	entry, _ := time.Parse("15:04", "07:00")
	created := attendancedomain.SchoolSettings{ID: 1, FirstEntryTime: entry, Timezone: "Asia/Jakarta", LateToleranceMinutes: 0, AbsentCutoffTime: cutoffDefault(), UpdatedAt: uc.now()}
	if err := uc.repo.Create(ctx, created); err != nil {
		settings, getErr := uc.repo.Get(ctx)
		if getErr == nil {
			return settings, nil
		}
		return attendancedomain.SchoolSettings{}, err
	}
	return uc.repo.Get(ctx)
}

func (uc *UseCase) logError(err error, operation string) {
	if err == nil || err == domain.ErrInvalid || err == domain.ErrNotFound || err == domain.ErrAlreadyExists {
		return
	}
	uc.logger.WithError(err).WithField("operation", operation).Error("usecase failed")
}

func toOutput(settings attendancedomain.SchoolSettings) Output {
	return Output{
		ID:                   settings.ID,
		FirstEntryTime:       settings.FirstEntryTime.Format("15:04"),
		Timezone:             settings.Timezone,
		LateToleranceMinutes: settings.LateToleranceMinutes,
		AbsentCutoffTime:     settings.AbsentCutoffTime.Format("15:04"),
		UpdatedBy:            settings.UpdatedBy,
		UpdatedAt:            settings.UpdatedAt,
	}
}

func cutoffDefault() time.Time {
	t, _ := time.Parse("15:04", "15:00")
	return t
}
