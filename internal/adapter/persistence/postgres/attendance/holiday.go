package attendance

import (
	"context"
	"time"

	domain "limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"

	"gorm.io/gorm"
)

type holidayModel struct {
	Date      time.Time `gorm:"column:holiday_date;primaryKey;type:date"`
	Name      string    `gorm:"column:name"`
	CreatedBy *string   `gorm:"column:created_by"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (holidayModel) TableName() string { return "school_holidays" }

type HolidayRepository struct{ db *gorm.DB }

func NewHolidayRepository(db *gorm.DB) *HolidayRepository { return &HolidayRepository{db: db} }

func (r *HolidayRepository) Create(ctx context.Context, h attendancedomain.Holiday) error {
	return r.db.WithContext(ctx).Create(&holidayModel{Date: h.Date, Name: h.Name, CreatedBy: h.CreatedBy}).Error
}

func (r *HolidayRepository) Delete(ctx context.Context, date time.Time) error {
	res := r.db.WithContext(ctx).Where("holiday_date = ?", date.Format("2006-01-02")).Delete(&holidayModel{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// List returns holidays of the given year, or all when year is 0.
func (r *HolidayRepository) List(ctx context.Context, year int) ([]attendancedomain.Holiday, error) {
	q := r.db.WithContext(ctx).Model(&holidayModel{})
	if year > 0 {
		q = q.Where("EXTRACT(YEAR FROM holiday_date) = ?", year)
	}
	var models []holidayModel
	if err := q.Order("holiday_date").Find(&models).Error; err != nil {
		return nil, err
	}
	out := make([]attendancedomain.Holiday, len(models))
	for i, m := range models {
		out[i] = attendancedomain.Holiday{Date: m.Date, Name: m.Name, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt}
	}
	return out, nil
}

// IsSchoolDay: the weekday has lessons in schedules and the date is not a holiday.
func (r *HolidayRepository) IsSchoolDay(ctx context.Context, date time.Time) (bool, error) {
	day := date.Format("2006-01-02")
	var holidays int64
	if err := r.db.WithContext(ctx).Model(&holidayModel{}).Where("holiday_date = ?", day).Count(&holidays).Error; err != nil {
		return false, err
	}
	if holidays > 0 {
		return false, nil
	}
	dow := int(date.Weekday())
	if dow == 0 {
		dow = 7
	}
	var lessons int64
	err := r.db.WithContext(ctx).Table("schedules").Where("day_of_week = ? AND deleted_at IS NULL", dow).Count(&lessons).Error
	return lessons > 0, err
}

var _ attendancedomain.HolidayRepository = (*HolidayRepository)(nil)
