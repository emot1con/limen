package quiz

import (
	"context"
	"errors"
	"time"

	domain "limen/internal/domain"
	quizdomain "limen/internal/domain/quiz"

	"gorm.io/gorm"
)

type questionModel struct {
	ID        string         `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	BankID    string         `gorm:"column:bank_id"`
	Type      string         `gorm:"column:type"`
	Body      string         `gorm:"column:body"`
	Points    float64        `gorm:"column:points"`
	Options   []byte         `gorm:"column:options;type:jsonb"`
	AnswerKey []byte         `gorm:"column:answer_key;type:jsonb"`
	CreatedAt time.Time      `gorm:"column:created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index"`
}

func (questionModel) TableName() string {
	return "questions"
}

type QuestionRepository struct {
	db *gorm.DB
}

func NewQuestionRepository(db *gorm.DB) *QuestionRepository {
	return &QuestionRepository{db: db}
}

func (r *QuestionRepository) Create(ctx context.Context, question quizdomain.Question) (string, error) {
	model := questionModel{
		ID:        question.ID,
		BankID:    question.BankID,
		Type:      string(question.Type),
		Body:      question.Body,
		Points:    question.Points,
		Options:   question.Options,
		AnswerKey: question.AnswerKey,
	}
	if err := r.db.WithContext(ctx).Create(&model).Error; err != nil {
		return "", err
	}
	return model.ID, nil
}

func (r *QuestionRepository) FindByID(ctx context.Context, id string) (quizdomain.Question, error) {
	var model questionModel
	err := r.db.WithContext(ctx).First(&model, "id = ?", id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return quizdomain.Question{}, domain.ErrNotFound
		}
		return quizdomain.Question{}, err
	}
	return r.toDomain(model), nil
}

func (r *QuestionRepository) FindByIDIncludingDeleted(ctx context.Context, id string) (quizdomain.Question, error) {
	var model questionModel
	err := r.db.WithContext(ctx).Unscoped().First(&model, "id = ?", id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return quizdomain.Question{}, domain.ErrNotFound
		}
		return quizdomain.Question{}, err
	}
	return r.toDomain(model), nil
}

func (r *QuestionRepository) ListByIDs(ctx context.Context, ids []string) ([]quizdomain.Question, error) {
	return r.listByIDs(ctx, ids, false)
}

func (r *QuestionRepository) ListByIDsIncludingDeleted(ctx context.Context, ids []string) ([]quizdomain.Question, error) {
	return r.listByIDs(ctx, ids, true)
}

func (r *QuestionRepository) listByIDs(ctx context.Context, ids []string, includingDeleted bool) ([]quizdomain.Question, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var models []questionModel
	query := r.db.WithContext(ctx)
	if includingDeleted {
		query = query.Unscoped()
	}
	if err := query.Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, err
	}
	questions := make([]quizdomain.Question, len(models))
	for i, model := range models {
		questions[i] = r.toDomain(model)
	}
	return questions, nil
}

func (r *QuestionRepository) List(ctx context.Context, bankID string, limit, offset int) ([]quizdomain.Question, int64, error) {
	query := r.db.WithContext(ctx).Model(&questionModel{}).Where("bank_id = ?", bankID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var models []questionModel
	err := query.Order("created_at, id").Limit(limit).Offset(offset).Find(&models).Error
	if err != nil {
		return nil, 0, err
	}
	questions := make([]quizdomain.Question, len(models))
	for i, model := range models {
		questions[i] = r.toDomain(model)
	}
	return questions, total, nil
}

func (r *QuestionRepository) Update(ctx context.Context, question quizdomain.Question) error {
	result := r.db.WithContext(ctx).Model(&questionModel{}).Where("id = ?", question.ID).Updates(map[string]interface{}{
		"bank_id":    question.BankID,
		"type":       string(question.Type),
		"body":       question.Body,
		"points":     question.Points,
		"options":    nullBytes(question.Options),
		"answer_key": nullBytes(question.AnswerKey),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *QuestionRepository) Delete(ctx context.Context, id string) error {
	result := r.db.WithContext(ctx).Delete(&questionModel{}, "id = ?", id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *QuestionRepository) IsUsedByQuizWithAttempts(ctx context.Context, questionID string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Table("quiz_questions qq").
		Joins("JOIN quiz_attempts a ON a.quiz_id = qq.quiz_id AND a.deleted_at IS NULL").
		Where("qq.question_id = ?", questionID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *QuestionRepository) toDomain(model questionModel) quizdomain.Question {
	return quizdomain.Question{
		ID:        model.ID,
		BankID:    model.BankID,
		Type:      quizdomain.QuestionType(model.Type),
		Body:      model.Body,
		Points:    model.Points,
		Options:   model.Options,
		AnswerKey: model.AnswerKey,
		CreatedAt: model.CreatedAt,
		UpdatedAt: model.UpdatedAt,
	}
}

func nullBytes(value []byte) interface{} {
	if len(value) == 0 {
		return nil
	}
	return value
}

var _ quizdomain.QuestionRepository = (*QuestionRepository)(nil)
