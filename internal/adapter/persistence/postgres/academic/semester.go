package academic

import (
	"context"
	"errors"
	"time"

	domain "limen/internal/domain"
	academicdomain "limen/internal/domain/academic"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type semesterModel struct {
	ID           string         `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	AcademicYear string         `gorm:"column:academic_year"`
	Term         int16          `gorm:"column:term"`
	StartDate    time.Time      `gorm:"column:start_date;type:date"`
	EndDate      time.Time      `gorm:"column:end_date;type:date"`
	CreatedAt    time.Time      `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt    time.Time      `gorm:"column:updated_at;autoUpdateTime"`
	DeletedAt    gorm.DeletedAt `gorm:"column:deleted_at;index"`
}

func (semesterModel) TableName() string { return "semesters" }

type SemesterRepository struct{ db *gorm.DB }

func NewSemesterRepository(db *gorm.DB) *SemesterRepository { return &SemesterRepository{db: db} }

func (r *SemesterRepository) Create(ctx context.Context, item academicdomain.Semester) (string, error) {
	model := semesterModel{AcademicYear: item.AcademicYear, Term: item.Term, StartDate: item.StartDate, EndDate: item.EndDate}
	if err := r.db.WithContext(ctx).Create(&model).Error; err != nil {
		return "", err
	}
	return model.ID, nil
}

func (r *SemesterRepository) FindByID(ctx context.Context, id string) (academicdomain.Semester, error) {
	var model semesterModel
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&model).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return academicdomain.Semester{}, domain.ErrNotFound
		}
		return academicdomain.Semester{}, err
	}
	return semesterToDomain(model), nil
}

func (r *SemesterRepository) List(ctx context.Context, limit, offset int) ([]academicdomain.Semester, int64, error) {
	query := r.db.WithContext(ctx).Model(&semesterModel{})
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var models []semesterModel
	if err := query.Order("academic_year DESC, term DESC").Limit(limit).Offset(offset).Find(&models).Error; err != nil {
		return nil, 0, err
	}
	out := make([]academicdomain.Semester, len(models))
	for i, model := range models {
		out[i] = semesterToDomain(model)
	}
	return out, total, nil
}

func (r *SemesterRepository) Update(ctx context.Context, item academicdomain.Semester) error {
	result := r.db.WithContext(ctx).Model(&semesterModel{}).Where("id = ?", item.ID).Updates(map[string]interface{}{"academic_year": item.AcademicYear, "term": item.Term, "start_date": item.StartDate, "end_date": item.EndDate, "updated_at": gorm.Expr("now()")})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *SemesterRepository) Delete(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var model semesterModel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&model).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return domain.ErrNotFound
			}
			return err
		}
		// Soft delete does not trigger the foreign key, so check usage here.
		var used int64
		if err := tx.Model(&scheduleModel{}).Where("semester_id = ?", id).Count(&used).Error; err != nil {
			return err
		}
		if used > 0 {
			return domain.ErrConflict
		}
		return tx.Delete(&model).Error
	})
}

func semesterToDomain(model semesterModel) academicdomain.Semester {
	return academicdomain.Semester{ID: model.ID, AcademicYear: model.AcademicYear, Term: model.Term, StartDate: model.StartDate, EndDate: model.EndDate, CreatedAt: model.CreatedAt, UpdatedAt: model.UpdatedAt}
}

var _ academicdomain.SemesterRepository = (*SemesterRepository)(nil)
