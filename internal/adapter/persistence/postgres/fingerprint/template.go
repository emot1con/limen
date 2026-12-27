package fingerprint

import (
	"context"

	"gorm.io/gorm"

	"limen/internal/domain"
	fingerprintdomain "limen/internal/domain/fingerprint"
)

type TemplateRepository struct{ db *gorm.DB }

func NewTemplateRepository(db *gorm.DB) *TemplateRepository { return &TemplateRepository{db: db} }

func (r *TemplateRepository) ListByUserID(ctx context.Context, userID string) ([]fingerprintdomain.TemplateInfo, error) {
	var items []fingerprintdomain.TemplateInfo
	err := r.db.WithContext(ctx).Raw(`SELECT t.id, t.created_at FROM fingerprint_templates t
		JOIN fingerprint_subjects s ON s.id = t.subject_id WHERE s.user_id = ? ORDER BY t.created_at, t.id`, userID).Scan(&items).Error
	return items, err
}

func (r *TemplateRepository) Delete(ctx context.Context, id int64) error {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM fingerprint_templates WHERE id = ?`, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

var _ fingerprintdomain.TemplateRepository = (*TemplateRepository)(nil)
