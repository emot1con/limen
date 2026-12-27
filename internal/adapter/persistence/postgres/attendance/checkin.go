package attendance

import (
	"context"
	"time"

	attendancedomain "limen/internal/domain/attendance"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// advisory lock key for the absentee job ("limn" + 1).
const absenteeLockKey int64 = 0x6c696d6e01

type CheckInRepository struct{ db *gorm.DB }

func NewCheckInRepository(db *gorm.DB) *CheckInRepository { return &CheckInRepository{db: db} }

func eventModelOf(e attendancedomain.AttendanceEvent) attendanceEventModel {
	return attendanceEventModel{DeviceID: e.DeviceID, Identifier: e.Identifier, SubjectUserID: e.SubjectUserID, EventType: e.EventType, OccurredAt: e.OccurredAt, ReceivedAt: e.ReceivedAt, RawPayload: e.RawPayload}
}

func (r *CheckInRepository) AppendEvent(ctx context.Context, e attendancedomain.AttendanceEvent) error {
	m := eventModelOf(e)
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error
}

// RecordCheckIn stores the event and the daily record atomically. An existing
// record keeps its status; a manual record without check_in_at gets it filled.
func (r *CheckInRepository) RecordCheckIn(ctx context.Context, e attendancedomain.AttendanceEvent, rec attendancedomain.AttendanceRecord) (attendancedomain.CheckInResult, error) {
	var result attendancedomain.CheckInResult
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		em := eventModelOf(e)
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&em).Error; err != nil {
			return err
		}
		rm := attendanceRecordModel{
			SubjectUserID: rec.SubjectUserID, SubjectType: rec.SubjectType, AttendanceDate: rec.AttendanceDate,
			CheckInAt: rec.CheckInAt, Status: rec.Status, Source: rec.Source, CheckInDeviceID: rec.CheckInDeviceID,
			LateMinutes: rec.LateMinutes,
		}
		res := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "subject_user_id"}, {Name: "attendance_date"}},
			DoNothing: true,
		}).Create(&rm)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			result = attendancedomain.CheckInResult{Record: (&AttendanceRecordRepository{}).toDomain(rm), Created: true}
			return nil
		}
		var existing attendanceRecordModel
		if err := tx.Where("subject_user_id = ? AND attendance_date = ?", rec.SubjectUserID, rec.AttendanceDate.Format("2006-01-02")).First(&existing).Error; err != nil {
			return err
		}
		if existing.CheckInAt == nil && existing.Source == attendancedomain.AttendanceSourceManual {
			if err := tx.Model(&attendanceRecordModel{}).Where("id = ?", existing.ID).Updates(map[string]any{
				"check_in_at": rec.CheckInAt, "check_in_device_id": rec.CheckInDeviceID,
			}).Error; err != nil {
				return err
			}
			existing.CheckInAt, existing.CheckInDeviceID = rec.CheckInAt, rec.CheckInDeviceID
		}
		result = attendancedomain.CheckInResult{Record: (&AttendanceRecordRepository{}).toDomain(existing)}
		return nil
	})
	return result, err
}

func (r *CheckInRepository) CountCheckInEvents(ctx context.Context, from, to time.Time) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&attendanceEventModel{}).
		Where("event_type = ? AND occurred_at >= ? AND occurred_at < ?", attendancedomain.AttendanceEventCheckIn, from, to).Count(&n).Error
	return n, err
}

func (r *CheckInRepository) InsertAbsentees(ctx context.Context, date time.Time) (int64, bool, error) {
	var inserted int64
	skipped := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked bool
		if err := tx.Raw("SELECT pg_try_advisory_xact_lock(?)", absenteeLockKey).Scan(&locked).Error; err != nil {
			return err
		}
		if !locked {
			skipped = true
			return nil
		}
		res := tx.Exec(`INSERT INTO attendance_records (subject_user_id, subject_type, attendance_date, status, source)
			SELECT s.user_id, 'student', ?, 'alpa', 'device'
			FROM students s JOIN users u ON u.id = s.user_id
			WHERE s.class_id IS NOT NULL AND s.deleted_at IS NULL AND u.deleted_at IS NULL AND u.status = 'active'
			ON CONFLICT (subject_user_id, attendance_date) DO NOTHING`, date.Format("2006-01-02"))
		inserted = res.RowsAffected
		return res.Error
	})
	return inserted, skipped, err
}

var _ attendancedomain.CheckInRecorder = (*CheckInRepository)(nil)
