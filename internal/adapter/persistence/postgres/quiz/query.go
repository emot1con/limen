package quiz

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	domain "limen/internal/domain"
	quizdomain "limen/internal/domain/quiz"

	"gorm.io/gorm"
)

type QueryRepository struct{ db *gorm.DB }

func NewQueryRepository(db *gorm.DB) *QueryRepository { return &QueryRepository{db: db} }

func (r *QueryRepository) ListQuizzes(ctx context.Context, filter quizdomain.QuizFilter, limit, offset int) ([]quizdomain.QuizSummary, int64, error) {
	query := r.db.WithContext(ctx).Table("quizzes q").Where("q.deleted_at IS NULL")
	if filter.SubjectID != "" {
		query = query.Where("q.subject_id = ?", filter.SubjectID)
	}
	if filter.ClassID != "" {
		query = query.Where("q.class_id = ?", filter.ClassID)
	}
	if filter.ExamType != "" {
		query = query.Where("q.exam_type = ?", string(filter.ExamType))
	}
	switch filter.Status {
	case quizdomain.QuizStatusDraft:
		query = query.Where("q.published_at IS NULL")
	case quizdomain.QuizStatusPublished:
		query = query.Where("q.published_at IS NOT NULL AND (q.start_time IS NULL OR now() < q.start_time)")
	case quizdomain.QuizStatusActive:
		query = query.Where("q.start_time IS NOT NULL AND q.start_time <= now() AND (q.end_time IS NULL OR now() <= q.end_time)")
	case quizdomain.QuizStatusEnded:
		query = query.Where("q.end_time IS NOT NULL AND now() > q.end_time")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []struct {
		ID             string
		Title          string
		SubjectID      string
		ClassID        *string
		Description    *string
		ExamType       string
		RemedialQuizID *string
		MaxScore       *float64
		KKM            *float64
	}
	if err := query.Select("q.id, q.title, q.subject_id, q.class_id, q.description, q.exam_type, q.remedial_quiz_id, q.max_score, q.kkm").Order("q.created_at DESC, q.id").Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]quizdomain.QuizSummary, len(rows))
	for i, v := range rows {
		out[i] = quizdomain.QuizSummary{ID: v.ID, Title: v.Title, SubjectID: v.SubjectID, ClassID: v.ClassID, Description: v.Description, ExamType: quizdomain.QuizExamType(v.ExamType), RemedialQuizID: v.RemedialQuizID, MaxScore: v.MaxScore, KKM: v.KKM}
	}
	return out, total, nil
}

func (r *QueryRepository) GetQuizDetail(ctx context.Context, quizID string) (quizdomain.QuizDetail, error) {
	var quiz struct {
		ID             string
		Title          string
		SubjectID      string
		ClassID        *string
		Description    *string
		ExamType       string
		RemedialQuizID *string
		PublishedAt    *time.Time
		StartTime      *time.Time
		EndTime        *time.Time
		MaxScore       *float64
		KKM            *float64
	}
	err := r.db.WithContext(ctx).Table("quizzes q").Select("q.id, q.title, q.subject_id, q.class_id, q.description, q.exam_type, q.remedial_quiz_id, q.published_at, q.start_time, q.end_time, q.max_score, q.kkm").Where("q.id = ? AND q.deleted_at IS NULL", quizID).Scan(&quiz).Error
	if err != nil {
		return quizdomain.QuizDetail{}, err
	}
	if quiz.ID == "" {
		return quizdomain.QuizDetail{}, domain.ErrNotFound
	}
	var rows []struct {
		QuestionID     string
		QuestionNumber int
		Type           string
		Body           string
		Options        []byte
	}
	err = r.db.WithContext(ctx).Table("quiz_questions qq").
		Select("qq.question_id, qq.question_number, qu.type, qu.body, qu.options").
		Joins("JOIN questions qu ON qu.id = qq.question_id").
		Where("qq.quiz_id = ?", quizID).
		Order("qq.question_number").
		Scan(&rows).Error
	if err != nil {
		return quizdomain.QuizDetail{}, err
	}
	questions := make([]quizdomain.QuizQuestionDetail, len(rows))
	for i, v := range rows {
		questions[i] = quizdomain.QuizQuestionDetail{
			ID:             v.QuestionNumber,
			BankQuestionID: v.QuestionID,
			QuestionNumber: v.QuestionNumber,
			Type:           quizdomain.QuestionType(v.Type),
			Question:       v.Body,
			Options:        decodeOptions(v.Options),
		}
	}
	return quizdomain.QuizDetail{ID: quiz.ID, Title: quiz.Title, SubjectID: quiz.SubjectID, ClassID: quiz.ClassID, Description: quiz.Description, ExamType: quizdomain.QuizExamType(quiz.ExamType), RemedialQuizID: quiz.RemedialQuizID, PublishedAt: quiz.PublishedAt, StartTime: quiz.StartTime, EndTime: quiz.EndTime, QuestionCount: len(questions), Questions: questions, MaxScore: quiz.MaxScore, KKM: quiz.KKM}, nil
}

func (r *QueryRepository) ListAttempts(ctx context.Context, filter quizdomain.AttemptFilter, limit, offset int) ([]quizdomain.Attempt, int64, error) {
	query := r.db.WithContext(ctx).Table("quiz_attempts a").
		Joins("JOIN quizzes q ON q.id = a.quiz_id").
		Joins("JOIN users u ON u.id = a.student_user_id").
		Where("a.deleted_at IS NULL")
	if filter.QuizID != "" {
		query = query.Where("a.quiz_id = ?", filter.QuizID)
	}
	if filter.StudentUserID != "" {
		query = query.Where("a.student_user_id = ?", filter.StudentUserID)
	}
	if filter.Status != "" {
		query = query.Where("a.status = ?", string(filter.Status))
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []struct {
		ID            string
		QuizID        string
		QuizTitle     string
		StudentUserID string
		StudentName   string
		StartedAt     time.Time
		SubmittedAt   *time.Time
		Status        string
		Score         *float64
		Lulus         bool
	}
	if err := query.Select("a.id, a.quiz_id, q.title AS quiz_title, a.student_user_id, u.full_name AS student_name, a.started_at, a.submitted_at, a.status, a.score, a.lulus").
		Order("a.started_at DESC, a.id").Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]quizdomain.Attempt, len(rows))
	for i, v := range rows {
		out[i] = quizdomain.Attempt{
			AttemptID:     v.ID,
			QuizID:        v.QuizID,
			QuizTitle:     v.QuizTitle,
			StudentUserID: v.StudentUserID,
			StudentName:   v.StudentName,
			StartedAt:     v.StartedAt,
			SubmittedAt:   v.SubmittedAt,
			Status:        quizdomain.QuizAttemptStatus(v.Status),
			Score:         v.Score,
			Lulus:         v.Lulus,
		}
	}
	return out, total, nil
}

func decodeOptions(raw []byte) []quizdomain.QuestionOption {
	if len(raw) == 0 {
		return nil
	}
	var parsed struct {
		Choices []json.RawMessage `json:"choices"`
	}
	var choices []json.RawMessage
	if err := json.Unmarshal(raw, &parsed); err == nil && len(parsed.Choices) > 0 {
		choices = parsed.Choices
	} else if err := json.Unmarshal(raw, &choices); err != nil || len(choices) == 0 {
		return nil
	}
	out := make([]quizdomain.QuestionOption, 0, len(choices))
	for i, choice := range choices {
		var item struct {
			ID    json.RawMessage `json:"id"`
			Label *string         `json:"label"`
			Text  *string         `json:"text"`
			Name  *string         `json:"name"`
		}
		label := ""
		if err := json.Unmarshal(choice, &item); err != nil {
			if err := json.Unmarshal(choice, &label); err != nil || label == "" {
				continue
			}
			out = append(out, quizdomain.QuestionOption{ID: decodeOptionID(nil, i), Label: label})
			continue
		}
		switch {
		case item.Label != nil:
			label = *item.Label
		case item.Text != nil:
			label = *item.Text
		case item.Name != nil:
			label = *item.Name
		default:
			var value string
			if err := json.Unmarshal(choice, &value); err != nil || value == "" {
				continue
			}
			label = value
		}
		out = append(out, quizdomain.QuestionOption{ID: decodeOptionID(item.ID, i), Label: label})
	}
	return out
}

func decodeOptionID(raw json.RawMessage, index int) string {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err == nil {
		switch item := value.(type) {
		case json.Number:
			return item.String()
		case string:
			if item != "" {
				return item
			}
		}
	}
	return string(rune('A' + index))
}

var _ quizdomain.QueryRepository = (*QueryRepository)(nil)
