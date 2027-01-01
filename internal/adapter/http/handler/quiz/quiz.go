package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"limen/internal/adapter/http/handler/common"
	"limen/internal/adapter/storage/cloudinary"
	"net/http"
	"strconv"
	"strings"
	"time"

	"limen/internal/adapter/http/middleware"
	"limen/internal/adapter/http/response"
	quizdomain "limen/internal/domain/quiz"
	quizuc "limen/internal/usecase/quiz"

	"github.com/gin-gonic/gin"
)

const maxAnswerImageBytes int64 = 10 << 20

type answerSaver interface {
	SaveAnswer(ctx context.Context, attemptID, studentUserID string, questionNumber int, userAnswer json.RawMessage) (quizuc.SaveAnswerResult, error)
}

type QuizHandler struct {
	quiz     *quizuc.UseCase
	answers  answerSaver
	uploader cloudinary.Uploader
}

func NewQuizHandler(quiz *quizuc.UseCase) *QuizHandler {
	return &QuizHandler{quiz: quiz, answers: quiz}
}

func NewQuizHandlerWithUploader(quiz *quizuc.UseCase, uploader cloudinary.Uploader) *QuizHandler {
	return &QuizHandler{quiz: quiz, answers: quiz, uploader: uploader}
}

func (h *QuizHandler) CreateQuiz(c *gin.Context) {
	var req struct {
		SubjectID      string   `json:"subjectId"`
		ClassID        *string  `json:"classId"`
		Title          string   `json:"title"`
		Description    *string  `json:"description"`
		ExamType       string   `json:"examType"`
		PublishedAt    *string  `json:"publishedAt"`
		StartTime      *string  `json:"startTime"`
		EndTime        *string  `json:"endTime"`
		RemedialQuizID *string  `json:"remedialQuizId"`
		MaxScore       *float64 `json:"maxScore"`
		KKM            *float64 `json:"kkm"`
		QuestionIDs    []string `json:"questionIds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ValidationBody(c)
		return
	}
	var fields []response.FieldError
	if !common.ValidUUID(req.SubjectID) {
		fields = append(fields, response.FieldError{Field: "subjectId", Message: "must be a UUID"})
	}
	if strings.TrimSpace(req.Title) == "" {
		fields = append(fields, response.FieldError{Field: "title", Message: "required"})
	}
	examType := quizdomain.QuizExamType(strings.TrimSpace(req.ExamType))
	if !validQuizExamType(examType) {
		fields = append(fields, response.FieldError{Field: "examType", Message: "must be latihan, ulangan_harian, pts, pas, or remedial"})
	}
	publishedAt, ok := parseTimePtr(req.PublishedAt, "publishedAt", &fields)
	startTime, okStart := parseTimePtr(req.StartTime, "startTime", &fields)
	endTime, okEnd := parseTimePtr(req.EndTime, "endTime", &fields)
	if !ok || !okStart || !okEnd {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", fields...)
		return
	}
	validateQuizSchedule(startTime, endTime, &fields)
	for i, questionID := range req.QuestionIDs {
		if !common.ValidUUID(questionID) {
			fields = append(fields, response.FieldError{Field: "questionIds", Message: "item " + strconv.Itoa(i) + " must be a UUID"})
		}
	}
	if req.ClassID == nil {
		fields = append(fields, response.FieldError{Field: "classId", Message: "required"})
	} else if !common.ValidUUID(*req.ClassID) {
		fields = append(fields, response.FieldError{Field: "classId", Message: "must be a UUID"})
	}
	if req.RemedialQuizID != nil && !common.ValidUUID(*req.RemedialQuizID) {
		fields = append(fields, response.FieldError{Field: "remedialQuizId", Message: "must be a UUID"})
	}
	validateMaxScore(examType, req.MaxScore, &fields)
	validateKKM(req.KKM, &fields)
	if len(fields) > 0 {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", fields...)
		return
	}
	ownerID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	detail, err := h.quiz.CreateQuiz(c.Request.Context(), quizuc.CreateQuizInput{
		SubjectID:      req.SubjectID,
		ClassID:        req.ClassID,
		OwnerID:        ownerID,
		Roles:          roles,
		Title:          req.Title,
		Description:    req.Description,
		ExamType:       examType,
		PublishedAt:    publishedAt,
		StartTime:      startTime,
		EndTime:        endTime,
		RemedialQuizID: req.RemedialQuizID,
		MaxScore:       req.MaxScore,
		KKM:            req.KKM,
		QuestionIDs:    req.QuestionIDs,
	})
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteCreated(c, quizDetailJSON(detail))
}

func validateQuizSchedule(startTime, endTime *time.Time, fields *[]response.FieldError) {
	if startTime == nil {
		*fields = append(*fields, response.FieldError{Field: "startTime", Message: "required"})
	}
	if endTime == nil {
		*fields = append(*fields, response.FieldError{Field: "endTime", Message: "required"})
	}
	if startTime != nil && endTime != nil && !startTime.Before(*endTime) {
		*fields = append(*fields, response.FieldError{Field: "endTime", Message: "must be after startTime"})
	}
}

func validateMaxScore(examType quizdomain.QuizExamType, maxScore *float64, fields *[]response.FieldError) {
	if maxScore == nil {
		return
	}
	if examType != quizdomain.QuizExamTypeRemedial {
		*fields = append(*fields, response.FieldError{Field: "maxScore", Message: "only allowed for remedial quizzes"})
		return
	}
	if *maxScore <= 0 || *maxScore > 100 {
		*fields = append(*fields, response.FieldError{Field: "maxScore", Message: "must be greater than 0 and at most 100"})
	}
}

func validateKKM(kkm *float64, fields *[]response.FieldError) {
	if kkm != nil && (*kkm < 0 || *kkm > 100) {
		*fields = append(*fields, response.FieldError{Field: "kkm", Message: "must be between 0 and 100"})
	}
}

func parseTimePtr(raw *string, field string, fields *[]response.FieldError) (*time.Time, bool) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, true
	}
	value, err := time.Parse(time.RFC3339, strings.TrimSpace(*raw))
	if err != nil {
		*fields = append(*fields, response.FieldError{Field: field, Message: "must be RFC3339 date-time"})
		return nil, false
	}
	return &value, true
}

func (h *QuizHandler) UpdateQuiz(c *gin.Context) {
	quizID := c.Param("quizId")
	if !common.ValidUUID(quizID) {
		common.UUIDError(c, "quizId")
		return
	}
	var req struct {
		SubjectID      string   `json:"subjectId"`
		ClassID        *string  `json:"classId"`
		Title          string   `json:"title"`
		Description    *string  `json:"description"`
		ExamType       string   `json:"examType"`
		PublishedAt    *string  `json:"publishedAt"`
		StartTime      *string  `json:"startTime"`
		EndTime        *string  `json:"endTime"`
		RemedialQuizID *string  `json:"remedialQuizId"`
		MaxScore       *float64 `json:"maxScore"`
		KKM            *float64 `json:"kkm"`
		QuestionIDs    []string `json:"questionIds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ValidationBody(c)
		return
	}
	var fields []response.FieldError
	if !common.ValidUUID(req.SubjectID) {
		fields = append(fields, response.FieldError{Field: "subjectId", Message: "must be a UUID"})
	}
	if strings.TrimSpace(req.Title) == "" {
		fields = append(fields, response.FieldError{Field: "title", Message: "required"})
	}
	examType := quizdomain.QuizExamType(strings.TrimSpace(req.ExamType))
	if !validQuizExamType(examType) {
		fields = append(fields, response.FieldError{Field: "examType", Message: "must be latihan, ulangan_harian, pts, pas, or remedial"})
	}
	publishedAt, ok := parseTimePtr(req.PublishedAt, "publishedAt", &fields)
	startTime, okStart := parseTimePtr(req.StartTime, "startTime", &fields)
	endTime, okEnd := parseTimePtr(req.EndTime, "endTime", &fields)
	if !ok || !okStart || !okEnd {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", fields...)
		return
	}
	validateQuizSchedule(startTime, endTime, &fields)
	for i, questionID := range req.QuestionIDs {
		if !common.ValidUUID(questionID) {
			fields = append(fields, response.FieldError{Field: "questionIds", Message: "item " + strconv.Itoa(i) + " must be a UUID"})
		}
	}
	if req.ClassID == nil {
		fields = append(fields, response.FieldError{Field: "classId", Message: "required"})
	} else if !common.ValidUUID(*req.ClassID) {
		fields = append(fields, response.FieldError{Field: "classId", Message: "must be a UUID"})
	}
	if req.RemedialQuizID != nil && !common.ValidUUID(*req.RemedialQuizID) {
		fields = append(fields, response.FieldError{Field: "remedialQuizId", Message: "must be a UUID"})
	}
	validateMaxScore(examType, req.MaxScore, &fields)
	validateKKM(req.KKM, &fields)
	if len(fields) > 0 {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", fields...)
		return
	}
	userID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	detail, err := h.quiz.UpdateQuiz(c.Request.Context(), quizID, quizuc.UpdateQuizInput{
		SubjectID:      req.SubjectID,
		ClassID:        req.ClassID,
		UserID:         userID,
		Roles:          roles,
		Title:          req.Title,
		Description:    req.Description,
		ExamType:       examType,
		PublishedAt:    publishedAt,
		StartTime:      startTime,
		EndTime:        endTime,
		RemedialQuizID: req.RemedialQuizID,
		MaxScore:       req.MaxScore,
		KKM:            req.KKM,
		QuestionIDs:    req.QuestionIDs,
	})
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, quizDetailJSON(detail))
}

func (h *QuizHandler) DeleteQuiz(c *gin.Context) {
	quizID := c.Param("quizId")
	if !common.ValidUUID(quizID) {
		common.UUIDError(c, "quizId")
		return
	}
	userID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	if err := h.quiz.DeleteQuiz(c.Request.Context(), quizID, userID, roles); err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteNoContent(c)
}

func (h *QuizHandler) ReleaseScores(c *gin.Context) {
	quizID := c.Param("quizId")
	if !common.ValidUUID(quizID) {
		common.UUIDError(c, "quizId")
		return
	}
	userID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	if err := h.quiz.ReleaseScores(c.Request.Context(), quizID, userID, roles); err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteNoContent(c)
}

func (h *QuizHandler) ListQuizzes(c *gin.Context) {
	page, size, ok := common.PageQuery(c)
	if !ok {
		return
	}
	var fields []response.FieldError
	for _, key := range []string{"subjectId", "classId"} {
		if value := c.Query(key); value != "" && !common.ValidUUID(value) {
			fields = append(fields, response.FieldError{Field: key, Message: "must be a UUID"})
		}
	}
	filter := quizdomain.QuizFilter{SubjectID: c.Query("subjectId"), ClassID: c.Query("classId")}
	if raw := strings.TrimSpace(c.Query("examType")); raw != "" {
		filter.ExamType = quizdomain.QuizExamType(raw)
		if !validQuizExamType(filter.ExamType) {
			fields = append(fields, response.FieldError{Field: "examType", Message: "must be latihan, ulangan_harian, pts, pas, or remedial"})
		}
	}
	if raw := strings.TrimSpace(c.Query("status")); raw != "" {
		status := quizdomain.QuizStatus(raw)
		if !validQuizStatus(status) {
			fields = append(fields, response.FieldError{Field: "status", Message: "must be draft, published, active, or ended"})
		} else {
			filter.Status = status
		}
	}
	if len(fields) > 0 {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", fields...)
		return
	}
	userID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	items, total, err := h.quiz.ListQuizzes(c.Request.Context(), filter, userID, roles, page, size)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	out := make([]gin.H, len(items))
	for i, item := range items {
		out[i] = quizSummaryJSON(item)
	}
	response.WriteList(c, out, page, size, total)
}

func (h *QuizHandler) GetQuiz(c *gin.Context) {
	quizID := c.Param("quizId")
	if !common.ValidUUID(quizID) {
		common.UUIDError(c, "quizId")
		return
	}
	attemptID := c.Query("attemptId")
	if attemptID != "" && !common.ValidUUID(attemptID) {
		common.UUIDError(c, "attemptId")
		return
	}
	userID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	detail, err := h.quiz.GetQuizDetail(c.Request.Context(), quizID, attemptID, userID, roles)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, quizDetailJSON(detail))
}

func (h *QuizHandler) StartAttempt(c *gin.Context) {
	quizID := c.Param("quizId")
	if !common.ValidUUID(quizID) {
		common.UUIDError(c, "quizId")
		return
	}
	studentUserID, err := middleware.GetUserID(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	attempt, err := h.quiz.StartAttempt(c.Request.Context(), quizID, studentUserID)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteCreated(c, attemptJSON(attempt))
}

func (h *QuizHandler) SaveAnswer(c *gin.Context) {
	attemptID := c.Param("attemptId")
	if !common.ValidUUID(attemptID) {
		common.UUIDError(c, "attemptId")
		return
	}
	questionNumber, err := strconv.Atoi(c.Param("questionId"))
	if err != nil || questionNumber < 1 {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", response.FieldError{Field: "questionId", Message: "must be a positive integer"})
		return
	}
	var body map[string]json.RawMessage
	if err := c.ShouldBindJSON(&body); err != nil {
		common.ValidationBody(c)
		return
	}
	userAnswer, ok := body["userAnswer"]
	if !ok {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", response.FieldError{Field: "userAnswer", Message: "required"})
		return
	}
	studentUserID, err := middleware.GetUserID(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	result, err := h.answers.SaveAnswer(c.Request.Context(), attemptID, studentUserID, questionNumber, userAnswer)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, gin.H{"questionId": result.QuestionID, "userAnswer": rawJSON(result.UserAnswer), "isCompleted": result.IsCompleted, "updatedAt": result.UpdatedAt})
}

func (h *QuizHandler) SaveImageAnswer(c *gin.Context) {
	attemptID := c.Param("attemptId")
	if !common.ValidUUID(attemptID) {
		common.UUIDError(c, "attemptId")
		return
	}
	questionNumber, err := strconv.Atoi(c.Param("questionId"))
	if err != nil || questionNumber < 1 {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", response.FieldError{Field: "questionId", Message: "must be a positive integer"})
		return
	}
	if h.uploader == nil {
		response.WriteError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAnswerImageBytes+1024)
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			response.WriteError(c, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "image exceeds 10MB limit", response.FieldError{Field: "file", Message: "must be 10MB or smaller"})
			return
		}
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", response.FieldError{Field: "file", Message: "required image file"})
		return
	}
	defer file.Close()
	contentType := header.Header.Get("Content-Type")
	if !allowedAnswerImageType(contentType) {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", response.FieldError{Field: "file", Message: "must be jpeg, png, webp, or gif"})
		return
	}
	if header.Size <= 0 || header.Size > maxAnswerImageBytes {
		response.WriteError(c, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "image exceeds 10MB limit", response.FieldError{Field: "file", Message: "must be 10MB or smaller"})
		return
	}
	asset, err := h.uploader.UploadImage(c.Request.Context(), file, header.Size, contentType)
	if err != nil {
		response.TraceError(c, "quiz.image_upload", err)
		response.WriteError(c, http.StatusBadGateway, "UPLOAD_FAILED", "image upload failed")
		return
	}
	answer, err := json.Marshal(asset.URL)
	if err != nil {
		response.WriteError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}
	studentUserID, err := middleware.GetUserID(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	result, err := h.answers.SaveAnswer(c.Request.Context(), attemptID, studentUserID, questionNumber, answer)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, gin.H{
		"questionId":  result.QuestionID,
		"userAnswer":  rawJSON(result.UserAnswer),
		"isCompleted": result.IsCompleted,
		"updatedAt":   result.UpdatedAt,
		"image": gin.H{
			"url":      asset.URL,
			"publicId": asset.PublicID,
			"format":   asset.Format,
			"bytes":    asset.Bytes,
			"width":    asset.Width,
			"height":   asset.Height,
		},
	})
}

func allowedAnswerImageType(contentType string) bool {
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func (h *QuizHandler) SubmitAttempt(c *gin.Context) {
	attemptID := c.Param("attemptId")
	if !common.ValidUUID(attemptID) {
		common.UUIDError(c, "attemptId")
		return
	}
	studentUserID, err := middleware.GetUserID(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	result, err := h.quiz.SubmitAttempt(c.Request.Context(), attemptID, studentUserID)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, attemptResultJSON(result, false))
}

func (h *QuizHandler) RegradeAttempt(c *gin.Context) {
	attemptID := c.Param("attemptId")
	if !common.ValidUUID(attemptID) {
		common.UUIDError(c, "attemptId")
		return
	}
	result, err := h.quiz.RegradeAttempt(c.Request.Context(), attemptID)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, attemptResultJSON(result, true))
}

func (h *QuizHandler) ListAttempts(c *gin.Context) {
	page, size, ok := common.PageQuery(c)
	if !ok {
		return
	}
	var fields []response.FieldError
	for _, key := range []string{"quizId", "studentUserId"} {
		if value := c.Query(key); value != "" && !common.ValidUUID(value) {
			fields = append(fields, response.FieldError{Field: key, Message: "must be a UUID"})
		}
	}
	filter := quizdomain.AttemptFilter{QuizID: c.Query("quizId"), StudentUserID: c.Query("studentUserId")}
	if raw := strings.TrimSpace(c.Query("status")); raw != "" {
		status := quizdomain.QuizAttemptStatus(raw)
		if !validAttemptStatus(status) {
			fields = append(fields, response.FieldError{Field: "status", Message: "must be in_progress, submitted, or graded"})
		} else {
			filter.Status = status
		}
	}
	if len(fields) > 0 {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", fields...)
		return
	}
	userID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	items, total, err := h.quiz.ListAttempts(c.Request.Context(), filter, userID, roles, page, size)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	out := make([]gin.H, len(items))
	for i, item := range items {
		out[i] = attemptJSON(item)
	}
	response.WriteList(c, out, page, size, total)
}

func (h *QuizHandler) GetAttempt(c *gin.Context) {
	attemptID := c.Param("attemptId")
	if !common.ValidUUID(attemptID) {
		common.UUIDError(c, "attemptId")
		return
	}
	userID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	result, err := h.quiz.GetAttempt(c.Request.Context(), attemptID, userID, roles)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, attemptResultJSON(result, !studentOnly(roles)))
}

func (h *QuizHandler) GradeAnswer(c *gin.Context) {
	attemptID := c.Param("attemptId")
	if !common.ValidUUID(attemptID) {
		common.UUIDError(c, "attemptId")
		return
	}
	answerID := c.Param("answerId")
	if !common.ValidUUID(answerID) {
		common.UUIDError(c, "answerId")
		return
	}
	var req struct {
		IsCorrect *bool    `json:"isCorrect"`
		Score     *float64 `json:"score"`
		Feedback  *string  `json:"feedback"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ValidationBody(c)
		return
	}
	graderID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	result, err := h.quiz.GradeAnswer(c.Request.Context(), attemptID, answerID, graderID, roles, quizuc.GradeInput{IsCorrect: req.IsCorrect, Score: req.Score, Feedback: req.Feedback})
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, gin.H{"answerId": result.AnswerID, "isCorrect": result.IsCorrect, "score": result.Score, "gradedBy": result.GradedBy, "gradedAt": result.GradedAt})
}

func currentUser(c *gin.Context) (string, []string, error) {
	userID, err := middleware.GetUserID(c)
	if err != nil {
		return "", nil, err
	}
	roles, err := middleware.GetUserRoles(c)
	if err != nil {
		return "", nil, err
	}
	return userID, roles, nil
}

func validQuizExamType(examType quizdomain.QuizExamType) bool {
	switch examType {
	case quizdomain.QuizExamTypePractice, quizdomain.QuizExamTypeDailyTest, quizdomain.QuizExamTypeMidterm, quizdomain.QuizExamTypeFinal, quizdomain.QuizExamTypeRemedial:
		return true
	default:
		return false
	}
}

func validQuizStatus(status quizdomain.QuizStatus) bool {
	switch status {
	case quizdomain.QuizStatusDraft, quizdomain.QuizStatusPublished, quizdomain.QuizStatusActive, quizdomain.QuizStatusEnded:
		return true
	default:
		return false
	}
}

func validAttemptStatus(status quizdomain.QuizAttemptStatus) bool {
	switch status {
	case quizdomain.QuizAttemptStatusInProgress, quizdomain.QuizAttemptStatusSubmitted, quizdomain.QuizAttemptStatusGraded:
		return true
	default:
		return false
	}
}

func quizSummaryJSON(item quizdomain.QuizSummary) gin.H {
	return gin.H{"id": item.ID, "title": item.Title, "subjectId": item.SubjectID, "classId": item.ClassID, "description": item.Description, "examType": item.ExamType, "remedialQuizId": item.RemedialQuizID, "maxScore": item.MaxScore, "kkm": item.KKM}
}

func quizDetailJSON(item quizdomain.QuizDetail) gin.H {
	questions := make([]gin.H, len(item.Questions))
	for i, question := range item.Questions {
		options := make([]gin.H, len(question.Options))
		for j, option := range question.Options {
			options[j] = gin.H{"id": option.ID, "label": option.Label}
		}
		questions[i] = gin.H{
			"id":             question.ID,
			"bankQuestionId": question.BankQuestionID,
			"questionNumber": question.QuestionNumber,
			"type":           question.Type,
			"question":       question.Question,
			"options":        options,
		}
	}
	return gin.H{"id": item.ID, "title": item.Title, "subjectId": item.SubjectID, "classId": item.ClassID, "description": item.Description, "examType": item.ExamType, "remedialQuizId": item.RemedialQuizID, "maxScore": item.MaxScore, "publishedAt": item.PublishedAt, "startTime": item.StartTime, "endTime": item.EndTime, "questionCount": item.QuestionCount, "questions": questions}
}

func attemptJSON(item quizdomain.Attempt) gin.H {
	return gin.H{
		"attemptId":     item.AttemptID,
		"quizId":        item.QuizID,
		"quizTitle":     item.QuizTitle,
		"studentUserId": item.StudentUserID,
		"studentName":   item.StudentName,
		"startedAt":     item.StartedAt,
		"submittedAt":   item.SubmittedAt,
		"status":        item.Status,
		"score":         item.Score,
		"lulus":         item.Lulus,
	}
}

func attemptResultJSON(item quizdomain.AttemptResult, includeKey bool) gin.H {
	answers := make([]gin.H, len(item.Answers))
	for i, answer := range item.Answers {
		entry := gin.H{"answerId": answer.AnswerID, "questionId": answer.QuestionID, "questionNumber": answer.QuestionNumber, "type": answer.Type, "userAnswer": rawJSON(answer.UserAnswer), "isCorrect": answer.IsCorrect, "score": answer.Score, "feedback": answer.Feedback, "gradedBy": answer.GradedBy, "gradedAt": answer.GradedAt}
		if includeKey {
			entry["answerKey"] = rawJSON(answer.AnswerKey)
		}
		answers[i] = entry
	}
	out := attemptJSON(item.Attempt)
	out["essayPending"] = item.EssayPending
	out["answers"] = answers
	return out
}

func studentOnly(roles []string) bool {
	for _, role := range roles {
		switch role {
		case "guru_mapel", "guru_wali", "guru_bk", "admin":
			return false
		}
	}
	for _, role := range roles {
		if role == "siswa" {
			return true
		}
	}
	return false
}

func rawJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}
