package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"
	quizdomain "limen/internal/domain/quiz"
	"limen/internal/platform/cache"

	"github.com/sirupsen/logrus"
)

const (
	fullScore    = 100.0
	groupQuizzes = "quizzes"
)

type UseCase struct {
	quizzes   quizdomain.QuizRepository
	questions quizdomain.QuestionRepository
	quizQs    quizdomain.QuizQuestionRepository
	attempts  quizdomain.QuizAttemptRepository
	answers   quizdomain.QuizAnswerRepository
	query     quizdomain.QueryRepository
	subjects  academicdomain.SubjectRepository
	cache     cache.Cache
	ttl       time.Duration
	logger    *logrus.Logger
}

func NewUseCase(
	quizzes quizdomain.QuizRepository,
	questions quizdomain.QuestionRepository,
	quizQs quizdomain.QuizQuestionRepository,
	attempts quizdomain.QuizAttemptRepository,
	answers quizdomain.QuizAnswerRepository,
	query quizdomain.QueryRepository,
	subjects academicdomain.SubjectRepository,
	c cache.Cache,
	ttl time.Duration,
	logger *logrus.Logger,
) *UseCase {
	if logger == nil {
		logger = logrus.StandardLogger()
	}
	return &UseCase{quizzes: quizzes, questions: questions, quizQs: quizQs, attempts: attempts, answers: answers, query: query, subjects: subjects, cache: c, ttl: ttl, logger: logger}
}

type CreateQuizInput struct {
	SubjectID      string
	ClassID        *string
	OwnerID        string
	Title          string
	Description    *string
	ExamType       quizdomain.QuizExamType
	PublishedAt    *time.Time
	StartTime      *time.Time
	EndTime        *time.Time
	QuestionIDs    []string
	RemedialQuizID *string
}

type UpdateQuizInput struct {
	SubjectID      string
	ClassID        *string
	Title          string
	Description    *string
	ExamType       quizdomain.QuizExamType
	PublishedAt    *time.Time
	StartTime      *time.Time
	EndTime        *time.Time
	QuestionIDs    []string
	RemedialQuizID *string
}

type SaveAnswerResult struct {
	QuestionID  int
	UserAnswer  json.RawMessage
	IsCompleted bool
	UpdatedAt   time.Time
}

type GradeInput struct {
	IsCorrect *bool
	Score     *float64
	Feedback  *string
}

type GradeResult struct {
	AnswerID  string
	IsCorrect *bool
	Score     *float64
	GradedBy  string
	GradedAt  time.Time
}

func (uc *UseCase) CreateQuiz(ctx context.Context, input CreateQuizInput) (quizdomain.QuizDetail, error) {
	if input.SubjectID == "" || input.OwnerID == "" || strings.TrimSpace(input.Title) == "" || !validExamType(input.ExamType) {
		return quizdomain.QuizDetail{}, domain.ErrInvalid
	}
	if input.StartTime != nil && input.EndTime != nil && !input.StartTime.Before(*input.EndTime) {
		return quizdomain.QuizDetail{}, domain.ErrInvalid
	}
	if _, err := uc.subjects.FindByID(ctx, input.SubjectID); err != nil {
		uc.logError(err, "quiz_create_validate_subject", logrus.Fields{"subject_id": input.SubjectID})
		return quizdomain.QuizDetail{}, err
	}
	if err := uc.validateQuestionIDs(ctx, input.QuestionIDs); err != nil {
		uc.logError(err, "quiz_create_validate_questions", nil)
		return quizdomain.QuizDetail{}, err
	}
	if err := uc.validateRemedialQuiz(ctx, input.SubjectID, input.ExamType, input.RemedialQuizID, ""); err != nil {
		return quizdomain.QuizDetail{}, err
	}
	id, err := uc.quizzes.Create(ctx, quizdomain.Quiz{
		SubjectID:      input.SubjectID,
		ClassID:        input.ClassID,
		OwnerID:        input.OwnerID,
		Title:          strings.TrimSpace(input.Title),
		Description:    input.Description,
		ExamType:       input.ExamType,
		RemedialQuizID: input.RemedialQuizID,
		PublishedAt:    input.PublishedAt,
		StartTime:      input.StartTime,
		EndTime:        input.EndTime,
	})
	if err != nil {
		uc.logError(err, "quiz_create", nil)
		return quizdomain.QuizDetail{}, err
	}
	if err := uc.quizQs.Replace(ctx, id, input.QuestionIDs); err != nil {
		uc.logError(err, "quiz_create_add_questions", logrus.Fields{"quiz_id": id})
		return quizdomain.QuizDetail{}, err
	}

	if uc.cache != nil {
		if _, err := uc.cache.BumpVersion(ctx, groupQuizzes); err != nil {
			uc.logger.WithError(err).Warn("cache invalidation failed")
		}
	}

	detail, err := uc.query.GetQuizDetail(ctx, id)
	if err != nil {
		uc.logError(err, "quiz_create_get_detail", logrus.Fields{"quiz_id": id})
	}
	return detail, err
}

func (uc *UseCase) UpdateQuiz(ctx context.Context, quizID string, input UpdateQuizInput) (quizdomain.QuizDetail, error) {
	if input.SubjectID == "" || strings.TrimSpace(input.Title) == "" || !validExamType(input.ExamType) {
		return quizdomain.QuizDetail{}, domain.ErrInvalid
	}
	if input.StartTime != nil && input.EndTime != nil && !input.StartTime.Before(*input.EndTime) {
		return quizdomain.QuizDetail{}, domain.ErrInvalid
	}
	if _, err := uc.subjects.FindByID(ctx, input.SubjectID); err != nil {
		uc.logError(err, "quiz_update_validate_subject", logrus.Fields{"subject_id": input.SubjectID})
		return quizdomain.QuizDetail{}, err
	}
	if err := uc.validateQuestionIDs(ctx, input.QuestionIDs); err != nil {
		uc.logError(err, "quiz_update_validate_questions", nil)
		return quizdomain.QuizDetail{}, err
	}
	quiz, err := uc.quizzes.FindByID(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_update_get", logrus.Fields{"quiz_id": quizID})
		return quizdomain.QuizDetail{}, err
	}
	if err := uc.validateRemedialQuiz(ctx, input.SubjectID, input.ExamType, input.RemedialQuizID, quizID); err != nil {
		return quizdomain.QuizDetail{}, err
	}
	quiz.SubjectID = input.SubjectID
	quiz.ClassID = input.ClassID
	quiz.Title = strings.TrimSpace(input.Title)
	quiz.Description = input.Description
	quiz.ExamType = input.ExamType
	quiz.RemedialQuizID = input.RemedialQuizID
	quiz.PublishedAt = input.PublishedAt
	quiz.StartTime = input.StartTime
	quiz.EndTime = input.EndTime
	if err := uc.quizzes.Update(ctx, quiz); err != nil {
		uc.logError(err, "quiz_update", logrus.Fields{"quiz_id": quizID})
		return quizdomain.QuizDetail{}, err
	}
	if err := uc.quizQs.Replace(ctx, quizID, input.QuestionIDs); err != nil {
		uc.logError(err, "quiz_update_replace_questions", logrus.Fields{"quiz_id": quizID})
		return quizdomain.QuizDetail{}, err
	}
	if uc.cache != nil {
		if _, err := uc.cache.BumpVersion(ctx, groupQuizzes); err != nil {
			uc.logger.WithError(err).Warn("cache invalidation failed")
		}
	}
	detail, err := uc.query.GetQuizDetail(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_update_get_detail", logrus.Fields{"quiz_id": quizID})
	}
	return detail, err
}

func (uc *UseCase) ListQuizzes(ctx context.Context, filter quizdomain.QuizFilter, page, pageSize int) ([]quizdomain.QuizSummary, int64, error) {
	if uc.cache != nil {
		ver, _ := uc.cache.GetVersion(ctx, groupQuizzes)
		params := fmt.Sprintf("subject=%s&class=%s&status=%s&examType=%s&page=%d&pageSize=%d", filter.SubjectID, filter.ClassID, filter.Status, filter.ExamType, page, pageSize)
		key := cache.KeyWithHash(groupQuizzes, ver, params)

		var cached struct {
			Items []quizdomain.QuizSummary
			Total int64
		}
		if hit, err := uc.cache.Get(ctx, key, &cached); err == nil && hit {
			return cached.Items, cached.Total, nil
		}
	}

	items, total, err := uc.query.ListQuizzes(ctx, filter, pageSize, (page-1)*pageSize)
	if err != nil {
		uc.logError(err, "quiz_list", nil)
		return items, total, err
	}

	if uc.cache != nil {
		ver, _ := uc.cache.GetVersion(ctx, groupQuizzes)
		params := fmt.Sprintf("subject=%s&class=%s&status=%s&examType=%s&page=%d&pageSize=%d", filter.SubjectID, filter.ClassID, filter.Status, filter.ExamType, page, pageSize)
		key := cache.KeyWithHash(groupQuizzes, ver, params)
		_ = uc.cache.Set(ctx, key, struct {
			Items []quizdomain.QuizSummary
			Total int64
		}{items, total}, uc.ttl)
	}

	return items, total, nil
}

func (uc *UseCase) GetQuizDetail(ctx context.Context, quizID, attemptID string) (quizdomain.QuizDetail, error) {
	detail, err := uc.query.GetQuizDetail(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_detail", logrus.Fields{"quiz_id": quizID})
		return quizdomain.QuizDetail{}, err
	}
	if attemptID != "" {
		attempt, err := uc.attempts.FindByID(ctx, attemptID)
		if err != nil {
			uc.logError(err, "quiz_detail_attempt", logrus.Fields{"attempt_id": attemptID})
			return quizdomain.QuizDetail{}, err
		}
		if attempt.QuizID != quizID {
			return quizdomain.QuizDetail{}, domain.ErrNotFound
		}
	}
	return detail, nil
}

func (uc *UseCase) StartAttempt(ctx context.Context, quizID, studentUserID string) (quizdomain.Attempt, error) {
	quiz, err := uc.quizzes.FindByID(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_start_get", logrus.Fields{"quiz_id": quizID})
		return quizdomain.Attempt{}, err
	}
	if _, err := uc.attempts.FindActive(ctx, quizID, studentUserID); err == nil {
		return quizdomain.Attempt{}, domain.ErrConflict
	} else if !errors.Is(err, domain.ErrNotFound) {
		uc.logError(err, "quiz_start_active", logrus.Fields{"quiz_id": quizID})
		return quizdomain.Attempt{}, err
	}
	now := time.Now()
	id, err := uc.attempts.Create(ctx, quizdomain.QuizAttempt{
		QuizID:        quizID,
		StudentUserID: studentUserID,
		StartedAt:     now,
		Status:        quizdomain.QuizAttemptStatusInProgress,
	})
	if err != nil {
		uc.logError(err, "quiz_start_create", logrus.Fields{"quiz_id": quizID})
		return quizdomain.Attempt{}, err
	}
	attempt, err := uc.attempts.FindByID(ctx, id)
	if err != nil {
		uc.logError(err, "quiz_start_fetch", logrus.Fields{"attempt_id": id})
		return quizdomain.Attempt{}, err
	}
	return attemptView(attempt, quiz.Title), nil
}

func (uc *UseCase) SaveAnswer(ctx context.Context, attemptID string, questionNumber int, userAnswer json.RawMessage) (SaveAnswerResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_answer_get_attempt", logrus.Fields{"attempt_id": attemptID})
		return SaveAnswerResult{}, err
	}
	if attempt.Status != quizdomain.QuizAttemptStatusInProgress {
		return SaveAnswerResult{}, domain.ErrConflict
	}
	qq, err := uc.quizQs.FindByNumber(ctx, attempt.QuizID, questionNumber)
	if err != nil {
		uc.logError(err, "quiz_answer_find_question", logrus.Fields{"quiz_id": attempt.QuizID, "question_number": questionNumber})
		return SaveAnswerResult{}, err
	}
	if err := uc.answers.Upsert(ctx, quizdomain.QuizAnswer{AttemptID: attemptID, QuestionID: qq.QuestionID, Answer: userAnswer}); err != nil {
		uc.logError(err, "quiz_answer_upsert", logrus.Fields{"attempt_id": attemptID})
		return SaveAnswerResult{}, err
	}
	saved, err := uc.answers.FindByAttemptAndQuestion(ctx, attemptID, qq.QuestionID)
	if err != nil {
		uc.logError(err, "quiz_answer_fetch", logrus.Fields{"attempt_id": attemptID})
		return SaveAnswerResult{}, err
	}
	total, answered, err := uc.progress(ctx, attempt.QuizID, attemptID)
	if err != nil {
		uc.logError(err, "quiz_answer_progress", logrus.Fields{"attempt_id": attemptID})
		return SaveAnswerResult{}, err
	}
	return SaveAnswerResult{QuestionID: questionNumber, UserAnswer: saved.Answer, IsCompleted: total > 0 && answered >= total, UpdatedAt: saved.UpdatedAt}, nil
}

func (uc *UseCase) SubmitAttempt(ctx context.Context, attemptID string) (quizdomain.AttemptResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_submit_get_attempt", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	if attempt.Status != quizdomain.QuizAttemptStatusInProgress {
		return quizdomain.AttemptResult{}, domain.ErrConflict
	}
	qqList, err := uc.quizQs.ListByQuizID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_submit_list_questions", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	questionsByID, err := uc.loadQuestions(ctx, qqList)
	if err != nil {
		uc.logError(err, "quiz_submit_load_questions", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	existing, err := uc.answers.ListByAttemptID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_submit_list_answers", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	byQuestion := make(map[string]quizdomain.QuizAnswer, len(existing))
	for _, a := range existing {
		byQuestion[a.QuestionID] = a
	}
	var sum float64
	essayPending := false
	for _, qq := range qqList {
		question, ok := questionsByID[qq.QuestionID]
		if !ok {
			return quizdomain.AttemptResult{}, domain.ErrNotFound
		}
		answer, ok := byQuestion[qq.QuestionID]
		if !ok {
			answer = quizdomain.QuizAnswer{AttemptID: attemptID, QuestionID: qq.QuestionID}
		}
		if question.Type == quizdomain.QuestionTypeEssay {
			answer.IsCorrect = nil
			answer.Score = nil
			essayPending = true
		} else {
			correct := gradeObjective(question.Type, question.AnswerKey, answer.Answer)
			score := 0.0
			if correct {
				score = fullScore
			}
			answer.IsCorrect = &correct
			answer.Score = &score
			sum += score
		}
		if err := uc.answers.Upsert(ctx, answer); err != nil {
			uc.logError(err, "quiz_submit_upsert_answer", logrus.Fields{"attempt_id": attemptID})
			return quizdomain.AttemptResult{}, err
		}
	}
	score := percentage(sum, len(qqList))
	now := time.Now()
	attempt.SubmittedAt = &now
	attempt.Score = &score
	if essayPending {
		attempt.Status = quizdomain.QuizAttemptStatusSubmitted
	} else {
		attempt.Status = quizdomain.QuizAttemptStatusGraded
	}
	if err := uc.attempts.Update(ctx, attempt); err != nil {
		uc.logError(err, "quiz_submit_update_attempt", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	quiz, err := uc.quizzes.FindByID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_submit_get_quiz", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	answerList, err := uc.answers.ListByAttemptID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_submit_reload_answers", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	return assembleResult(attemptView(attempt, quiz.Title), qqList, questionsByID, answerList), nil
}

func (uc *UseCase) ListAttempts(ctx context.Context, filter quizdomain.AttemptFilter, page, pageSize int) ([]quizdomain.Attempt, int64, error) {
	items, total, err := uc.query.ListAttempts(ctx, filter, pageSize, (page-1)*pageSize)
	if err != nil {
		uc.logError(err, "quiz_attempt_list", nil)
	}
	return items, total, err
}

func (uc *UseCase) GetAttempt(ctx context.Context, attemptID string) (quizdomain.AttemptResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_attempt_get", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	return uc.buildResult(ctx, attempt)
}

func (uc *UseCase) GradeAnswer(ctx context.Context, attemptID, answerID, graderID string, input GradeInput) (GradeResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_grade_get_attempt", logrus.Fields{"attempt_id": attemptID})
		return GradeResult{}, err
	}
	answer, err := uc.answers.FindByID(ctx, answerID)
	if err != nil {
		uc.logError(err, "quiz_grade_get_answer", logrus.Fields{"answer_id": answerID})
		return GradeResult{}, err
	}
	if answer.AttemptID != attemptID {
		return GradeResult{}, domain.ErrNotFound
	}
	question, err := uc.questions.FindByIDIncludingDeleted(ctx, answer.QuestionID)
	if err != nil {
		uc.logError(err, "quiz_grade_get_question", logrus.Fields{"question_id": answer.QuestionID})
		return GradeResult{}, err
	}
	isCorrect, score, err := resolveGrade(question.Type, input)
	if err != nil {
		return GradeResult{}, err
	}
	now := time.Now()
	answer.IsCorrect = isCorrect
	answer.Score = score
	answer.Feedback = input.Feedback
	answer.GradedBy = &graderID
	answer.GradedAt = &now
	if err := uc.answers.Update(ctx, answer); err != nil {
		uc.logError(err, "quiz_grade_update_answer", logrus.Fields{"answer_id": answerID})
		return GradeResult{}, err
	}
	if err := uc.recompute(ctx, attempt); err != nil {
		uc.logError(err, "quiz_grade_recompute", logrus.Fields{"attempt_id": attemptID})
		return GradeResult{}, err
	}
	return GradeResult{AnswerID: answer.ID, IsCorrect: answer.IsCorrect, Score: answer.Score, GradedBy: graderID, GradedAt: now}, nil
}

func (uc *UseCase) buildResult(ctx context.Context, attempt quizdomain.QuizAttempt) (quizdomain.AttemptResult, error) {
	quiz, err := uc.quizzes.FindByID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_result_get_quiz", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	qqList, err := uc.quizQs.ListByQuizID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_result_list_questions", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	questionsByID, err := uc.loadQuestions(ctx, qqList)
	if err != nil {
		uc.logError(err, "quiz_result_load_questions", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	answerList, err := uc.answers.ListByAttemptID(ctx, attempt.ID)
	if err != nil {
		uc.logError(err, "quiz_result_list_answers", logrus.Fields{"attempt_id": attempt.ID})
		return quizdomain.AttemptResult{}, err
	}
	return assembleResult(attemptView(attempt, quiz.Title), qqList, questionsByID, answerList), nil
}

func (uc *UseCase) validateQuestionIDs(ctx context.Context, ids []string) error {
	questions, err := uc.questions.ListByIDs(ctx, ids)
	if err != nil {
		return err
	}
	found := make(map[string]struct{}, len(questions))
	for _, question := range questions {
		found[question.ID] = struct{}{}
	}
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			return domain.ErrNotFound
		}
	}
	return nil
}

func (uc *UseCase) loadQuestions(ctx context.Context, qqList []quizdomain.QuizQuestion) (map[string]quizdomain.Question, error) {
	ids := make([]string, len(qqList))
	for i, qq := range qqList {
		ids[i] = qq.QuestionID
	}
	questions, err := uc.questions.ListByIDsIncludingDeleted(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]quizdomain.Question, len(questions))
	for _, question := range questions {
		out[question.ID] = question
	}
	return out, nil
}

func assembleResult(attempt quizdomain.Attempt, qqList []quizdomain.QuizQuestion, questionsByID map[string]quizdomain.Question, answerList []quizdomain.QuizAnswer) quizdomain.AttemptResult {
	numberByQuestion := make(map[string]int, len(qqList))
	typeByQuestion := make(map[string]quizdomain.QuestionType, len(qqList))
	for _, qq := range qqList {
		numberByQuestion[qq.QuestionID] = qq.QuestionNumber
		typeByQuestion[qq.QuestionID] = questionsByID[qq.QuestionID].Type
	}
	answers := make([]quizdomain.AttemptAnswer, 0, len(answerList))
	essayPending := false
	for _, a := range answerList {
		if typeByQuestion[a.QuestionID] == quizdomain.QuestionTypeEssay && a.Score == nil {
			essayPending = true
		}
		answers = append(answers, quizdomain.AttemptAnswer{
			AnswerID:   a.ID,
			QuestionID: numberByQuestion[a.QuestionID],
			UserAnswer: a.Answer,
			IsCorrect:  a.IsCorrect,
		})
	}
	sort.Slice(answers, func(i, j int) bool { return answers[i].QuestionID < answers[j].QuestionID })
	return quizdomain.AttemptResult{Attempt: attempt, EssayPending: essayPending, Answers: answers}
}

func (uc *UseCase) recompute(ctx context.Context, attempt quizdomain.QuizAttempt) error {
	total, err := uc.quizQs.CountByQuizID(ctx, attempt.QuizID)
	if err != nil {
		return err
	}
	answerList, err := uc.answers.ListByAttemptID(ctx, attempt.ID)
	if err != nil {
		return err
	}
	var sum float64
	essayPending := false
	for _, a := range answerList {
		if a.Score != nil {
			sum += *a.Score
		} else {
			essayPending = true
		}
	}
	score := percentage(sum, int(total))
	attempt.Score = &score
	if essayPending || attempt.SubmittedAt == nil {
		attempt.Status = quizdomain.QuizAttemptStatusSubmitted
	} else {
		attempt.Status = quizdomain.QuizAttemptStatusGraded
	}
	return uc.attempts.Update(ctx, attempt)
}

func (uc *UseCase) progress(ctx context.Context, quizID, attemptID string) (int, int, error) {
	total, err := uc.quizQs.CountByQuizID(ctx, quizID)
	if err != nil {
		return 0, 0, err
	}
	answered, err := uc.answers.CountByAttemptID(ctx, attemptID)
	if err != nil {
		return 0, 0, err
	}
	return int(total), int(answered), nil
}

func attemptView(attempt quizdomain.QuizAttempt, quizTitle string) quizdomain.Attempt {
	return quizdomain.Attempt{
		AttemptID:   attempt.ID,
		QuizID:      attempt.QuizID,
		QuizTitle:   quizTitle,
		StartedAt:   attempt.StartedAt,
		SubmittedAt: attempt.SubmittedAt,
		Status:      attempt.Status,
		Score:       attempt.Score,
	}
}

func validExamType(examType quizdomain.QuizExamType) bool {
	switch examType {
	case quizdomain.QuizExamTypePractice, quizdomain.QuizExamTypeDailyTest, quizdomain.QuizExamTypeMidterm, quizdomain.QuizExamTypeFinal, quizdomain.QuizExamTypeRemedial:
		return true
	default:
		return false
	}
}

func (uc *UseCase) validateRemedialQuiz(ctx context.Context, subjectID string, examType quizdomain.QuizExamType, remedialQuizID *string, quizID string) error {
	if remedialQuizID == nil {
		return nil
	}
	if *remedialQuizID == quizID || (examType != quizdomain.QuizExamTypeMidterm && examType != quizdomain.QuizExamTypeFinal) {
		return domain.ErrInvalid
	}
	remedial, err := uc.quizzes.FindByID(ctx, *remedialQuizID)
	if err != nil {
		return err
	}
	if remedial.ExamType != quizdomain.QuizExamTypeRemedial || remedial.SubjectID != subjectID {
		return domain.ErrInvalid
	}
	return nil
}

func percentage(sum float64, total int) float64 {
	if total == 0 {
		return 0
	}
	return math.Round(sum/float64(total)*100) / 100
}

func resolveGrade(questionType quizdomain.QuestionType, input GradeInput) (*bool, *float64, error) {
	if questionType != quizdomain.QuestionTypeEssay {
		isCorrect := input.IsCorrect
		if isCorrect == nil {
			if input.Score == nil {
				return nil, nil, domain.ErrInvalid
			}
			correct := *input.Score > 0
			isCorrect = &correct
		}
		score := 0.0
		if *isCorrect {
			score = fullScore
		}
		return isCorrect, &score, nil
	}
	score := input.Score
	if score == nil {
		if input.IsCorrect == nil {
			return nil, nil, domain.ErrInvalid
		}
		value := 0.0
		if *input.IsCorrect {
			value = fullScore
		}
		score = &value
	} else if *score < 0 || *score > fullScore {
		return nil, nil, domain.ErrInvalid
	}
	isCorrect := input.IsCorrect
	if isCorrect == nil {
		correct := *score > 0
		isCorrect = &correct
	}
	return isCorrect, score, nil
}

func gradeObjective(questionType quizdomain.QuestionType, answerKey, userAnswer json.RawMessage) bool {
	if len(userAnswer) == 0 || string(userAnswer) == "null" {
		return false
	}
	switch questionType {
	case quizdomain.QuestionTypeMultipleChoice:
		var key struct {
			Correct string `json:"correct"`
		}
		var value string
		if json.Unmarshal(answerKey, &key) != nil || json.Unmarshal(userAnswer, &value) != nil {
			return false
		}
		return key.Correct != "" && key.Correct == value
	case quizdomain.QuestionTypeMultipleSelect:
		var key struct {
			Correct []string `json:"correct"`
		}
		var value []string
		if json.Unmarshal(answerKey, &key) != nil || json.Unmarshal(userAnswer, &value) != nil {
			return false
		}
		return sameSet(key.Correct, value)
	case quizdomain.QuestionTypeTrueFalse:
		var key struct {
			Correct bool `json:"correct"`
		}
		var value bool
		if json.Unmarshal(answerKey, &key) != nil || json.Unmarshal(userAnswer, &value) != nil {
			return false
		}
		return key.Correct == value
	case quizdomain.QuestionTypeRange:
		var key struct {
			Min *float64 `json:"min"`
			Max *float64 `json:"max"`
		}
		var value float64
		if json.Unmarshal(answerKey, &key) != nil || json.Unmarshal(userAnswer, &value) != nil {
			return false
		}
		if key.Min != nil && value < *key.Min {
			return false
		}
		if key.Max != nil && value > *key.Max {
			return false
		}
		return key.Min != nil || key.Max != nil
	default:
		return false
	}
}

func sameSet(expected, actual []string) bool {
	if len(expected) != len(actual) {
		return false
	}
	counts := make(map[string]int, len(expected))
	for _, v := range expected {
		counts[v]++
	}
	for _, v := range actual {
		counts[v]--
		if counts[v] < 0 {
			return false
		}
	}
	return true
}

func (uc *UseCase) logError(err error, operation string, fields logrus.Fields) {
	if err == nil || err == domain.ErrInvalid || err == domain.ErrNotFound || err == domain.ErrAlreadyExists || err == domain.ErrConflict {
		return
	}
	entry := uc.logger.WithError(err).WithField("operation", operation)
	if fields != nil {
		entry = entry.WithFields(fields)
	}
	entry.Error("usecase failed")
}
