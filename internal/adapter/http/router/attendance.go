package router

import (
	"context"
	"time"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	postgresacademic "limen/internal/adapter/persistence/postgres/academic"
	postgresattendance "limen/internal/adapter/persistence/postgres/attendance"
	postgresaudit "limen/internal/adapter/persistence/postgres/audit"
	postgresuser "limen/internal/adapter/persistence/postgres/user"
	"limen/internal/platform/cache"
	"limen/internal/platform/config"
	attendanceuc "limen/internal/usecase/attendance"
	settingsuc "limen/internal/usecase/settings"
)

// NewAttendanceUseCase wires attendance from gate scans; shared by the HTTP
// router and the absentee job.
func NewAttendanceUseCase(db *gorm.DB, cfg *config.Config, cacheClient cache.Cache, logger *logrus.Logger) *attendanceuc.UseCase {
	return attendanceuc.NewUseCase(attendanceuc.Deps{
		Enabled:     cfg.AttendanceFromScan,
		StartDate:   cfg.AttendanceStartDate,
		Settings:    settingsuc.NewUseCase(postgresattendance.NewSchoolSettingsRepository(db), cacheClient, cfg.CacheTTLSchoolSettings, logger),
		Users:       postgresuser.NewUserRepository(db),
		Students:    postgresacademic.NewStudentRepository(db),
		Classes:     postgresacademic.NewClassRepository(db),
		Holidays:    postgresattendance.NewHolidayRepository(db),
		CheckIn:     postgresattendance.NewCheckInRepository(db),
		Records:     postgresattendance.NewAttendanceRecordRepository(db),
		Events:      postgresattendance.NewAttendanceEventRepository(db),
		Corrections: postgresattendance.NewAttendanceCorrectionRepository(db),
		Query:       postgresattendance.NewQueryRepository(db),
		Audit:       postgresaudit.NewAuditLogRepository(db),
		Logger:      logger,
	})
}

type absenteeRunner interface {
	RunAbsentees(ctx context.Context) error
}

// StartAbsenteeJob runs the alpa job every minute until ctx is cancelled.
// It does nothing while ATTENDANCE_FROM_SCAN is off.
func StartAbsenteeJob(ctx context.Context, db *gorm.DB, cfg *config.Config, cacheClient cache.Cache, logger *logrus.Logger) {
	if !cfg.AttendanceFromScan {
		return
	}
	go runAbsenteeLoop(ctx, NewAttendanceUseCase(db, cfg, cacheClient, logger), time.Minute, logger)
}

// runAbsenteeLoop runs once immediately, then on every tick, until ctx ends.
func runAbsenteeLoop(ctx context.Context, job absenteeRunner, every time.Duration, logger *logrus.Logger) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := job.RunAbsentees(ctx); err != nil && ctx.Err() == nil {
			logger.WithError(err).Error("absentee job failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
