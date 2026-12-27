package attendance

import (
	"context"
	"errors"
	"time"

	domain "limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"

	"gorm.io/gorm"
)

type QueryRepository struct{ db *gorm.DB }

func NewQueryRepository(db *gorm.DB) *QueryRepository { return &QueryRepository{db: db} }

// exported alias: gorm cannot set an embedded field whose type name is unexported.
type AttendanceRecordModel = attendanceRecordModel

type recordViewRow struct {
	AttendanceRecordModel `gorm:"embedded"`
	StudentName           string  `gorm:"column:student_name"`
	ClassID               *string `gorm:"column:class_id"`
	ClassName             *string `gorm:"column:class_name"`
}

func (r *QueryRepository) ListRecords(ctx context.Context, f attendancedomain.RecordFilter, limit, offset int) ([]attendancedomain.RecordView, int64, error) {
	q := r.db.WithContext(ctx).Table("attendance_records ar").
		Joins("JOIN users u ON u.id = ar.subject_user_id").
		Joins("LEFT JOIN students s ON s.user_id = ar.subject_user_id").
		Joins("LEFT JOIN classes c ON c.id = s.class_id").
		Where("ar.deleted_at IS NULL")
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	if f.Date != nil {
		q = q.Where("ar.attendance_date = ?", day(*f.Date))
	}
	if f.DateFrom != nil {
		q = q.Where("ar.attendance_date >= ?", day(*f.DateFrom))
	}
	if f.DateTo != nil {
		q = q.Where("ar.attendance_date <= ?", day(*f.DateTo))
	}
	if f.ClassID != "" {
		q = q.Where("s.class_id = ?", f.ClassID)
	}
	if f.SubjectUserID != "" {
		q = q.Where("ar.subject_user_id = ?", f.SubjectUserID)
	}
	if f.Status != "" {
		q = q.Where("ar.status = ?", f.Status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []recordViewRow
	err := q.Select("ar.*, u.full_name AS student_name, s.class_id AS class_id, c.name AS class_name").
		Order("ar.attendance_date DESC, u.full_name").Limit(limit).Offset(offset).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	out := make([]attendancedomain.RecordView, len(rows))
	for i, row := range rows {
		out[i] = attendancedomain.RecordView{
			AttendanceRecord: (&AttendanceRecordRepository{}).toDomain(row.AttendanceRecordModel),
			StudentName:      row.StudentName, ClassID: row.ClassID, ClassName: row.ClassName,
		}
	}
	return out, total, nil
}

func (r *QueryRepository) ListCorrections(ctx context.Context, status attendancedomain.CorrectionStatus, homeroomUserID string) ([]attendancedomain.AttendanceCorrection, error) {
	q := r.db.WithContext(ctx).Table("attendance_corrections ac").Select("ac.*")
	if homeroomUserID != "" {
		q = q.Joins("JOIN attendance_records ar ON ar.id = ac.attendance_record_id").
			Joins("JOIN students s ON s.user_id = ar.subject_user_id").
			Joins("JOIN classes c ON c.id = s.class_id").
			Where("c.homeroom_teacher_user_id = ?", homeroomUserID)
	}
	if status != "" {
		q = q.Where("ac.status = ?", status)
	}
	var models []attendanceCorrectionModel
	if err := q.Order("ac.created_at DESC").Scan(&models).Error; err != nil {
		return nil, err
	}
	out := make([]attendancedomain.AttendanceCorrection, len(models))
	repo := &AttendanceCorrectionRepository{}
	for i, m := range models {
		out[i] = repo.toDomain(m)
	}
	return out, nil
}

// ApplyCorrection sets the correction outcome; when approved it also rewrites
// the official record (status, source=correction) in the same transaction.
func (r *QueryRepository) ApplyCorrection(ctx context.Context, c attendancedomain.AttendanceCorrection) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&attendanceCorrectionModel{}).Where("id = ? AND status = ?", c.ID, attendancedomain.CorrectionStatusPending).
			Updates(map[string]any{"status": c.Status, "review_note": c.ReviewNote, "reviewed_by": c.ReviewedBy, "reviewed_at": c.ReviewedAt})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var n int64
			tx.Model(&attendanceCorrectionModel{}).Where("id = ?", c.ID).Count(&n)
			if n == 0 {
				return domain.ErrNotFound
			}
			return domain.ErrConflict
		}
		if c.Status != attendancedomain.CorrectionStatusApproved {
			return nil
		}
		upd := map[string]any{"status": c.NewStatus, "source": attendancedomain.AttendanceSourceCorrection, "updated_by": c.ReviewedBy}
		if c.NewStatus != attendancedomain.AttendanceStatusLate {
			upd["late_minutes"] = nil
		}
		rr := tx.Model(&attendanceRecordModel{}).Where("id = ?", c.AttendanceRecordID).Updates(upd)
		if rr.Error != nil {
			return rr.Error
		}
		if rr.RowsAffected == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

var _ = errors.Is
var _ attendancedomain.RecordQueryRepository = (*QueryRepository)(nil)
