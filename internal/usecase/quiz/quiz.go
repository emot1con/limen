package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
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
	quizzes     quizdomain.QuizRepository
	questions   quizdomain.QuestionRepository
	quizQs      quizdomain.QuizQuestionRepository
	attempts    quizdomain.QuizAttemptRepository
	answers     quizdomain.QuizAnswerRepository
	query       quizdomain.QueryRepository
	banks       quizdomain.QuestionBankRepository
	students    academicdomain.StudentRepository
	assignments academicdomain.TeachingAssignmentRepository
	subjects    academicdomain.SubjectRepository
	cache       cache.Cache
	ttl         time.Duration
	logger      *logrus.Logger
}

func NewUseCase(
	quizzes quizdomain.QuizRepository,
	questions quizdomain.QuestionRepository,
	quizQs quizdomain.QuizQuestionRepository,
	attempts quizdomain.QuizAttemptRepository,
	answers quizdomain.QuizAnswerRepository,
	query quizdomain.QueryRepository,
	banks quizdomain.QuestionBankRepository,
	students academicdomain.StudentRepository,
	assignments academicdomain.TeachingAssignmentRepository,
	subjects academicdomain.SubjectRepository,
	c cache.Cache,
	ttl time.Duration,
	logger *logrus.Logger,
) *UseCase {
	if logger == nil {
		logger = logrus.StandardLogger()
	}
	return &UseCase{quizzes: quizzes, questions: questions, quizQs: quizQs, attempts: attempts, answers: answers, query: query, banks: banks, students: students, assignments: assignments, subjects: subjects, cache: c, ttl: ttl, logger: logger}
}

type CreateQuizInput struct {
	SubjectID      string
	ClassID        *string
	OwnerID        string
	Roles          []string
	Title          string
	Description    *string
	ExamType       quizdomain.QuizExamType
	PublishedAt    *time.Time
	StartTime      *time.Time
	EndTime        *time.Time
	QuestionIDs    []string
	RemedialQuizID *string
	MaxScore       *float64
	KKM            *float64
}

type UpdateQuizInput struct {
	SubjectID      string
	ClassID        *string
	UserID         string
	Roles          []string
	Title          string
	Description    *string
	ExamType       quizdomain.QuizExamType
	PublishedAt    *time.Time
	StartTime      *time.Time
	EndTime        *time.Time
	QuestionIDs    []string
	RemedialQuizID *string
	MaxScore       *float64
	KKM            *float64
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
	if input.SubjectID == "" || input.OwnerID == "" || strings.TrimSpace(input.Title) == "" || !validExamType(input.ExamType) || !validKKM(input.KKM) {
		return quizdomain.QuizDetail{}, domain.ErrInvalid
	}
	if input.StartTime != nil && input.EndTime != nil && !input.StartTime.Before(*input.EndTime) {
		return quizdomain.QuizDetail{}, domain.ErrInvalid
	}
	maxScore, err := resolveMaxScore(input.ExamType, input.MaxScore, nil)
	if err != nil {
		return quizdomain.QuizDetail{}, err
	}
	if _, err := uc.subjects.FindByID(ctx, input.SubjectID); err != nil {
		uc.logError(err, "quiz_create_validate_subject", logrus.Fields{"subject_id": input.SubjectID})
		return quizdomain.QuizDetail{}, err
	}
	allowed, err := uc.canManageQuiz(ctx, input.OwnerID, input.Roles, input.SubjectID, input.ClassID)
	if err != nil {
		uc.logError(err, "quiz_create_authorize", logrus.Fields{"subject_id": input.SubjectID})
		return quizdomain.QuizDetail{}, err
	}
	if !allowed {
		return quizdomain.QuizDetail{}, domain.ErrForbidden
	}
	if err := uc.validateQuestionIDs(ctx, input.SubjectID, input.QuestionIDs); err != nil {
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
		MaxScore:       maxScore,
		KKM:            input.KKM,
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
	if input.SubjectID == "" || strings.TrimSpace(input.Title) == "" || !validExamType(input.ExamType) || !validKKM(input.KKM) {
		return quizdomain.QuizDetail{}, domain.ErrInvalid
	}
	if input.StartTime != nil && input.EndTime != nil && !input.StartTime.Before(*input.EndTime) {
		return quizdomain.QuizDetail{}, domain.ErrInvalid
	}
	if _, err := uc.subjects.FindByID(ctx, input.SubjectID); err != nil {
		uc.logError(err, "quiz_update_validate_subject", logrus.Fields{"subject_id": input.SubjectID})
		return quizdomain.QuizDetail{}, err
	}
	if err := uc.validateQuestionIDs(ctx, input.SubjectID, input.QuestionIDs); err != nil {
		uc.logError(err, "quiz_update_validate_questions", nil)
		return quizdomain.QuizDetail{}, err
	}
	quiz, err := uc.quizzes.FindByID(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_update_get", logrus.Fields{"quiz_id": quizID})
		return quizdomain.QuizDetail{}, err
	}
	allowed, err := uc.canManageQuiz(ctx, input.UserID, input.Roles, input.SubjectID, input.ClassID)
	if err != nil {
		uc.logError(err, "quiz_update_authorize", logrus.Fields{"quiz_id": quizID})
		return quizdomain.QuizDetail{}, err
	}
	if !allowed {
		return quizdomain.QuizDetail{}, domain.ErrForbidden
	}
	if err := uc.validateRemedialQuiz(ctx, input.SubjectID, input.ExamType, input.RemedialQuizID, quizID); err != nil {
		return quizdomain.QuizDetail{}, err
	}
	maxScore, err := resolveMaxScore(input.ExamType, input.MaxScore, quiz.MaxScore)
	if err != nil {
		return quizdomain.QuizDetail{}, err
	}
	previousMaxScore := quizMaxScore(quiz)
	previousKKM := quiz.KKM
	quiz.SubjectID = input.SubjectID
	quiz.ClassID = input.ClassID
	quiz.Title = strings.TrimSpace(input.Title)
	quiz.Description = input.Description
	quiz.ExamType = input.ExamType
	quiz.RemedialQuizID = input.RemedialQuizID
	quiz.PublishedAt = input.PublishedAt
	quiz.StartTime = input.StartTime
	quiz.EndTime = input.EndTime
	quiz.MaxScore = maxScore
	quiz.KKM = input.KKM
	// Rescale before saving: a failed run is then redone by retrying the request,
	// and it still sees the question set the students actually answered.
	if newMaxScore := quizMaxScore(quiz); newMaxScore != previousMaxScore || !equalKKM(previousKKM, quiz.KKM) {
		if err := uc.rescaleAttempts(ctx, quizID, newMaxScore, quiz.KKM); err != nil {
			uc.logError(err, "quiz_update_rescale", logrus.Fields{"quiz_id": quizID})
			return quizdomain.QuizDetail{}, err
		}
	}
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

func (uc *UseCase) DeleteQuiz(ctx context.Context, quizID, userID string, roles []string) error {
	quiz, err := uc.quizzes.FindByID(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_delete_get", logrus.Fields{"quiz_id": quizID})
		return err
	}
	if !hasRole(roles, "admin") && quiz.OwnerID != userID {
		allowed, err := uc.canManageQuiz(ctx, userID, roles, quiz.SubjectID, quiz.ClassID)
		if err != nil {
			uc.logError(err, "quiz_delete_authorize", logrus.Fields{"quiz_id": quizID})
			return err
		}
		if !allowed {
			return domain.ErrNotFound
		}
	}
	hasAttempts, err := uc.attempts.ExistsByQuizID(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_delete_attempts", logrus.Fields{"quiz_id": quizID})
		return err
	}
	if hasAttempts {
		return domain.ErrConflict
	}
	if err := uc.quizzes.Delete(ctx, quizID); err != nil {
		uc.logError(err, "quiz_delete", logrus.Fields{"quiz_id": quizID})
		return err
	}
	if uc.cache != nil {
		if _, err := uc.cache.BumpVersion(ctx, groupQuizzes); err != nil {
			uc.logger.WithError(err).Warn("cache invalidation failed")
		}
	}
	return nil
}

func (uc *UseCase) ListQuizzes(ctx context.Context, filter quizdomain.QuizFilter, userID string, roles []string, page, pageSize int) ([]quizdomain.QuizSummary, int64, error) {
	if studentOnly(roles) {
		student, err := uc.students.FindByUserID(ctx, userID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return []quizdomain.QuizSummary{}, 0, nil
			}
			uc.logError(err, "quiz_list_student", logrus.Fields{"user_id": userID})
			return nil, 0, err
		}
		if student.ClassID == nil {
			return []quizdomain.QuizSummary{}, 0, nil
		}
		filter.ClassID = *student.ClassID
	}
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

func (uc *UseCase) GetQuizDetail(ctx context.Context, quizID, attemptID, userID string, roles []string) (quizdomain.QuizDetail, error) {
	detail, err := uc.query.GetQuizDetail(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_detail", logrus.Fields{"quiz_id": quizID})
		return quizdomain.QuizDetail{}, err
	}
	if !studentOnly(roles) {
		return detail, nil
	}
	quiz, err := uc.quizzes.FindByID(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_detail_schedule", logrus.Fields{"quiz_id": quizID})
		return quizdomain.QuizDetail{}, err
	}
	if quizScheduleError(quiz, time.Now(), false) != nil {
		detail.Questions = nil
		return detail, nil
	}
	if attemptID == "" {
		detail.Questions = nil
		return detail, nil
	}
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_detail_attempt", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.QuizDetail{}, err
	}
	if attempt.QuizID != quizID || attempt.StudentUserID != userID {
		return quizdomain.QuizDetail{}, domain.ErrNotFound
	}
	return detail, nil
}

func (uc *UseCase) StartAttempt(ctx context.Context, quizID, studentUserID string) (quizdomain.Attempt, error) {
	quiz, err := uc.quizzes.FindByID(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_start_get", logrus.Fields{"quiz_id": quizID})
		return quizdomain.Attempt{}, err
	}
	if err := quizScheduleError(quiz, time.Now(), true); err != nil {
		return quizdomain.Attempt{}, err
	}
	existing, err := uc.attempts.ListByQuizAndStudent(ctx, quizID, studentUserID)
	if err != nil {
		uc.logError(err, "quiz_start_existing", logrus.Fields{"quiz_id": quizID})
		return quizdomain.Attempt{}, err
	}
	if len(existing) > 0 {
		return quizdomain.Attempt{}, domain.ErrAttemptAlreadyExists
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

func (uc *UseCase) SaveAnswer(ctx context.Context, attemptID, studentUserID string, questionNumber int, userAnswer json.RawMessage) (SaveAnswerResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_answer_get_attempt", logrus.Fields{"attempt_id": attemptID})
		return SaveAnswerResult{}, err
	}
	if attempt.StudentUserID != studentUserID {
		return SaveAnswerResult{}, domain.ErrNotFound
	}
	if attempt.Status != quizdomain.QuizAttemptStatusInProgress {
		return SaveAnswerResult{}, domain.ErrAttemptAlreadySubmitted
	}
	quiz, err := uc.quizzes.FindByID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_answer_get_quiz", logrus.Fields{"quiz_id": attempt.QuizID})
		return SaveAnswerResult{}, err
	}
	if err := quizScheduleError(quiz, time.Now(), false); err != nil {
		return SaveAnswerResult{}, err
	}
	qq, err := uc.quizQs.FindByNumber(ctx, attempt.QuizID, questionNumber)
	if err != nil {
		uc.logError(err, "quiz_answer_find_question", logrus.Fields{"quiz_id": attempt.QuizID, "question_number": questionNumber})
		return SaveAnswerResult{}, err
	}
	question, err := uc.questions.FindByIDIncludingDeleted(ctx, qq.QuestionID)
	if err != nil {
		uc.logError(err, "quiz_answer_find_question_details", logrus.Fields{"question_id": qq.QuestionID})
		return SaveAnswerResult{}, err
	}
	if !validUserAnswer(question, userAnswer) {
		return SaveAnswerResult{}, domain.ErrInvalid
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

func (uc *UseCase) SubmitAttempt(ctx context.Context, attemptID, studentUserID string) (quizdomain.AttemptResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_submit_get_attempt", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	if attempt.StudentUserID != studentUserID {
		return quizdomain.AttemptResult{}, domain.ErrNotFound
	}
	if attempt.Status != quizdomain.QuizAttemptStatusInProgress {
		return quizdomain.AttemptResult{}, domain.ErrAttemptAlreadySubmitted
	}
	quiz, err := uc.quizzes.FindByID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_submit_get_quiz", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	if err := quizScheduleError(quiz, time.Now(), false); err != nil {
		return quizdomain.AttemptResult{}, err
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
	var maxPoints float64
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
		points := questionPoints(question)
		maxPoints += points
		if manualGrade(question.Type) {
			answer.IsCorrect = nil
			answer.Score = nil
			essayPending = true
		} else {
			correct := gradeObjective(question.Type, question.AnswerKey, answer.Answer)
			score := 0.0
			if correct {
				score = points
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
	score := scaledScore(sum, maxPoints, quizMaxScore(quiz))
	now := time.Now()
	attempt.SubmittedAt = &now
	attempt.Score = &score
	attempt.Lulus = meetsKKM(score, quiz.KKM)
	if essayPending {
		attempt.Status = quizdomain.QuizAttemptStatusSubmitted
	} else {
		attempt.Status = quizdomain.QuizAttemptStatusGraded
	}
	if err := uc.attempts.Update(ctx, attempt); err != nil {
		uc.logError(err, "quiz_submit_update_attempt", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	answerList, err := uc.answers.ListByAttemptID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_submit_reload_answers", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	out := assembleResult(attemptView(attempt, quiz.Title), qqList, questionsByID, answerList)
	if quiz.ScoreReleasedAt == nil {
		maskUnreleased(&out)
	}
	return out, nil
}

func (uc *UseCase) RegradeAttempt(ctx context.Context, attemptID string) (quizdomain.AttemptResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_regrade_get_attempt", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	if attempt.Status == quizdomain.QuizAttemptStatusInProgress {
		return quizdomain.AttemptResult{}, domain.ErrConflict
	}
	quiz, err := uc.quizzes.FindByID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_regrade_get_quiz", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	qqList, err := uc.quizQs.ListByQuizID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_regrade_list_questions", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	questionsByID, err := uc.loadQuestions(ctx, qqList)
	if err != nil {
		uc.logError(err, "quiz_regrade_load_questions", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	answers, err := uc.answers.ListByAttemptID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_regrade_list_answers", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	for _, answer := range answers {
		question, ok := questionsByID[answer.QuestionID]
		if !ok {
			return quizdomain.AttemptResult{}, domain.ErrNotFound
		}
		if manualGrade(question.Type) {
			continue
		}
		correct := gradeObjective(question.Type, question.AnswerKey, answer.Answer)
		score := 0.0
		if correct {
			score = questionPoints(question)
		}
		answer.IsCorrect = &correct
		answer.Score = &score
		if err := uc.answers.Update(ctx, answer); err != nil {
			uc.logError(err, "quiz_regrade_update_answer", logrus.Fields{"answer_id": answer.ID})
			return quizdomain.AttemptResult{}, err
		}
	}
	if err := uc.recompute(ctx, attempt, quizMaxScore(quiz)); err != nil {
		uc.logError(err, "quiz_regrade_recompute", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	updated, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_regrade_reload_attempt", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	return uc.buildResult(ctx, updated)
}

func (uc *UseCase) ListAttempts(ctx context.Context, filter quizdomain.AttemptFilter, userID string, roles []string, page, pageSize int) ([]quizdomain.Attempt, int64, error) {
	if studentOnly(roles) {
		if filter.StudentUserID != "" && filter.StudentUserID != userID {
			return nil, 0, domain.ErrNotFound
		}
		filter.StudentUserID = userID
	} else if !hasRole(roles, "admin") {
		if filter.QuizID == "" {
			return nil, 0, domain.ErrForbidden
		}
		quiz, err := uc.quizzes.FindByID(ctx, filter.QuizID)
		if err != nil {
			uc.logError(err, "quiz_attempt_list_quiz", logrus.Fields{"quiz_id": filter.QuizID})
			return nil, 0, err
		}
		allowed, err := uc.canManageQuiz(ctx, userID, roles, quiz.SubjectID, quiz.ClassID)
		if err != nil {
			uc.logError(err, "quiz_attempt_list_authorize", logrus.Fields{"quiz_id": filter.QuizID})
			return nil, 0, err
		}
		if !allowed {
			return nil, 0, domain.ErrForbidden
		}
	}
	items, total, err := uc.query.ListAttempts(ctx, filter, pageSize, (page-1)*pageSize)
	if err != nil {
		uc.logError(err, "quiz_attempt_list", nil)
	}
	return items, total, err
}

func (uc *UseCase) GetAttempt(ctx context.Context, attemptID, userID string, roles []string) (quizdomain.AttemptResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_attempt_get", logrus.Fields{"attempt_id": attemptID})
		return quizdomain.AttemptResult{}, err
	}
	if studentOnly(roles) && attempt.StudentUserID != userID {
		return quizdomain.AttemptResult{}, domain.ErrNotFound
	}
	quiz, err := uc.quizzes.FindByID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_attempt_get_quiz", logrus.Fields{"quiz_id": attempt.QuizID})
		return quizdomain.AttemptResult{}, err
	}
	if !studentOnly(roles) {
		allowed, err := uc.canManageQuiz(ctx, userID, roles, quiz.SubjectID, quiz.ClassID)
		if err != nil {
			uc.logError(err, "quiz_attempt_authorize", logrus.Fields{"attempt_id": attemptID})
			return quizdomain.AttemptResult{}, err
		}
		if !allowed {
			return quizdomain.AttemptResult{}, domain.ErrForbidden
		}
	}
	result, err := uc.buildResult(ctx, attempt)
	if err != nil {
		return quizdomain.AttemptResult{}, err
	}
	if studentOnly(roles) && quiz.ScoreReleasedAt == nil {
		maskUnreleased(&result)
	}
	return result, nil
}

func maskUnreleased(result *quizdomain.AttemptResult) {
	result.Score = nil
	for i := range result.Answers {
		result.Answers[i].IsCorrect = nil
		result.Answers[i].Score = nil
		result.Answers[i].AnswerKey = nil
	}
}

func (uc *UseCase) ReleaseScores(ctx context.Context, quizID, userID string, roles []string) error {
	quiz, err := uc.quizzes.FindByID(ctx, quizID)
	if err != nil {
		uc.logError(err, "quiz_release_get", logrus.Fields{"quiz_id": quizID})
		return err
	}
	if !hasRole(roles, "admin") && quiz.OwnerID != userID {
		return domain.ErrNotFound
	}
	if quiz.ScoreReleasedAt == nil {
		now := time.Now()
		quiz.ScoreReleasedAt = &now
		if err := uc.quizzes.Update(ctx, quiz); err != nil {
			uc.logError(err, "quiz_release_update", logrus.Fields{"quiz_id": quizID})
			return err
		}
	}
	return nil
}

func (uc *UseCase) GradeAnswer(ctx context.Context, attemptID, answerID, graderID string, roles []string, input GradeInput) (GradeResult, error) {
	attempt, err := uc.attempts.FindByID(ctx, attemptID)
	if err != nil {
		uc.logError(err, "quiz_grade_get_attempt", logrus.Fields{"attempt_id": attemptID})
		return GradeResult{}, err
	}
	quiz, err := uc.quizzes.FindByID(ctx, attempt.QuizID)
	if err != nil {
		uc.logError(err, "quiz_grade_get_quiz", logrus.Fields{"quiz_id": attempt.QuizID})
		return GradeResult{}, err
	}
	allowed, err := uc.canManageQuiz(ctx, graderID, roles, quiz.SubjectID, quiz.ClassID)
	if err != nil {
		uc.logError(err, "quiz_grade_authorize", logrus.Fields{"attempt_id": attemptID})
		return GradeResult{}, err
	}
	if !allowed {
		return GradeResult{}, domain.ErrForbidden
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
	isCorrect, score, err := resolveGrade(question.Type, questionPoints(question), input)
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
	if err := uc.recompute(ctx, attempt, quizMaxScore(quiz)); err != nil {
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

func (uc *UseCase) validateQuestionIDs(ctx context.Context, subjectID string, ids []string) error {
	if len(ids) == 0 {
		return domain.ErrInvalid
	}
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
	bankIDs := make([]string, 0, len(questions))
	seen := make(map[string]struct{}, len(questions))
	for _, question := range questions {
		if _, ok := seen[question.BankID]; ok {
			continue
		}
		seen[question.BankID] = struct{}{}
		bankIDs = append(bankIDs, question.BankID)
	}
	banks, err := uc.banks.ListByIDs(ctx, bankIDs)
	if err != nil {
		return err
	}
	bankSubjects := make(map[string]string, len(banks))
	for _, bank := range banks {
		bankSubjects[bank.ID] = bank.SubjectID
	}
	for _, id := range bankIDs {
		bankSubject, ok := bankSubjects[id]
		if !ok {
			return domain.ErrNotFound
		}
		if bankSubject != subjectID {
			return domain.ErrInvalid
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
		if manualGrade(typeByQuestion[a.QuestionID]) && a.Score == nil {
			essayPending = true
		}
		answers = append(answers, quizdomain.AttemptAnswer{
			AnswerID:       a.ID,
			QuestionID:     numberByQuestion[a.QuestionID],
			QuestionNumber: numberByQuestion[a.QuestionID],
			Type:           typeByQuestion[a.QuestionID],
			UserAnswer:     a.Answer,
			IsCorrect:      a.IsCorrect,
			Score:          a.Score,
			Feedback:       a.Feedback,
			GradedBy:       a.GradedBy,
			GradedAt:       a.GradedAt,
			AnswerKey:      questionsByID[a.QuestionID].AnswerKey,
		})
	}
	sort.Slice(answers, func(i, j int) bool { return answers[i].QuestionID < answers[j].QuestionID })
	return quizdomain.AttemptResult{Attempt: attempt, EssayPending: essayPending, Answers: answers}
}

func (uc *UseCase) rescaleAttempts(ctx context.Context, quizID string, maxScore float64, kkms ...*float64) error {
	var kkm *float64
	if len(kkms) > 0 {
		kkm = kkms[0]
	}
	attempts, err := uc.attempts.ListByQuizID(ctx, quizID)
	if err != nil {
		return err
	}
	qqList, err := uc.quizQs.ListByQuizID(ctx, quizID)
	if err != nil {
		return err
	}
	questionsByID, err := uc.loadQuestions(ctx, qqList)
	if err != nil {
		return err
	}
	var maxPoints float64
	for _, qq := range qqList {
		maxPoints += questionPoints(questionsByID[qq.QuestionID])
	}
	for _, attempt := range attempts {
		if attempt.Status == quizdomain.QuizAttemptStatusInProgress {
			continue
		}
		if err := uc.recomputeLoaded(ctx, attempt, maxScore, maxPoints, kkm); err != nil {
			return err
		}
	}
	return nil
}

func (uc *UseCase) recompute(ctx context.Context, attempt quizdomain.QuizAttempt, maxScore float64) error {
	qqList, err := uc.quizQs.ListByQuizID(ctx, attempt.QuizID)
	if err != nil {
		return err
	}
	questionsByID, err := uc.loadQuestions(ctx, qqList)
	if err != nil {
		return err
	}
	var maxPoints float64
	for _, qq := range qqList {
		maxPoints += questionPoints(questionsByID[qq.QuestionID])
	}
	quiz, err := uc.quizzes.FindByID(ctx, attempt.QuizID)
	if err != nil {
		return err
	}
	return uc.recomputeLoaded(ctx, attempt, maxScore, maxPoints, quiz.KKM)
}

func (uc *UseCase) recomputeLoaded(ctx context.Context, attempt quizdomain.QuizAttempt, maxScore, maxPoints float64, kkm *float64) error {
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
	score := scaledScore(sum, maxPoints, maxScore)
	attempt.Score = &score
	attempt.Lulus = meetsKKM(score, kkm)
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

func hasRole(roles []string, role string) bool {
	for _, item := range roles {
		if item == role {
			return true
		}
	}
	return false
}

func studentOnly(roles []string) bool {
	return hasRole(roles, "siswa") && !hasRole(roles, "guru_mapel") && !hasRole(roles, "guru_wali") && !hasRole(roles, "guru_bk") && !hasRole(roles, "admin")
}

func (uc *UseCase) canManageQuiz(ctx context.Context, userID string, roles []string, subjectID string, classID *string) (bool, error) {
	if hasRole(roles, "admin") {
		return true, nil
	}
	if classID == nil || subjectID == "" {
		return false, nil
	}
	assignments, err := uc.assignments.ListByTeacherUserID(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, assignment := range assignments {
		if assignment.SubjectID == subjectID && assignment.ClassID == *classID {
			return true, nil
		}
	}
	return false, nil
}

func quizScheduleError(quiz quizdomain.Quiz, now time.Time, _ bool) error {
	if quiz.StartTime == nil || quiz.EndTime == nil {
		return domain.ErrQuizNotScheduled
	}
	if now.Before(*quiz.StartTime) {
		return domain.ErrQuizNotStarted
	}
	if !now.Before(*quiz.EndTime) {
		return domain.ErrQuizClosed
	}
	return nil
}

func attemptView(attempt quizdomain.QuizAttempt, quizTitle string) quizdomain.Attempt {
	return quizdomain.Attempt{
		AttemptID:     attempt.ID,
		QuizID:        attempt.QuizID,
		QuizTitle:     quizTitle,
		StudentUserID: attempt.StudentUserID,
		StartedAt:     attempt.StartedAt,
		SubmittedAt:   attempt.SubmittedAt,
		Status:        attempt.Status,
		Score:         attempt.Score,
		Lulus:         attempt.Lulus,
	}
}

func validKKM(kkm *float64) bool {
	return kkm == nil || (*kkm >= 0 && *kkm <= 100)
}

func meetsKKM(score float64, kkm *float64) bool {
	return kkm != nil && score >= *kkm
}

func equalKKM(left, right *float64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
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

func scaledScore(sum, total, maxScore float64) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(sum/total*(maxScore*100)) / 100
}

// quizMaxScore is the score a fully correct attempt gets. Only remedial quizzes can lower it.
func quizMaxScore(quiz quizdomain.Quiz) float64 {
	if quiz.ExamType == quizdomain.QuizExamTypeRemedial && quiz.MaxScore != nil {
		return *quiz.MaxScore
	}
	return fullScore
}

// resolveMaxScore returns the max score to store. current is kept when a remedial quiz is updated without one.
func resolveMaxScore(examType quizdomain.QuizExamType, requested, current *float64) (*float64, error) {
	if examType != quizdomain.QuizExamTypeRemedial {
		if requested != nil {
			return nil, domain.ErrInvalid
		}
		return nil, nil
	}
	if requested == nil {
		requested = current
	}
	if requested == nil {
		value := fullScore
		return &value, nil
	}
	if !(*requested > 0 && *requested <= fullScore) {
		return nil, domain.ErrInvalid
	}
	return requested, nil
}

func manualGrade(questionType quizdomain.QuestionType) bool {
	return questionType == quizdomain.QuestionTypeEssay || questionType == quizdomain.QuestionTypeImage
}

func questionPoints(question quizdomain.Question) float64 {
	if question.Points > 0 {
		return question.Points
	}
	return 1
}

func resolveGrade(questionType quizdomain.QuestionType, maxPoints float64, input GradeInput) (*bool, *float64, error) {
	if maxPoints <= 0 {
		maxPoints = 1
	}
	if !manualGrade(questionType) {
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
			score = maxPoints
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
			value = maxPoints
		}
		score = &value
	} else if *score < 0 || *score > maxPoints {
		return nil, nil, domain.ErrInvalid
	}
	isCorrect := input.IsCorrect
	if isCorrect == nil {
		correct := *score > 0
		isCorrect = &correct
	}
	return isCorrect, score, nil
}

func validUserAnswer(question quizdomain.Question, userAnswer json.RawMessage) bool {
	if len(userAnswer) == 0 || string(userAnswer) == "null" {
		return false
	}
	switch question.Type {
	case quizdomain.QuestionTypeMultipleChoice:
		var value string
		if json.Unmarshal(userAnswer, &value) != nil || value == "" {
			return false
		}
		return containsOptionID(question.Options, value)
	case quizdomain.QuestionTypeMultipleSelect:
		var values []string
		if json.Unmarshal(userAnswer, &values) != nil || len(values) == 0 {
			return false
		}
		seen := make(map[string]struct{}, len(values))
		for _, value := range values {
			if value == "" || !containsOptionID(question.Options, value) {
				return false
			}
			if _, exists := seen[value]; exists {
				return false
			}
			seen[value] = struct{}{}
		}
		return true
	case quizdomain.QuestionTypeTrueFalse:
		var value bool
		return json.Unmarshal(userAnswer, &value) == nil
	case quizdomain.QuestionTypeRange:
		decoder := json.NewDecoder(strings.NewReader(string(userAnswer)))
		decoder.UseNumber()
		var value any
		if decoder.Decode(&value) != nil {
			return false
		}
		_, ok := value.(json.Number)
		return ok
	case quizdomain.QuestionTypeEssay:
		var value string
		return json.Unmarshal(userAnswer, &value) == nil
	case quizdomain.QuestionTypeImage:
		var value string
		if json.Unmarshal(userAnswer, &value) != nil || strings.TrimSpace(value) == "" {
			return false
		}
		parsed, err := url.ParseRequestURI(value)
		return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
	default:
		return false
	}
}

func containsOptionID(raw json.RawMessage, id string) bool {
	var parsed struct {
		Choices []json.RawMessage `json:"choices"`
	}
	var choices []json.RawMessage
	if json.Unmarshal(raw, &parsed) == nil && len(parsed.Choices) > 0 {
		choices = parsed.Choices
	} else if json.Unmarshal(raw, &choices) != nil {
		return false
	}
	for _, choice := range choices {
		var item struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(choice, &item) != nil || len(item.ID) == 0 {
			continue
		}
		var optionID string
		if json.Unmarshal(item.ID, &optionID) == nil && optionID == id {
			return true
		}
		var number json.Number
		decoder := json.NewDecoder(strings.NewReader(string(item.ID)))
		decoder.UseNumber()
		if decoder.Decode(&number) == nil && number.String() == id {
			return true
		}
	}
	return false
}

func gradeObjective(questionType quizdomain.QuestionType, answerKey, userAnswer json.RawMessage) bool {
	if len(userAnswer) == 0 || string(userAnswer) == "null" {
		return false
	}
	switch questionType {
	case quizdomain.QuestionTypeMultipleChoice:
		correct, ok := answerKeyString(answerKey, "correctOption", "correct")
		var value string
		if !ok || json.Unmarshal(userAnswer, &value) != nil {
			return false
		}
		return correct != "" && correct == value
	case quizdomain.QuestionTypeMultipleSelect:
		correct, ok := answerKeyStrings(answerKey, "correctOptions", "correct")
		var value []string
		if !ok || json.Unmarshal(userAnswer, &value) != nil {
			return false
		}
		return sameSet(correct, value)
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

func answerKeyString(raw json.RawMessage, fields ...string) (string, bool) {
	var values map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return "", false
	}
	for _, field := range fields {
		item, ok := values[field]
		if !ok {
			continue
		}
		var value string
		if json.Unmarshal(item, &value) == nil && value != "" {
			return value, true
		}
	}
	return "", false
}

func answerKeyStrings(raw json.RawMessage, fields ...string) ([]string, bool) {
	var values map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil, false
	}
	for _, field := range fields {
		item, ok := values[field]
		if !ok {
			continue
		}
		var value []string
		if json.Unmarshal(item, &value) == nil {
			return value, true
		}
	}
	return nil, false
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
