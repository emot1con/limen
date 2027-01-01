package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"
	quizdomain "limen/internal/domain/quiz"
	"limen/internal/platform/cache"
)

type quizRepoMock struct {
	quizzes   map[string]quizdomain.Quiz
	next      int
	createErr error
	updateErr error
	deleteErr error
}

func (m *quizRepoMock) Create(_ context.Context, item quizdomain.Quiz) (string, error) {
	if m.createErr != nil {
		return "", m.createErr
	}
	m.next++
	id := "quiz-" + string(rune('0'+m.next))
	item.ID = id
	m.quizzes[id] = item
	return id, nil
}
func (m *quizRepoMock) FindByID(_ context.Context, id string) (quizdomain.Quiz, error) {
	item, ok := m.quizzes[id]
	if !ok {
		return quizdomain.Quiz{}, domain.ErrNotFound
	}
	return item, nil
}
func (*quizRepoMock) ListByOwnerID(context.Context, string) ([]quizdomain.Quiz, error) {
	return nil, nil
}
func (m *quizRepoMock) Update(_ context.Context, item quizdomain.Quiz) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	if _, ok := m.quizzes[item.ID]; !ok {
		return domain.ErrNotFound
	}
	m.quizzes[item.ID] = item
	return nil
}
func (m *quizRepoMock) Delete(_ context.Context, id string) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.quizzes, id)
	return nil
}

type questionRepoMock struct {
	questions map[string]quizdomain.Question
}

func (*questionRepoMock) Create(context.Context, quizdomain.Question) (string, error) { return "", nil }
func (m *questionRepoMock) FindByID(_ context.Context, id string) (quizdomain.Question, error) {
	item, ok := m.questions[id]
	if !ok {
		return quizdomain.Question{}, domain.ErrNotFound
	}
	return item, nil
}
func (m *questionRepoMock) FindByIDIncludingDeleted(ctx context.Context, id string) (quizdomain.Question, error) {
	return m.FindByID(ctx, id)
}
func (m *questionRepoMock) ListByIDs(_ context.Context, ids []string) ([]quizdomain.Question, error) {
	out := make([]quizdomain.Question, 0, len(ids))
	for _, id := range ids {
		if item, ok := m.questions[id]; ok {
			out = append(out, item)
		}
	}
	return out, nil
}
func (m *questionRepoMock) ListByIDsIncludingDeleted(ctx context.Context, ids []string) ([]quizdomain.Question, error) {
	return m.ListByIDs(ctx, ids)
}
func (*questionRepoMock) List(context.Context, string, int, int) ([]quizdomain.Question, int64, error) {
	return nil, 0, nil
}
func (*questionRepoMock) IsUsedByQuizWithAttempts(context.Context, string) (bool, error) {
	return false, nil
}
func (*questionRepoMock) Update(context.Context, quizdomain.Question) error { return nil }
func (*questionRepoMock) Delete(context.Context, string) error              { return nil }

type quizQuestionRepoMock struct {
	items      []quizdomain.QuizQuestion
	listErr    error
	replaceErr error
	listCalls  int
}

func (m *quizQuestionRepoMock) Add(_ context.Context, item quizdomain.QuizQuestion) error {
	m.items = append(m.items, item)
	return nil
}
func (*quizQuestionRepoMock) Remove(context.Context, string, string) error { return nil }
func (m *quizQuestionRepoMock) Replace(_ context.Context, quizID string, questionIDs []string) error {
	if m.replaceErr != nil {
		return m.replaceErr
	}
	m.items = m.items[:0]
	for i, questionID := range questionIDs {
		m.items = append(m.items, quizdomain.QuizQuestion{QuizID: quizID, QuestionID: questionID, QuestionNumber: i + 1})
	}
	return nil
}
func (m *quizQuestionRepoMock) ListByQuizID(_ context.Context, quizID string) ([]quizdomain.QuizQuestion, error) {
	m.listCalls++
	if m.listErr != nil {
		return nil, m.listErr
	}
	var out []quizdomain.QuizQuestion
	for _, item := range m.items {
		if item.QuizID == quizID {
			out = append(out, item)
		}
	}
	return out, nil
}
func (m *quizQuestionRepoMock) FindByNumber(ctx context.Context, quizID string, number int) (quizdomain.QuizQuestion, error) {
	items, _ := m.ListByQuizID(ctx, quizID)
	for _, item := range items {
		if item.QuestionNumber == number {
			return item, nil
		}
	}
	return quizdomain.QuizQuestion{}, domain.ErrNotFound
}
func (m *quizQuestionRepoMock) CountByQuizID(ctx context.Context, quizID string) (int64, error) {
	items, _ := m.ListByQuizID(ctx, quizID)
	return int64(len(items)), nil
}

type attemptRepoMock struct {
	items       map[string]quizdomain.QuizAttempt
	active      bool
	hasAttempts bool
	next        int
	createErr   error
	findErr     error
	updateErr   error
	listErr     error
}

func (m *attemptRepoMock) Create(_ context.Context, item quizdomain.QuizAttempt) (string, error) {
	if m.createErr != nil {
		return "", m.createErr
	}
	m.next++
	id := "attempt-" + string(rune('0'+m.next))
	item.ID = id
	m.items[id] = item
	return id, nil
}
func (m *attemptRepoMock) FindByID(_ context.Context, id string) (quizdomain.QuizAttempt, error) {
	if m.findErr != nil {
		return quizdomain.QuizAttempt{}, m.findErr
	}
	item, ok := m.items[id]
	if !ok {
		return quizdomain.QuizAttempt{}, domain.ErrNotFound
	}
	return item, nil
}
func (m *attemptRepoMock) FindActive(context.Context, string, string) (quizdomain.QuizAttempt, error) {
	if m.active {
		return quizdomain.QuizAttempt{}, nil
	}
	return quizdomain.QuizAttempt{}, domain.ErrNotFound
}
func (m *attemptRepoMock) ListByQuizAndStudent(context.Context, string, string) ([]quizdomain.QuizAttempt, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	if m.active || m.hasAttempts {
		return []quizdomain.QuizAttempt{{ID: "existing"}}, nil
	}
	return nil, nil
}
func (m *attemptRepoMock) ListByQuizID(_ context.Context, quizID string) ([]quizdomain.QuizAttempt, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	var out []quizdomain.QuizAttempt
	for _, item := range m.items {
		if item.QuizID == quizID {
			out = append(out, item)
		}
	}
	return out, nil
}
func (m *attemptRepoMock) ExistsByQuizID(context.Context, string) (bool, error) {
	return m.hasAttempts, nil
}
func (m *attemptRepoMock) Update(_ context.Context, item quizdomain.QuizAttempt) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.items[item.ID] = item
	return nil
}

type answerRepoMock struct {
	items     map[string]quizdomain.QuizAnswer
	next      int
	upsertErr error
	listErr   error
}

func (m *answerRepoMock) key(attemptID, questionID string) string {
	return attemptID + "/" + questionID
}
func (m *answerRepoMock) Upsert(_ context.Context, item quizdomain.QuizAnswer) error {
	if m.upsertErr != nil {
		return m.upsertErr
	}
	if item.ID == "" {
		m.next++
		item.ID = "answer-" + string(rune('0'+m.next))
		item.UpdatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	m.items[m.key(item.AttemptID, item.QuestionID)] = item
	return nil
}
func (m *answerRepoMock) FindByID(_ context.Context, id string) (quizdomain.QuizAnswer, error) {
	for _, item := range m.items {
		if item.ID == id {
			return item, nil
		}
	}
	return quizdomain.QuizAnswer{}, domain.ErrNotFound
}
func (m *answerRepoMock) FindByAttemptAndQuestion(_ context.Context, attemptID, questionID string) (quizdomain.QuizAnswer, error) {
	item, ok := m.items[m.key(attemptID, questionID)]
	if !ok {
		return quizdomain.QuizAnswer{}, domain.ErrNotFound
	}
	return item, nil
}
func (m *answerRepoMock) ListByAttemptID(_ context.Context, attemptID string) ([]quizdomain.QuizAnswer, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	var out []quizdomain.QuizAnswer
	for _, item := range m.items {
		if item.AttemptID == attemptID {
			out = append(out, item)
		}
	}
	return out, nil
}
func (m *answerRepoMock) CountByAttemptID(ctx context.Context, attemptID string) (int64, error) {
	items, _ := m.ListByAttemptID(ctx, attemptID)
	return int64(len(items)), nil
}
func (m *answerRepoMock) Update(ctx context.Context, item quizdomain.QuizAnswer) error {
	return m.Upsert(ctx, item)
}

type quizQueryRepoMock struct {
	details       map[string]quizdomain.QuizDetail
	quizFilter    quizdomain.QuizFilter
	quizItems     []quizdomain.QuizSummary
	attemptItems  []quizdomain.Attempt
	attemptFilter quizdomain.AttemptFilter
}

func (m *quizQueryRepoMock) ListQuizzes(_ context.Context, filter quizdomain.QuizFilter, _, _ int) ([]quizdomain.QuizSummary, int64, error) {
	m.quizFilter = filter
	return m.quizItems, int64(len(m.quizItems)), nil
}
func (m *quizQueryRepoMock) GetQuizDetail(_ context.Context, id string) (quizdomain.QuizDetail, error) {
	detail, ok := m.details[id]
	if !ok {
		return quizdomain.QuizDetail{}, domain.ErrNotFound
	}
	return detail, nil
}
func (m *quizQueryRepoMock) ListAttempts(_ context.Context, filter quizdomain.AttemptFilter, _, _ int) ([]quizdomain.Attempt, int64, error) {
	m.attemptFilter = filter
	return m.attemptItems, int64(len(m.attemptItems)), nil
}

type studentRepoMock struct {
	students map[string]academicdomain.Student
}

func (m *studentRepoMock) Create(context.Context, academicdomain.Student) (string, error) {
	return "", nil
}
func (m *studentRepoMock) FindByUserID(_ context.Context, userID string) (academicdomain.Student, error) {
	student, ok := m.students[userID]
	if !ok {
		return academicdomain.Student{}, domain.ErrNotFound
	}
	return student, nil
}
func (*studentRepoMock) FindByNIS(context.Context, string) (academicdomain.Student, error) {
	return academicdomain.Student{}, domain.ErrNotFound
}
func (*studentRepoMock) Update(context.Context, academicdomain.Student) error { return nil }
func (*studentRepoMock) ListByClassID(context.Context, string) ([]academicdomain.Student, error) {
	return nil, nil
}

type bankRepoMock struct {
	banks          map[string]quizdomain.QuestionBank
	listByIDsCalls int
}

func (m *bankRepoMock) Create(context.Context, quizdomain.QuestionBank) (string, error) {
	return "", nil
}
func (m *bankRepoMock) ListByIDs(_ context.Context, ids []string) ([]quizdomain.QuestionBank, error) {
	m.listByIDsCalls++
	banks := make([]quizdomain.QuestionBank, 0, len(ids))
	for _, id := range ids {
		bank, ok := m.banks[id]
		if ok {
			banks = append(banks, bank)
		}
	}
	return banks, nil
}
func (m *bankRepoMock) FindByID(_ context.Context, id string) (quizdomain.QuestionBank, error) {
	bank, ok := m.banks[id]
	if !ok {
		return quizdomain.QuestionBank{}, domain.ErrNotFound
	}
	return bank, nil
}
func (m *bankRepoMock) FindDetailByID(_ context.Context, id string) (quizdomain.QuestionBankDetail, error) {
	bank, ok := m.banks[id]
	if !ok {
		return quizdomain.QuestionBankDetail{}, domain.ErrNotFound
	}
	return quizdomain.QuestionBankDetail{QuestionBank: bank}, nil
}
func (*bankRepoMock) List(context.Context, quizdomain.QuestionBankFilter, int, int) ([]quizdomain.QuestionBankDetail, int64, error) {
	return nil, 0, nil
}
func (*bankRepoMock) Update(context.Context, quizdomain.QuestionBank) error { return nil }
func (*bankRepoMock) Delete(context.Context, string) error                  { return nil }

type assignmentRepoMock struct {
	assignments map[string][]academicdomain.TeachingAssignment
}

func (m *assignmentRepoMock) Create(context.Context, academicdomain.TeachingAssignment) (string, error) {
	return "", nil
}
func (m *assignmentRepoMock) FindByID(context.Context, string) (academicdomain.TeachingAssignment, error) {
	return academicdomain.TeachingAssignment{}, domain.ErrNotFound
}
func (m *assignmentRepoMock) ListByTeacherUserID(_ context.Context, teacherID string) ([]academicdomain.TeachingAssignment, error) {
	return m.assignments[teacherID], nil
}
func (*assignmentRepoMock) ListByClassID(context.Context, string) ([]academicdomain.TeachingAssignment, error) {
	return nil, nil
}
func (*assignmentRepoMock) Delete(context.Context, string) error { return nil }

type subjectRepoMock struct {
	missing map[string]bool
}

func (*subjectRepoMock) Create(context.Context, academicdomain.Subject) (string, error) {
	return "", nil
}
func (m *subjectRepoMock) FindByID(_ context.Context, id string) (academicdomain.Subject, error) {
	if m.missing[id] {
		return academicdomain.Subject{}, domain.ErrNotFound
	}
	return academicdomain.Subject{ID: id}, nil
}
func (*subjectRepoMock) FindByCode(context.Context, string) (academicdomain.Subject, error) {
	return academicdomain.Subject{}, nil
}
func (*subjectRepoMock) Update(context.Context, academicdomain.Subject) error   { return nil }
func (*subjectRepoMock) List(context.Context) ([]academicdomain.Subject, error) { return nil, nil }

type quizCacheMock struct{ bumps int }

func (*quizCacheMock) Get(context.Context, string, any) (bool, error)        { return false, nil }
func (*quizCacheMock) Set(context.Context, string, any, time.Duration) error { return nil }
func (*quizCacheMock) Delete(context.Context, ...string) error               { return nil }
func (*quizCacheMock) GetVersion(context.Context, string) (int64, error)     { return 1, nil }
func (m *quizCacheMock) BumpVersion(context.Context, string) (int64, error)  { m.bumps++; return 2, nil }

func newQuizUseCase() (*UseCase, *quizRepoMock, *questionRepoMock, *quizQuestionRepoMock, *attemptRepoMock, *answerRepoMock, *quizCacheMock) {
	quizzes := &quizRepoMock{quizzes: map[string]quizdomain.Quiz{}}
	questions := &questionRepoMock{questions: map[string]quizdomain.Question{}}
	quizQuestions := &quizQuestionRepoMock{}
	attempts := &attemptRepoMock{items: map[string]quizdomain.QuizAttempt{}}
	answers := &answerRepoMock{items: map[string]quizdomain.QuizAnswer{}}
	cacheMock := &quizCacheMock{}
	query := &quizQueryRepoMock{details: map[string]quizdomain.QuizDetail{"quiz-1": {ID: "quiz-1", Title: "Quiz"}}}
	uc := NewUseCase(quizzes, questions, quizQuestions, attempts, answers, query, &bankRepoMock{banks: map[string]quizdomain.QuestionBank{}}, &studentRepoMock{students: map[string]academicdomain.Student{}}, &assignmentRepoMock{assignments: map[string][]academicdomain.TeachingAssignment{}}, &subjectRepoMock{}, cacheMock, time.Hour, logrus.New())
	return uc, quizzes, questions, quizQuestions, attempts, answers, cacheMock
}

func TestDeleteQuizGuardsOwnerAndAttempts(t *testing.T) {
	uc, quizzes, _, _, attempts, _, cacheMock := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", OwnerID: "teacher-1", Title: "Quiz"}

	if err := uc.DeleteQuiz(context.Background(), "quiz-1", "teacher-2", []string{"guru_mapel"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected non-owner rejected, got %v", err)
	}

	attempts.hasAttempts = true
	if err := uc.DeleteQuiz(context.Background(), "quiz-1", "teacher-1", []string{"guru_mapel"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected conflict with attempts, got %v", err)
	}

	attempts.hasAttempts = false
	if err := uc.DeleteQuiz(context.Background(), "quiz-1", "teacher-1", []string{"guru_mapel"}); err != nil {
		t.Fatalf("expected delete success, got %v", err)
	}
	if cacheMock.bumps != 1 {
		t.Fatalf("expected cache bump, got %d", cacheMock.bumps)
	}
}

func TestListQuizzesForStudentForcesOwnClass(t *testing.T) {
	uc, _, _, _, _, _, _ := newQuizUseCase()
	classID := "class-1"
	uc.students.(*studentRepoMock).students["student-1"] = academicdomain.Student{UserID: "student-1", ClassID: &classID}
	uc.query.(*quizQueryRepoMock).quizItems = []quizdomain.QuizSummary{{ID: "quiz-1", ClassID: &classID}}

	items, total, err := uc.ListQuizzes(context.Background(), quizdomain.QuizFilter{ClassID: "class-other"}, "student-1", []string{"siswa"}, 1, 20)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("unexpected student list result: %#v, %d, %v", items, total, err)
	}
	if got := uc.query.(*quizQueryRepoMock).quizFilter.ClassID; got != classID {
		t.Fatalf("student class filter = %q, want %q", got, classID)
	}

	items, total, err = uc.ListQuizzes(context.Background(), quizdomain.QuizFilter{}, "student-2", []string{"siswa"}, 1, 20)
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("student without profile received quizzes: %#v, %d, %v", items, total, err)
	}
}

func TestGetQuizDetailHidesStudentQuestionsUntilAttempt(t *testing.T) {
	uc, quizzes, _, _, attempts, _, _ := newQuizUseCase()
	now := time.Now()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", StartTime: timePtr(now.Add(-time.Hour)), EndTime: timePtr(now.Add(time.Hour))}
	uc.query.(*quizQueryRepoMock).details["quiz-1"] = quizdomain.QuizDetail{ID: "quiz-1", QuestionCount: 1, Questions: []quizdomain.QuizQuestionDetail{{ID: 1, Question: "Rahasia"}}}

	detail, err := uc.GetQuizDetail(context.Background(), "quiz-1", "", "student-1", []string{"siswa"})
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Questions) != 0 || detail.QuestionCount != 1 {
		t.Fatalf("student received questions without attempt: %#v", detail)
	}

	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
	detail, err = uc.GetQuizDetail(context.Background(), "quiz-1", "attempt-1", "student-1", []string{"siswa"})
	if err != nil || len(detail.Questions) != 1 {
		t.Fatalf("student with attempt did not receive questions: %#v, %v", detail, err)
	}
	if _, err := uc.GetQuizDetail(context.Background(), "quiz-1", "attempt-1", "student-2", []string{"siswa"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected foreign attempt hidden, got %v", err)
	}
}

func TestQuizFlowCreateStartAnswerAndSubmit(t *testing.T) {
	uc, quizzes, questions, _, attempts, _, cacheMock := newQuizUseCase()
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1", Type: quizdomain.QuestionTypeMultipleChoice, Options: json.RawMessage(`[{"id":"A","label":"Benar"}]`), AnswerKey: json.RawMessage(`{"correct":"A"}`)}
	questions.questions["q-2"] = quizdomain.Question{ID: "q-2", BankID: "bank-1", Type: quizdomain.QuestionTypeEssay}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}
	detail, err := uc.CreateQuiz(context.Background(), CreateQuizInput{SubjectID: "subject-1", OwnerID: "teacher-1", Roles: []string{"admin"}, Title: "  Quiz  ", ExamType: quizdomain.QuizExamTypePractice, QuestionIDs: []string{"q-1", "q-2"}})
	if err != nil {
		t.Fatal(err)
	}
	if cacheMock.bumps != 1 || detail.ID == "" {
		t.Fatalf("unexpected create result: %#v bumps=%d", detail, cacheMock.bumps)
	}
	if quiz, ok := quizzes.quizzes[detail.ID]; !ok || quiz.ExamType != quizdomain.QuizExamTypePractice {
		t.Fatalf("expected persisted exam type: %#v", quiz)
	}
	quiz := quizzes.quizzes[detail.ID]
	quiz.StartTime = timePtr(time.Now().Add(-time.Hour))
	quiz.EndTime = timePtr(time.Now().Add(time.Hour))
	quiz.ScoreReleasedAt = timePtr(time.Now())
	quizzes.quizzes[detail.ID] = quiz
	attempt, err := uc.StartAttempt(context.Background(), "quiz-1", "student-1")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := uc.SaveAnswer(context.Background(), attempt.AttemptID, "student-1", 1, json.RawMessage(`"A"`))
	if err != nil {
		t.Fatal(err)
	}
	if saved.QuestionID != 1 || saved.IsCompleted {
		t.Fatalf("unexpected save result: %#v", saved)
	}
	result, err := uc.SubmitAttempt(context.Background(), attempt.AttemptID, "student-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != quizdomain.QuizAttemptStatusSubmitted || result.Score == nil || *result.Score != 50 || !result.EssayPending || len(result.Answers) != 2 {
		t.Fatalf("unexpected submit result: %#v", result)
	}
	if attempts.items[attempt.AttemptID].Status != quizdomain.QuizAttemptStatusSubmitted {
		t.Fatal("expected persisted submitted status")
	}
}

func TestGetAttemptHidesScoreUntilReleased(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", OwnerID: "teacher-1", Title: "Quiz"}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice, AnswerKey: json.RawMessage(`{"correctOption":"A"}`)}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	now := time.Now()
	score := 100.0
	correct := true
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusGraded, SubmittedAt: &now, Score: &score}
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-1", Answer: json.RawMessage(`"A"`), IsCorrect: &correct, Score: &score}

	result, err := uc.GetAttempt(context.Background(), "attempt-1", "student-1", []string{"siswa"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Score != nil || result.Answers[0].IsCorrect != nil || result.Answers[0].Score != nil {
		t.Fatalf("score should be hidden before release: %#v", result)
	}

	if err := uc.ReleaseScores(context.Background(), "quiz-1", "teacher-1", []string{"guru_mapel"}); err != nil {
		t.Fatal(err)
	}
	result, err = uc.GetAttempt(context.Background(), "attempt-1", "student-1", []string{"siswa"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Score == nil || *result.Score != 100 || result.Answers[0].IsCorrect == nil || !*result.Answers[0].IsCorrect {
		t.Fatalf("score should be visible after release: %#v", result)
	}
}

func TestCreateQuizRequiresTeachingAssignment(t *testing.T) {
	uc, _, questions, _, _, _, _ := newQuizUseCase()
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1"}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}
	classID := "class-1"
	input := CreateQuizInput{SubjectID: "subject-1", ClassID: &classID, OwnerID: "teacher-1", Roles: []string{"guru_mapel"}, Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice, QuestionIDs: []string{"q-1"}}

	if _, err := uc.CreateQuiz(context.Background(), input); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected forbidden without assignment, got %v", err)
	}
	uc.assignments.(*assignmentRepoMock).assignments["teacher-1"] = []academicdomain.TeachingAssignment{{TeacherUserID: "teacher-1", SubjectID: "subject-1", ClassID: "class-1"}}
	if _, err := uc.CreateQuiz(context.Background(), input); err != nil {
		t.Fatalf("expected allowed with assignment, got %v", err)
	}
}

func TestRegradeAttemptRecomputesObjectiveAnswers(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", Title: "Quiz"}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice, AnswerKey: json.RawMessage(`{"correctOption":"A"}`)}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	now := time.Now()
	wrong := false
	zero := 0.0
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusGraded, SubmittedAt: &now, Score: &zero}
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-1", Answer: json.RawMessage(`"A"`), IsCorrect: &wrong, Score: &zero}

	result, err := uc.RegradeAttempt(context.Background(), "attempt-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Score == nil || *result.Score != 100 || result.Status != quizdomain.QuizAttemptStatusGraded {
		t.Fatalf("unexpected regrade result: %#v", result)
	}
	answer := answers.items["attempt-1/q-1"]
	if answer.IsCorrect == nil || !*answer.IsCorrect || answer.Score == nil || *answer.Score != 1 {
		t.Fatalf("objective answer not regraded: %#v", answer)
	}
}

func TestSaveAnswerRejectsInvalidAnswerFormats(t *testing.T) {
	cases := []struct {
		name     string
		question quizdomain.Question
		answer   string
	}{
		{name: "unknown option", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeMultipleChoice, Options: json.RawMessage(`[{"id":"A"}]`)}, answer: `"B"`},
		{name: "numeric choice", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeMultipleChoice, Options: json.RawMessage(`[{"id":"A"}]`)}, answer: `1`},
		{name: "duplicate complex choice", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeMultipleSelect, Options: json.RawMessage(`[{"id":"A"}]`)}, answer: `["A","A"]`},
		{name: "non boolean true false", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeTrueFalse}, answer: `"benar"`},
		{name: "non number range", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeRange}, answer: `"8"`},
		{name: "non string essay", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeEssay}, answer: `true`},
		{name: "non url image", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeImage}, answer: `"bukan-url"`},
		{name: "non string image", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeImage}, answer: `true`},
		{name: "empty image url", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeImage}, answer: `""`},
		{name: "relative image url", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeImage}, answer: `"/a.png"`},
		{name: "non http image url", question: quizdomain.Question{ID: "q", Type: quizdomain.QuestionTypeImage}, answer: `"ftp://cdn.example/a.png"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
			quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", Title: "Quiz", StartTime: timePtr(time.Now().Add(-time.Hour)), EndTime: timePtr(time.Now().Add(time.Hour))}
			questions.questions[tc.question.ID] = tc.question
			quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: tc.question.ID, QuestionNumber: 1}}
			attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
			_, err := uc.SaveAnswer(context.Background(), "attempt-1", "student-1", 1, json.RawMessage(tc.answer))
			if !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("expected invalid answer error, got %v", err)
			}
			if len(answers.items) != 0 {
				t.Fatalf("invalid answer was persisted: %#v", answers.items)
			}
		})
	}
}

func TestImageAnswerStaysPendingUntilGraded(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	now := time.Now()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", Title: "Quiz", ScoreReleasedAt: &now, StartTime: timePtr(now.Add(-time.Hour)), EndTime: timePtr(now.Add(time.Hour))}
	questions.questions["q-image"] = quizdomain.Question{ID: "q-image", Type: quizdomain.QuestionTypeImage, Points: 100}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-image", QuestionNumber: 1}}
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
	imageURL := json.RawMessage(`"https://cdn.example/jawaban.png"`)

	saved, err := uc.SaveAnswer(context.Background(), "attempt-1", "student-1", 1, imageURL)
	if err != nil {
		t.Fatal(err)
	}
	if saved.QuestionID != 1 || string(saved.UserAnswer) != string(imageURL) || !saved.IsCompleted {
		t.Fatalf("unexpected save result: %#v", saved)
	}

	result, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != quizdomain.QuizAttemptStatusSubmitted || !result.EssayPending || len(result.Answers) != 1 {
		t.Fatalf("image submit should stay pending: %#v", result)
	}
	if result.Answers[0].Type != quizdomain.QuestionTypeImage || result.Answers[0].IsCorrect != nil || result.Answers[0].Score != nil || string(result.Answers[0].UserAnswer) != string(imageURL) {
		t.Fatalf("image answer was auto-graded: %#v", result.Answers[0])
	}

	regraded, err := uc.RegradeAttempt(context.Background(), "attempt-1")
	if err != nil {
		t.Fatal(err)
	}
	if !regraded.EssayPending || regraded.Answers[0].Score != nil || regraded.Status != quizdomain.QuizAttemptStatusSubmitted {
		t.Fatalf("regrade changed image answer: %#v", regraded)
	}

	score := 75.0
	graded, err := uc.GradeAnswer(context.Background(), "attempt-1", answers.items["attempt-1/q-image"].ID, "teacher-1", []string{"admin"}, GradeInput{Score: &score})
	if err != nil {
		t.Fatal(err)
	}
	if graded.Score == nil || *graded.Score != 75 || graded.IsCorrect == nil || !*graded.IsCorrect {
		t.Fatalf("unexpected image grade: %#v", graded)
	}
	if attempts.items["attempt-1"].Status != quizdomain.QuizAttemptStatusGraded || attempts.items["attempt-1"].Score == nil || *attempts.items["attempt-1"].Score != 75 {
		t.Fatalf("attempt not graded from image answer: %#v", attempts.items["attempt-1"])
	}
}

func TestCreateQuizValidatesQuestionBankSubject(t *testing.T) {
	uc, _, questions, _, _, _, _ := newQuizUseCase()
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1"}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-2"}

	_, err := uc.CreateQuiz(context.Background(), CreateQuizInput{SubjectID: "subject-1", OwnerID: "teacher-1", Roles: []string{"admin"}, Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice, QuestionIDs: []string{"q-1"}})
	if !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("expected invalid for bank subject mismatch, got %v", err)
	}

	_, err = uc.CreateQuiz(context.Background(), CreateQuizInput{SubjectID: "subject-1", OwnerID: "teacher-1", Roles: []string{"admin"}, Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice})
	if !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("expected invalid for empty questionIds, got %v", err)
	}
}

func TestValidateQuestionIDsLoadsBanksInBatch(t *testing.T) {
	uc, _, questions, _, _, _, _ := newQuizUseCase()
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1"}
	questions.questions["q-2"] = quizdomain.Question{ID: "q-2", BankID: "bank-1"}
	questions.questions["q-3"] = quizdomain.Question{ID: "q-3", BankID: "bank-2"}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}
	uc.banks.(*bankRepoMock).banks["bank-2"] = quizdomain.QuestionBank{ID: "bank-2", SubjectID: "subject-1"}

	if err := uc.validateQuestionIDs(context.Background(), "subject-1", []string{"q-1", "q-2", "q-3"}); err != nil {
		t.Fatal(err)
	}
	if calls := uc.banks.(*bankRepoMock).listByIDsCalls; calls != 1 {
		t.Fatalf("expected one bulk bank lookup, got %d", calls)
	}
}

func TestUpdateQuizReplacesQuestionOrder(t *testing.T) {
	uc, quizzes, questions, quizQuestions, _, _, cacheMock := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1", OwnerID: "teacher-1", Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1"}
	questions.questions["q-2"] = quizdomain.Question{ID: "q-2", BankID: "bank-1"}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}
	_, err := uc.UpdateQuiz(context.Background(), "quiz-1", UpdateQuizInput{
		SubjectID:   "subject-1",
		UserID:      "teacher-1",
		Roles:       []string{"admin"},
		Title:       " Quiz Baru ",
		ExamType:    quizdomain.QuizExamTypeMidterm,
		QuestionIDs: []string{"q-2", "q-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated := quizzes.quizzes["quiz-1"]
	if updated.Title != "Quiz Baru" || updated.ExamType != quizdomain.QuizExamTypeMidterm {
		t.Fatalf("unexpected quiz: %#v", updated)
	}
	if len(quizQuestions.items) != 2 || quizQuestions.items[0].QuestionID != "q-2" || quizQuestions.items[0].QuestionNumber != 1 || quizQuestions.items[1].QuestionID != "q-1" || quizQuestions.items[1].QuestionNumber != 2 {
		t.Fatalf("unexpected questions: %#v", quizQuestions.items)
	}
	if cacheMock.bumps != 1 {
		t.Fatalf("expected cache invalidation, got %d", cacheMock.bumps)
	}
}

func TestRescaleAttemptsLoadsQuestionsOnce(t *testing.T) {
	uc, _, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Points: 2}
	questions.questions["q-2"] = quizdomain.Question{ID: "q-2", Points: 3}
	quizQuestions.items = []quizdomain.QuizQuestion{
		{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1},
		{QuizID: "quiz-1", QuestionID: "q-2", QuestionNumber: 2},
	}
	submittedAt := time.Now()
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusGraded, SubmittedAt: &submittedAt}
	attempts.items["attempt-2"] = quizdomain.QuizAttempt{ID: "attempt-2", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusSubmitted, SubmittedAt: &submittedAt}
	attempts.items["attempt-3"] = quizdomain.QuizAttempt{ID: "attempt-3", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusInProgress}
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{AttemptID: "attempt-1", QuestionID: "q-1", Score: floatPtr(2)}
	answers.items["attempt-2/q-1"] = quizdomain.QuizAnswer{AttemptID: "attempt-2", QuestionID: "q-1", Score: floatPtr(1)}

	if err := uc.rescaleAttempts(context.Background(), "quiz-1", 100); err != nil {
		t.Fatal(err)
	}
	if quizQuestions.listCalls != 1 {
		t.Fatalf("expected one question-list query, got %d", quizQuestions.listCalls)
	}
	if attempts.items["attempt-1"].Score == nil || *attempts.items["attempt-1"].Score != 40 {
		t.Fatalf("unexpected first rescaled score: %#v", attempts.items["attempt-1"].Score)
	}
	if attempts.items["attempt-2"].Score == nil || *attempts.items["attempt-2"].Score != 20 {
		t.Fatalf("unexpected second rescaled score: %#v", attempts.items["attempt-2"].Score)
	}
	if attempts.items["attempt-3"].Score != nil {
		t.Fatalf("in-progress attempt should not be rescaled: %#v", attempts.items["attempt-3"].Score)
	}
}

func TestCreateQuizAcceptsSameSubjectRemedialQuiz(t *testing.T) {
	uc, quizzes, questions, _, _, _, _ := newQuizUseCase()
	remedialQuizID := "quiz-remedial"
	quizzes.quizzes[remedialQuizID] = quizdomain.Quiz{ID: remedialQuizID, SubjectID: "subject-1", ExamType: quizdomain.QuizExamTypeRemedial}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1"}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}

	_, err := uc.CreateQuiz(context.Background(), CreateQuizInput{
		SubjectID:      "subject-1",
		OwnerID:        "teacher-1",
		Roles:          []string{"admin"},
		Title:          "Quiz utama",
		ExamType:       quizdomain.QuizExamTypeMidterm,
		RemedialQuizID: &remedialQuizID,
		QuestionIDs:    []string{"q-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if quizzes.quizzes["quiz-1"].RemedialQuizID == nil || *quizzes.quizzes["quiz-1"].RemedialQuizID != remedialQuizID {
		t.Fatalf("unexpected remedial quiz ID: %#v", quizzes.quizzes["quiz-1"].RemedialQuizID)
	}
}

func TestCreateQuizRejectsInvalidRemedialQuiz(t *testing.T) {
	cases := []struct {
		name     string
		quiz     quizdomain.Quiz
		examType quizdomain.QuizExamType
	}{
		{name: "different subject", quiz: quizdomain.Quiz{ID: "quiz-remedial", SubjectID: "subject-2", ExamType: quizdomain.QuizExamTypeRemedial}, examType: quizdomain.QuizExamTypeMidterm},
		{name: "not remedial", quiz: quizdomain.Quiz{ID: "quiz-remedial", SubjectID: "subject-1", ExamType: quizdomain.QuizExamTypePractice}, examType: quizdomain.QuizExamTypeMidterm},
		{name: "source not midterm or final", quiz: quizdomain.Quiz{ID: "quiz-remedial", SubjectID: "subject-1", ExamType: quizdomain.QuizExamTypeRemedial}, examType: quizdomain.QuizExamTypeDailyTest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uc, quizzes, questions, _, _, _, _ := newQuizUseCase()
			quizzes.quizzes[tc.quiz.ID] = tc.quiz
			questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1"}
			uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}
			remedialQuizID := tc.quiz.ID
			_, err := uc.CreateQuiz(context.Background(), CreateQuizInput{SubjectID: "subject-1", OwnerID: "teacher-1", Roles: []string{"admin"}, Title: "Quiz utama", ExamType: tc.examType, RemedialQuizID: &remedialQuizID, QuestionIDs: []string{"q-1"}})
			if !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("expected invalid error, got %v", err)
			}
		})
	}
}

func TestStartAttemptRejectsActiveAttempt(t *testing.T) {
	uc, quizzes, _, _, attempts, _, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", Title: "Quiz", StartTime: timePtr(time.Now().Add(-time.Hour)), EndTime: timePtr(time.Now().Add(time.Hour))}
	attempts.active = true
	_, err := uc.StartAttempt(context.Background(), "quiz-1", "student-1")
	if !errors.Is(err, domain.ErrAttemptAlreadyExists) {
		t.Fatalf("expected already-exists error, got %v", err)
	}
}

func TestStartAttemptRejectsOutsideSchedule(t *testing.T) {
	cases := []struct {
		name string
		quiz quizdomain.Quiz
		want error
	}{
		{name: "unscheduled", quiz: quizdomain.Quiz{ID: "quiz-1"}, want: domain.ErrQuizNotScheduled},
		{name: "before start", quiz: quizdomain.Quiz{ID: "quiz-1", StartTime: timePtr(time.Now().Add(time.Hour)), EndTime: timePtr(time.Now().Add(2 * time.Hour))}, want: domain.ErrQuizNotStarted},
		{name: "after end", quiz: quizdomain.Quiz{ID: "quiz-1", StartTime: timePtr(time.Now().Add(-2 * time.Hour)), EndTime: timePtr(time.Now().Add(-time.Hour))}, want: domain.ErrQuizClosed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uc, quizzes, _, _, _, _, _ := newQuizUseCase()
			quizzes.quizzes["quiz-1"] = tc.quiz
			if _, err := uc.StartAttempt(context.Background(), "quiz-1", "student-1"); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}

func timePtr(value time.Time) *time.Time { return &value }

func TestGradeAnswerRecomputesAttempt(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", Title: "Quiz"}
	questions.questions["q-essay"] = quizdomain.Question{ID: "q-essay", Type: quizdomain.QuestionTypeEssay, Points: 100}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-essay", QuestionNumber: 1}}
	now := time.Now()
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusSubmitted, SubmittedAt: &now}
	answers.items["attempt-1/q-essay"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-essay", Answer: json.RawMessage(`"essay"`)}
	score := 75.0
	result, err := uc.GradeAnswer(context.Background(), "attempt-1", "answer-1", "teacher-1", []string{"admin"}, GradeInput{Score: &score})
	if err != nil {
		t.Fatal(err)
	}
	if result.Score == nil || *result.Score != 75 || result.GradedBy != "teacher-1" {
		t.Fatalf("unexpected grade result: %#v", result)
	}
	if attempts.items["attempt-1"].Status != quizdomain.QuizAttemptStatusGraded || attempts.items["attempt-1"].Score == nil || *attempts.items["attempt-1"].Score != 75 {
		t.Fatalf("unexpected recomputed attempt: %#v", attempts.items["attempt-1"])
	}
}

func TestGradeObjectiveQuestionTypes(t *testing.T) {
	cases := []struct {
		name   string
		typeOf quizdomain.QuestionType
		key    json.RawMessage
		answer json.RawMessage
		want   bool
	}{
		{name: "multiple choice correct", typeOf: quizdomain.QuestionTypeMultipleChoice, key: json.RawMessage(`{"correctOption":"A"}`), answer: json.RawMessage(`"A"`), want: true},
		{name: "multiple choice legacy key", typeOf: quizdomain.QuestionTypeMultipleChoice, key: json.RawMessage(`{"correct":"A"}`), answer: json.RawMessage(`"A"`), want: true},
		{name: "multiple choice incorrect", typeOf: quizdomain.QuestionTypeMultipleChoice, key: json.RawMessage(`{"correct":"A"}`), answer: json.RawMessage(`"B"`)},
		{name: "multiple select order independent", typeOf: quizdomain.QuestionTypeMultipleSelect, key: json.RawMessage(`{"correctOptions":["A","B"]}`), answer: json.RawMessage(`["B","A"]`), want: true},
		{name: "multiple select legacy key", typeOf: quizdomain.QuestionTypeMultipleSelect, key: json.RawMessage(`{"correct":["A","B"]}`), answer: json.RawMessage(`["B","A"]`), want: true},
		{name: "multiple select duplicate rejected", typeOf: quizdomain.QuestionTypeMultipleSelect, key: json.RawMessage(`{"correct":["A","B"]}`), answer: json.RawMessage(`["A","A"]`)},
		{name: "true false correct", typeOf: quizdomain.QuestionTypeTrueFalse, key: json.RawMessage(`{"correct":false}`), answer: json.RawMessage(`false`), want: true},
		{name: "range inclusive boundaries", typeOf: quizdomain.QuestionTypeRange, key: json.RawMessage(`{"min":2,"max":5}`), answer: json.RawMessage(`5`), want: true},
		{name: "range outside", typeOf: quizdomain.QuestionTypeRange, key: json.RawMessage(`{"min":2,"max":5}`), answer: json.RawMessage(`6`)},
		{name: "range one-sided", typeOf: quizdomain.QuestionTypeRange, key: json.RawMessage(`{"min":2}`), answer: json.RawMessage(`3`), want: true},
		{name: "essay unsupported", typeOf: quizdomain.QuestionTypeEssay, key: json.RawMessage(`{}`), answer: json.RawMessage(`"answer"`)},
		{name: "image unsupported", typeOf: quizdomain.QuestionTypeImage, key: json.RawMessage(`{}`), answer: json.RawMessage(`"https://cdn.example/a.png"`)},
		{name: "empty answer", typeOf: quizdomain.QuestionTypeMultipleChoice, key: json.RawMessage(`{"correct":"A"}`), answer: nil},
		{name: "null answer", typeOf: quizdomain.QuestionTypeMultipleChoice, key: json.RawMessage(`{"correct":"A"}`), answer: json.RawMessage(`null`)},
		{name: "malformed JSON", typeOf: quizdomain.QuestionTypeTrueFalse, key: json.RawMessage(`{`), answer: json.RawMessage(`true`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := gradeObjective(tc.typeOf, tc.key, tc.answer); got != tc.want {
				t.Fatalf("gradeObjective() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestResolveGrade(t *testing.T) {
	trueValue, falseValue := true, false
	zero, partial, over := 0.0, 62.5, 101.0
	cases := []struct {
		name        string
		typeOf      quizdomain.QuestionType
		input       GradeInput
		wantCorrect *bool
		wantScore   *float64
		wantErr     error
	}{
		{name: "objective from correctness", typeOf: quizdomain.QuestionTypeMultipleChoice, input: GradeInput{IsCorrect: &trueValue}, wantCorrect: &trueValue, wantScore: floatPtr(100)},
		{name: "objective correctness overrides score", typeOf: quizdomain.QuestionTypeTrueFalse, input: GradeInput{IsCorrect: &falseValue, Score: &partial}, wantCorrect: &falseValue, wantScore: floatPtr(0)},
		{name: "objective derives correctness from positive score", typeOf: quizdomain.QuestionTypeMultipleSelect, input: GradeInput{Score: &partial}, wantCorrect: &trueValue, wantScore: floatPtr(100)},
		{name: "objective rejects empty grade", typeOf: quizdomain.QuestionTypeMultipleChoice, input: GradeInput{}, wantErr: domain.ErrInvalid},
		{name: "essay partial score", typeOf: quizdomain.QuestionTypeEssay, input: GradeInput{Score: &partial}, wantCorrect: &trueValue, wantScore: &partial},
		{name: "essay explicit incorrect and score", typeOf: quizdomain.QuestionTypeEssay, input: GradeInput{IsCorrect: &falseValue, Score: &partial}, wantCorrect: &falseValue, wantScore: &partial},
		{name: "essay derives score from correctness", typeOf: quizdomain.QuestionTypeEssay, input: GradeInput{IsCorrect: &trueValue}, wantCorrect: &trueValue, wantScore: floatPtr(100)},
		{name: "essay zero score", typeOf: quizdomain.QuestionTypeEssay, input: GradeInput{Score: &zero}, wantCorrect: &falseValue, wantScore: &zero},
		{name: "essay rejects missing grade", typeOf: quizdomain.QuestionTypeEssay, input: GradeInput{}, wantErr: domain.ErrInvalid},
		{name: "essay rejects score above maximum", typeOf: quizdomain.QuestionTypeEssay, input: GradeInput{Score: &over}, wantErr: domain.ErrInvalid},
		{name: "image partial score", typeOf: quizdomain.QuestionTypeImage, input: GradeInput{Score: &partial}, wantCorrect: &trueValue, wantScore: &partial},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			correct, score, err := resolveGrade(tc.typeOf, 100, tc.input)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("resolveGrade() error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if correct == nil || *correct != *tc.wantCorrect {
				t.Fatalf("correct = %v, want %v", correct, *tc.wantCorrect)
			}
			if score == nil || *score != *tc.wantScore {
				t.Fatalf("score = %v, want %v", score, *tc.wantScore)
			}
		})
	}
}

func floatPtr(value float64) *float64 { return &value }

func TestGetAttemptBuildsSortedResult(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", Title: "Final Quiz", ScoreReleasedAt: timePtr(time.Now())}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice}
	questions.questions["q-2"] = quizdomain.Question{ID: "q-2", Type: quizdomain.QuestionTypeEssay}
	quizQuestions.items = []quizdomain.QuizQuestion{
		{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1},
		{QuizID: "quiz-1", QuestionID: "q-2", QuestionNumber: 2},
	}
	now := time.Now()
	score := 50.0
	correct := true
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", StartedAt: now, Status: quizdomain.QuizAttemptStatusSubmitted, Score: &score}
	feedback := "jelas"
	grader := "teacher-1"
	gradedAt := now.Add(time.Minute)
	partial := 75.0
	answers.items["attempt-1/q-2"] = quizdomain.QuizAnswer{ID: "answer-2", AttemptID: "attempt-1", QuestionID: "q-2", Answer: json.RawMessage(`"essay"`), Score: &partial, Feedback: &feedback, GradedBy: &grader, GradedAt: &gradedAt}
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-1", Answer: json.RawMessage(`"A"`), IsCorrect: &correct}

	result, err := uc.GetAttempt(context.Background(), "attempt-1", "student-1", []string{"siswa"})
	if err != nil {
		t.Fatal(err)
	}
	if result.QuizTitle != "Final Quiz" || result.AttemptID != "attempt-1" || result.EssayPending || len(result.Answers) != 2 {
		t.Fatalf("unexpected built result: %#v", result)
	}
	if result.Answers[0].QuestionID != 1 || result.Answers[0].Type != quizdomain.QuestionTypeMultipleChoice || result.Answers[1].QuestionID != 2 || result.Answers[1].Feedback == nil || *result.Answers[1].Feedback != feedback || result.Answers[1].GradedBy == nil || *result.Answers[1].GradedBy != grader || result.Answers[1].Score == nil || *result.Answers[1].Score != partial {
		t.Fatalf("answer grading metadata missing: %#v", result.Answers)
	}
	if _, err := uc.GetAttempt(context.Background(), "attempt-1", "student-2", []string{"siswa"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected foreign attempt to be hidden, got %v", err)
	}
}

func windowQuiz(id string) quizdomain.Quiz {
	return quizdomain.Quiz{ID: id, Title: "Quiz", StartTime: timePtr(time.Now().Add(-time.Hour)), EndTime: timePtr(time.Now().Add(time.Hour))}
}

func TestListAttemptsScopes(t *testing.T) {
	uc, quizzes, _, _, _, _, _ := newQuizUseCase()
	query := uc.query.(*quizQueryRepoMock)

	if _, _, err := uc.ListAttempts(context.Background(), quizdomain.AttemptFilter{StudentUserID: "other"}, "student-1", []string{"siswa"}, 1, 20); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected student mismatch rejected, got %v", err)
	}
	if _, _, err := uc.ListAttempts(context.Background(), quizdomain.AttemptFilter{}, "student-1", []string{"siswa"}, 1, 20); err != nil {
		t.Fatal(err)
	}
	if query.attemptFilter.StudentUserID != "student-1" {
		t.Fatalf("student filter not forced: %#v", query.attemptFilter)
	}

	if _, _, err := uc.ListAttempts(context.Background(), quizdomain.AttemptFilter{}, "teacher-1", []string{"guru_mapel"}, 1, 20); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected teacher without quizId forbidden, got %v", err)
	}

	classID := "class-1"
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1", ClassID: &classID}
	if _, _, err := uc.ListAttempts(context.Background(), quizdomain.AttemptFilter{QuizID: "quiz-1"}, "teacher-1", []string{"guru_mapel"}, 1, 20); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected teacher without assignment forbidden, got %v", err)
	}

	uc.assignments.(*assignmentRepoMock).assignments["teacher-1"] = []academicdomain.TeachingAssignment{{TeacherUserID: "teacher-1", SubjectID: "subject-1", ClassID: classID}}
	query.attemptItems = []quizdomain.Attempt{{AttemptID: "attempt-1"}}
	items, total, err := uc.ListAttempts(context.Background(), quizdomain.AttemptFilter{QuizID: "quiz-1"}, "teacher-1", []string{"guru_mapel"}, 1, 20)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("expected teacher listing, got %#v %d %v", items, total, err)
	}

	if _, _, err := uc.ListAttempts(context.Background(), quizdomain.AttemptFilter{}, "admin-1", []string{"admin"}, 1, 20); err != nil {
		t.Fatalf("expected admin listing, got %v", err)
	}
}

func TestGetQuizDetailBranches(t *testing.T) {
	uc, quizzes, _, _, attempts, _, _ := newQuizUseCase()
	query := uc.query.(*quizQueryRepoMock)

	if _, err := uc.GetQuizDetail(context.Background(), "missing", "", "teacher-1", []string{"guru_mapel"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}

	query.details["quiz-1"] = quizdomain.QuizDetail{ID: "quiz-1", QuestionCount: 1, Questions: []quizdomain.QuizQuestionDetail{{ID: 1, Question: "Q"}}}
	if _, err := uc.GetQuizDetail(context.Background(), "quiz-1", "", "teacher-1", []string{"guru_mapel"}); err != nil {
		t.Fatalf("expected teacher access, got %v", err)
	}

	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", StartTime: timePtr(time.Now().Add(time.Hour)), EndTime: timePtr(time.Now().Add(2 * time.Hour))}
	detail, err := uc.GetQuizDetail(context.Background(), "quiz-1", "", "student-1", []string{"siswa"})
	if err != nil || len(detail.Questions) != 0 || detail.QuestionCount != 1 {
		t.Fatalf("expected student before start hidden, got %#v %v", detail, err)
	}

	quizzes.quizzes["quiz-1"] = windowQuiz("quiz-1")
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1"}
	detail, err = uc.GetQuizDetail(context.Background(), "quiz-1", "attempt-1", "student-1", []string{"siswa"})
	if err != nil || len(detail.Questions) != 1 {
		t.Fatalf("expected student with attempt to see questions, got %#v %v", detail, err)
	}
}

func TestStartAttemptQuizMissing(t *testing.T) {
	uc, _, _, _, _, _, _ := newQuizUseCase()
	if _, err := uc.StartAttempt(context.Background(), "missing", "student-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestSaveAnswerErrorBranches(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, _, _ := newQuizUseCase()

	if _, err := uc.SaveAnswer(context.Background(), "missing", "student-1", 1, json.RawMessage(`"A"`)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected attempt not found, got %v", err)
	}

	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
	if _, err := uc.SaveAnswer(context.Background(), "attempt-1", "other", 1, json.RawMessage(`"A"`)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected owner mismatch, got %v", err)
	}

	quizzes.quizzes["quiz-1"] = windowQuiz("quiz-1")
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice, Options: json.RawMessage(`[{"id":"A"}]`)}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	if _, err := uc.SaveAnswer(context.Background(), "attempt-1", "student-1", 2, json.RawMessage(`"A"`)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected question not found, got %v", err)
	}

	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", StartTime: timePtr(time.Now().Add(-2 * time.Hour)), EndTime: timePtr(time.Now().Add(-time.Hour))}
	if _, err := uc.SaveAnswer(context.Background(), "attempt-1", "student-1", 1, json.RawMessage(`"A"`)); !errors.Is(err, domain.ErrQuizClosed) {
		t.Fatalf("expected closed, got %v", err)
	}

	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusSubmitted}
	if _, err := uc.SaveAnswer(context.Background(), "attempt-1", "student-1", 1, json.RawMessage(`"A"`)); !errors.Is(err, domain.ErrAttemptAlreadySubmitted) {
		t.Fatalf("expected already submitted, got %v", err)
	}
}

func TestSubmitAttemptErrorBranches(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, _, _ := newQuizUseCase()

	if _, err := uc.SubmitAttempt(context.Background(), "missing", "student-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}

	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
	if _, err := uc.SubmitAttempt(context.Background(), "attempt-1", "other"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected owner mismatch, got %v", err)
	}
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusSubmitted}
	if _, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1"); !errors.Is(err, domain.ErrAttemptAlreadySubmitted) {
		t.Fatalf("expected already submitted, got %v", err)
	}

	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", StartTime: timePtr(time.Now().Add(-2 * time.Hour)), EndTime: timePtr(time.Now().Add(-time.Hour))}
	if _, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1"); !errors.Is(err, domain.ErrQuizClosed) {
		t.Fatalf("expected closed, got %v", err)
	}

	quizzes.quizzes["quiz-1"] = windowQuiz("quiz-1")
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "missing", QuestionNumber: 1}}
	_ = questions
	if _, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected missing question, got %v", err)
	}
}

func TestGradeAnswerErrorBranches(t *testing.T) {
	uc, quizzes, _, _, attempts, answers, _ := newQuizUseCase()

	if _, err := uc.GradeAnswer(context.Background(), "missing", "answer-1", "teacher-1", []string{"admin"}, GradeInput{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected attempt not found, got %v", err)
	}

	classID := "class-1"
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1", ClassID: &classID}
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusSubmitted}
	if _, err := uc.GradeAnswer(context.Background(), "attempt-1", "answer-1", "teacher-1", []string{"guru_mapel"}, GradeInput{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-2", QuestionID: "q-1"}
	if _, err := uc.GradeAnswer(context.Background(), "attempt-1", "answer-1", "admin-1", []string{"admin"}, GradeInput{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected answer mismatch, got %v", err)
	}
}

func TestRegradeAttemptRejectsInProgress(t *testing.T) {
	uc, _, _, _, attempts, _, _ := newQuizUseCase()
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusInProgress}
	if _, err := uc.RegradeAttempt(context.Background(), "attempt-1"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestReleaseScoresBranches(t *testing.T) {
	uc, quizzes, _, _, _, _, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", OwnerID: "teacher-1"}

	if err := uc.ReleaseScores(context.Background(), "quiz-1", "teacher-2", []string{"guru_mapel"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected forbidden for non-owner, got %v", err)
	}
	if err := uc.ReleaseScores(context.Background(), "quiz-1", "teacher-1", []string{"guru_mapel"}); err != nil {
		t.Fatal(err)
	}
	if quizzes.quizzes["quiz-1"].ScoreReleasedAt == nil {
		t.Fatal("expected release timestamp set")
	}
	if err := uc.ReleaseScores(context.Background(), "quiz-1", "teacher-1", []string{"guru_mapel"}); err != nil {
		t.Fatalf("expected idempotent release, got %v", err)
	}
	if err := uc.ReleaseScores(context.Background(), "quiz-1", "admin-1", []string{"admin"}); err != nil {
		t.Fatalf("expected admin release, got %v", err)
	}
}

func TestCreateQuizValidationBranches(t *testing.T) {
	uc, _, questions, _, _, _, _ := newQuizUseCase()
	if _, err := uc.CreateQuiz(context.Background(), CreateQuizInput{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}

	uc.subjects.(*subjectRepoMock).missing = map[string]bool{"subject-x": true}
	if _, err := uc.CreateQuiz(context.Background(), CreateQuizInput{SubjectID: "subject-x", OwnerID: "teacher-1", Roles: []string{"admin"}, Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice, QuestionIDs: []string{"q-1"}}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected subject not found, got %v", err)
	}
	_ = questions
}

func TestUpdateQuizValidationBranches(t *testing.T) {
	uc, quizzes, _, _, _, _, _ := newQuizUseCase()
	if _, err := uc.UpdateQuiz(context.Background(), "quiz-1", UpdateQuizInput{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1"}
	_, err := uc.UpdateQuiz(context.Background(), "quiz-1", UpdateQuizInput{SubjectID: "subject-1", Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice})
	if !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("expected invalid questions, got %v", err)
	}
}

func TestDeleteQuizNotFound(t *testing.T) {
	uc, _, _, _, _, _, _ := newQuizUseCase()
	if err := uc.DeleteQuiz(context.Background(), "missing", "teacher-1", []string{"admin"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestGetAttemptBranches(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()

	if _, err := uc.GetAttempt(context.Background(), "missing", "teacher-1", []string{"admin"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}

	classID := "class-1"
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1", ClassID: &classID}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	now := time.Now()
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusSubmitted, StartedAt: now}
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-1", Answer: json.RawMessage(`"A"`)}

	if _, err := uc.GetAttempt(context.Background(), "attempt-1", "teacher-1", []string{"guru_mapel"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected teacher forbidden, got %v", err)
	}

	uc.assignments.(*assignmentRepoMock).assignments["teacher-1"] = []academicdomain.TeachingAssignment{{TeacherUserID: "teacher-1", SubjectID: "subject-1", ClassID: classID}}
	result, err := uc.GetAttempt(context.Background(), "attempt-1", "teacher-1", []string{"guru_mapel"})
	if err != nil || result.AttemptID != "attempt-1" || len(result.Answers) != 1 {
		t.Fatalf("expected teacher result, got %#v %v", result, err)
	}
}

func TestGetAttemptQuizMissing(t *testing.T) {
	uc, _, _, _, attempts, _, _ := newQuizUseCase()
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "missing", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusSubmitted}
	if _, err := uc.GetAttempt(context.Background(), "attempt-1", "student-1", []string{"siswa"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected quiz not found, got %v", err)
	}
}

func TestRegradeAttemptBranches(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	now := time.Now()

	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusGraded, SubmittedAt: &now}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "missing", QuestionNumber: 1}}
	if _, err := uc.RegradeAttempt(context.Background(), "attempt-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected missing question, got %v", err)
	}

	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", Title: "Quiz"}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice, AnswerKey: json.RawMessage(`{"correctOption":"A"}`)}
	questions.questions["q-2"] = quizdomain.Question{ID: "q-2", Type: quizdomain.QuestionTypeEssay}
	quizQuestions.items = []quizdomain.QuizQuestion{
		{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1},
		{QuizID: "quiz-1", QuestionID: "q-2", QuestionNumber: 2},
	}
	wrong := false
	zero := 0.0
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-1", Answer: json.RawMessage(`"A"`), IsCorrect: &wrong, Score: &zero}
	answers.items["attempt-1/q-2"] = quizdomain.QuizAnswer{ID: "answer-2", AttemptID: "attempt-1", QuestionID: "q-2", Answer: json.RawMessage(`"essay"`)}
	if _, err := uc.RegradeAttempt(context.Background(), "attempt-1"); err != nil {
		t.Fatalf("expected regrade success, got %v", err)
	}

	attempts.items["attempt-2"] = quizdomain.QuizAttempt{ID: "attempt-2", QuizID: "missing", Status: quizdomain.QuizAttemptStatusGraded, SubmittedAt: &now}
	if _, err := uc.RegradeAttempt(context.Background(), "attempt-2"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected quiz not found, got %v", err)
	}
}

func TestUpdateQuizForbiddenAndNotFound(t *testing.T) {
	uc, quizzes, questions, _, _, _, _ := newQuizUseCase()
	classID := "class-1"
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1"}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}

	_, err := uc.UpdateQuiz(context.Background(), "missing", UpdateQuizInput{SubjectID: "subject-1", UserID: "teacher-1", Roles: []string{"admin"}, Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice, QuestionIDs: []string{"q-1"}})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}

	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1", ClassID: &classID, OwnerID: "teacher-2"}
	_, err = uc.UpdateQuiz(context.Background(), "quiz-1", UpdateQuizInput{SubjectID: "subject-1", ClassID: &classID, UserID: "teacher-1", Roles: []string{"guru_mapel"}, Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice, QuestionIDs: []string{"q-1"}})
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
}

func TestGradeAnswerObjectiveOverride(t *testing.T) {
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1"}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice, AnswerKey: json.RawMessage(`{"correctOption":"A"}`)}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	now := time.Now()
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusSubmitted, SubmittedAt: &now}
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-1", Answer: json.RawMessage(`"A"`)}
	correct := true
	result, err := uc.GradeAnswer(context.Background(), "attempt-1", "answer-1", "admin-1", []string{"admin"}, GradeInput{IsCorrect: &correct})
	if err != nil || result.IsCorrect == nil || !*result.IsCorrect {
		t.Fatalf("expected objective override, got %#v %v", result, err)
	}
}

func TestReleaseScoresQuizMissing(t *testing.T) {
	uc, _, _, _, _, _, _ := newQuizUseCase()
	if err := uc.ReleaseScores(context.Background(), "missing", "admin-1", []string{"admin"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestDeleteQuizForbidden(t *testing.T) {
	uc, quizzes, _, _, _, _, _ := newQuizUseCase()
	classID := "class-1"
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1", ClassID: &classID, OwnerID: "teacher-2"}
	if err := uc.DeleteQuiz(context.Background(), "quiz-1", "teacher-1", []string{"guru_mapel"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected forbidden, got %v", err)
	}
}

func TestListQuizzesNonStudent(t *testing.T) {
	uc, _, _, _, _, _, _ := newQuizUseCase()
	query := uc.query.(*quizQueryRepoMock)
	query.quizItems = []quizdomain.QuizSummary{{ID: "quiz-1"}}
	items, total, err := uc.ListQuizzes(context.Background(), quizdomain.QuizFilter{SubjectID: "subject-1"}, "teacher-1", []string{"guru_mapel"}, 1, 20)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("unexpected non-student list: %#v %d %v", items, total, err)
	}
}

func TestHelpers(t *testing.T) {
	for _, et := range []quizdomain.QuizExamType{quizdomain.QuizExamTypePractice, quizdomain.QuizExamTypeDailyTest, quizdomain.QuizExamTypeMidterm, quizdomain.QuizExamTypeFinal, quizdomain.QuizExamTypeRemedial} {
		if !validExamType(et) {
			t.Fatalf("expected valid exam type %q", et)
		}
	}
	if validExamType("bogus") {
		t.Fatal("expected invalid exam type")
	}
	if scaledScore(1, 0, 100) != 0 || scaledScore(1, 2, 100) != 50 {
		t.Fatal("unexpected scaled score")
	}
	if questionPoints(quizdomain.Question{}) != 1 || questionPoints(quizdomain.Question{Points: 4}) != 4 {
		t.Fatal("unexpected question points")
	}
	if !containsOptionID(json.RawMessage(`[{"id":"A"},{"id":2}]`), "A") {
		t.Fatal("expected string option id")
	}
	if !containsOptionID(json.RawMessage(`[{"id":2}]`), "2") {
		t.Fatal("expected numeric option id")
	}
	if containsOptionID(json.RawMessage(`[]`), "A") {
		t.Fatal("expected missing option id")
	}
	if containsOptionID(json.RawMessage(`{`), "A") {
		t.Fatal("expected malformed options rejected")
	}
}

func TestNewUseCaseNilLogger(t *testing.T) {
	uc := NewUseCase(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, 0, nil)
	if uc == nil || uc.logger == nil {
		t.Fatal("expected use case with default logger")
	}
}

func TestQuizRepoErrorPaths(t *testing.T) {
	boom := errors.New("boom")

	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", BankID: "bank-1"}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}
	input := CreateQuizInput{SubjectID: "subject-1", OwnerID: "teacher-1", Roles: []string{"admin"}, Title: "Quiz", ExamType: quizdomain.QuizExamTypePractice, QuestionIDs: []string{"q-1"}}

	quizQuestions.replaceErr = boom
	if _, err := uc.CreateQuiz(context.Background(), input); !errors.Is(err, boom) {
		t.Fatalf("expected replace error, got %v", err)
	}
	quizQuestions.replaceErr = nil
	quizzes.createErr = boom
	if _, err := uc.CreateQuiz(context.Background(), input); !errors.Is(err, boom) {
		t.Fatalf("expected create error, got %v", err)
	}
	quizzes.createErr = nil

	quizzes.quizzes["quiz-1"] = windowQuiz("quiz-1")
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
	quizQuestions.listErr = boom
	if _, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1"); !errors.Is(err, boom) {
		t.Fatalf("expected submit list error, got %v", err)
	}
	quizQuestions.listErr = nil

	answers.listErr = boom
	if _, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1"); !errors.Is(err, boom) {
		t.Fatalf("expected submit answers error, got %v", err)
	}
	answers.listErr = nil

	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice, Options: json.RawMessage(`[{"id":"A"}]`), AnswerKey: json.RawMessage(`{"correctOption":"A"}`)}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	answers.upsertErr = boom
	if _, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1"); !errors.Is(err, boom) {
		t.Fatalf("expected submit upsert error, got %v", err)
	}
	answers.upsertErr = nil

	attempts.updateErr = boom
	if _, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1"); !errors.Is(err, boom) {
		t.Fatalf("expected submit update error, got %v", err)
	}
	attempts.updateErr = nil

	quizzes.quizzes["quiz-1"] = windowQuiz("quiz-1")
	attempts.items["attempt-2"] = quizdomain.QuizAttempt{ID: "attempt-2", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	answers.upsertErr = boom
	if _, err := uc.SaveAnswer(context.Background(), "attempt-2", "student-1", 1, json.RawMessage(`"A"`)); !errors.Is(err, boom) {
		t.Fatalf("expected save upsert error, got %v", err)
	}
	answers.upsertErr = nil

	attempts.listErr = boom
	if _, err := uc.StartAttempt(context.Background(), "quiz-1", "student-1"); !errors.Is(err, boom) {
		t.Fatalf("expected start list error, got %v", err)
	}
	attempts.listErr = nil
	attempts.createErr = boom
	if _, err := uc.StartAttempt(context.Background(), "quiz-1", "student-1"); !errors.Is(err, boom) {
		t.Fatalf("expected start create error, got %v", err)
	}
	attempts.createErr = nil

	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", OwnerID: "teacher-1"}
	quizzes.deleteErr = boom
	if err := uc.DeleteQuiz(context.Background(), "quiz-1", "teacher-1", []string{"guru_mapel"}); !errors.Is(err, boom) {
		t.Fatalf("expected delete error, got %v", err)
	}
	quizzes.deleteErr = nil
}

func TestGradeAnswerRepoErrors(t *testing.T) {
	boom := errors.New("boom")
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1"}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeEssay, Points: 100}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	now := time.Now()
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusSubmitted, SubmittedAt: &now}
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-1", Answer: json.RawMessage(`"essay"`)}
	score := 5.0

	answers.upsertErr = boom
	if _, err := uc.GradeAnswer(context.Background(), "attempt-1", "answer-1", "admin-1", []string{"admin"}, GradeInput{Score: &score}); !errors.Is(err, boom) {
		t.Fatalf("expected grade update error, got %v", err)
	}
	answers.upsertErr = nil
	attempts.updateErr = boom
	if _, err := uc.GradeAnswer(context.Background(), "attempt-1", "answer-1", "admin-1", []string{"admin"}, GradeInput{Score: &score}); !errors.Is(err, boom) {
		t.Fatalf("expected recompute error, got %v", err)
	}
	attempts.updateErr = nil
}

func TestRegradeRepoErrors(t *testing.T) {
	boom := errors.New("boom")
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", Title: "Quiz"}
	questions.questions["q-1"] = quizdomain.Question{ID: "q-1", Type: quizdomain.QuestionTypeMultipleChoice, AnswerKey: json.RawMessage(`{"correctOption":"A"}`)}
	quizQuestions.items = []quizdomain.QuizQuestion{{QuizID: "quiz-1", QuestionID: "q-1", QuestionNumber: 1}}
	now := time.Now()
	attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusGraded, SubmittedAt: &now}
	answers.items["attempt-1/q-1"] = quizdomain.QuizAnswer{ID: "answer-1", AttemptID: "attempt-1", QuestionID: "q-1", Answer: json.RawMessage(`"A"`)}

	answers.upsertErr = boom
	if _, err := uc.RegradeAttempt(context.Background(), "attempt-1"); !errors.Is(err, boom) {
		t.Fatalf("expected regrade update error, got %v", err)
	}
}

var _ cache.Cache = (*quizCacheMock)(nil)

// seedMaxScoreQuiz prepares a scheduled quiz with five one-point questions and returns a submitter.
func seedMaxScoreQuiz(t *testing.T, examType quizdomain.QuizExamType, maxScore *float64) (*UseCase, *quizRepoMock, *attemptRepoMock, func(correct int) quizdomain.AttemptResult) {
	t.Helper()
	uc, quizzes, questions, quizQuestions, attempts, answers, _ := newQuizUseCase()
	quizzes.quizzes["quiz-1"] = quizdomain.Quiz{ID: "quiz-1", SubjectID: "subject-1", Title: "Quiz", ExamType: examType, MaxScore: maxScore, ScoreReleasedAt: timePtr(time.Now()), StartTime: timePtr(time.Now().Add(-time.Hour)), EndTime: timePtr(time.Now().Add(time.Hour))}
	uc.banks.(*bankRepoMock).banks["bank-1"] = quizdomain.QuestionBank{ID: "bank-1", SubjectID: "subject-1"}
	ids := []string{"q-1", "q-2", "q-3", "q-4", "q-5"}
	for i, id := range ids {
		questions.questions[id] = quizdomain.Question{ID: id, BankID: "bank-1", Type: quizdomain.QuestionTypeTrueFalse, Points: 1, AnswerKey: json.RawMessage(`{"correct":true}`)}
		quizQuestions.items = append(quizQuestions.items, quizdomain.QuizQuestion{QuizID: "quiz-1", QuestionID: id, QuestionNumber: i + 1})
	}
	submit := func(correct int) quizdomain.AttemptResult {
		t.Helper()
		attempts.items["attempt-1"] = quizdomain.QuizAttempt{ID: "attempt-1", QuizID: "quiz-1", StudentUserID: "student-1", Status: quizdomain.QuizAttemptStatusInProgress}
		for i, id := range ids {
			value := json.RawMessage(`false`)
			if i < correct {
				value = json.RawMessage(`true`)
			}
			answers.items["attempt-1/"+id] = quizdomain.QuizAnswer{ID: "answer-" + id, AttemptID: "attempt-1", QuestionID: id, Answer: value}
		}
		result, err := uc.SubmitAttempt(context.Background(), "attempt-1", "student-1")
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	return uc, quizzes, attempts, submit
}

func assertScore(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil || *got != want {
		t.Fatalf("score = %v, want %v", got, want)
	}
}

func TestSubmitAttemptScalesByMaxScore(t *testing.T) {
	cases := []struct {
		name     string
		examType quizdomain.QuizExamType
		maxScore *float64
		correct  int
		want     float64
	}{
		{name: "all correct", examType: quizdomain.QuizExamTypeRemedial, maxScore: floatPtr(75), correct: 5, want: 75},
		{name: "partly correct", examType: quizdomain.QuizExamTypeRemedial, maxScore: floatPtr(75), correct: 4, want: 60},
		{name: "remedial without max", examType: quizdomain.QuizExamTypeRemedial, correct: 4, want: 80},
		{name: "other exam type ignores max", examType: quizdomain.QuizExamTypeMidterm, maxScore: floatPtr(75), correct: 4, want: 80},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, submit := seedMaxScoreQuiz(t, tc.examType, tc.maxScore)
			assertScore(t, submit(tc.correct).Score, tc.want)
		})
	}
}

func TestRegradeAndGradeUseMaxScore(t *testing.T) {
	uc, _, attempts, submit := seedMaxScoreQuiz(t, quizdomain.QuizExamTypeRemedial, floatPtr(75))
	submit(4)
	result, err := uc.RegradeAttempt(context.Background(), "attempt-1")
	if err != nil {
		t.Fatal(err)
	}
	assertScore(t, result.Score, 60)
	correct := true
	if _, err := uc.GradeAnswer(context.Background(), "attempt-1", "answer-q-5", "teacher-1", []string{"admin"}, GradeInput{IsCorrect: &correct}); err != nil {
		t.Fatal(err)
	}
	assertScore(t, attempts.items["attempt-1"].Score, 75)
}

func updateMaxScoreInput(examType quizdomain.QuizExamType, maxScore *float64, questionIDs ...string) UpdateQuizInput {
	return UpdateQuizInput{SubjectID: "subject-1", UserID: "teacher-1", Roles: []string{"admin"}, Title: "Quiz", ExamType: examType, MaxScore: maxScore, QuestionIDs: questionIDs}
}

func TestUpdateQuizRescalesAttempts(t *testing.T) {
	uc, quizzes, attempts, submit := seedMaxScoreQuiz(t, quizdomain.QuizExamTypeRemedial, floatPtr(100))
	submit(4)
	attempts.items["attempt-2"] = quizdomain.QuizAttempt{ID: "attempt-2", QuizID: "quiz-1", Status: quizdomain.QuizAttemptStatusInProgress}
	// Removing questions in the same request must not change what was answered.
	if _, err := uc.UpdateQuiz(context.Background(), "quiz-1", updateMaxScoreInput(quizdomain.QuizExamTypeRemedial, floatPtr(75), "q-1")); err != nil {
		t.Fatal(err)
	}
	assertScore(t, attempts.items["attempt-1"].Score, 60)
	if attempts.items["attempt-2"].Score != nil || attempts.items["attempt-2"].Status != quizdomain.QuizAttemptStatusInProgress {
		t.Fatalf("in-progress attempt changed: %#v", attempts.items["attempt-2"])
	}
	assertScore(t, quizzes.quizzes["quiz-1"].MaxScore, 75)
}

func TestUpdateQuizKeepsOrResetsMaxScore(t *testing.T) {
	uc, quizzes, _, _ := seedMaxScoreQuiz(t, quizdomain.QuizExamTypeRemedial, floatPtr(75))
	if _, err := uc.UpdateQuiz(context.Background(), "quiz-1", updateMaxScoreInput(quizdomain.QuizExamTypeRemedial, nil, "q-1")); err != nil {
		t.Fatal(err)
	}
	assertScore(t, quizzes.quizzes["quiz-1"].MaxScore, 75)
	if _, err := uc.UpdateQuiz(context.Background(), "quiz-1", updateMaxScoreInput(quizdomain.QuizExamTypeMidterm, nil, "q-1")); err != nil {
		t.Fatal(err)
	}
	if quizzes.quizzes["quiz-1"].MaxScore != nil {
		t.Fatalf("expected max score cleared, got %v", *quizzes.quizzes["quiz-1"].MaxScore)
	}
}

func TestUpdateQuizDoesNotSaveMaxScoreWhenRescaleFails(t *testing.T) {
	uc, quizzes, attempts, submit := seedMaxScoreQuiz(t, quizdomain.QuizExamTypeRemedial, floatPtr(100))
	submit(4)
	boom := errors.New("boom")
	attempts.updateErr = boom
	if _, err := uc.UpdateQuiz(context.Background(), "quiz-1", updateMaxScoreInput(quizdomain.QuizExamTypeRemedial, floatPtr(75), "q-1")); !errors.Is(err, boom) {
		t.Fatalf("expected boom, got %v", err)
	}
	assertScore(t, quizzes.quizzes["quiz-1"].MaxScore, 100)
}

func TestResolveMaxScoreRejectsInvalidValues(t *testing.T) {
	for _, value := range []float64{0, -1, 100.5, math.NaN(), math.Inf(1)} {
		if _, err := resolveMaxScore(quizdomain.QuizExamTypeRemedial, floatPtr(value), nil); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("value %v: expected invalid, got %v", value, err)
		}
	}
	if _, err := resolveMaxScore(quizdomain.QuizExamTypeMidterm, floatPtr(75), nil); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("expected invalid for non-remedial, got %v", err)
	}
}
