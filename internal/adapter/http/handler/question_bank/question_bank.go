package question_bank

import (
	"encoding/json"
	"limen/internal/adapter/http/handler/common"
	"net/http"
	"strings"

	"limen/internal/adapter/http/middleware"
	"limen/internal/adapter/http/response"
	quizdomain "limen/internal/domain/quiz"
	questionbankuc "limen/internal/usecase/question_bank"

	"github.com/gin-gonic/gin"
)

type QuestionBankHandler struct{ questionbank *questionbankuc.UseCase }

func NewQuestionBankHandler(questionbank *questionbankuc.UseCase) *QuestionBankHandler {
	return &QuestionBankHandler{questionbank: questionbank}
}

func (h *QuestionBankHandler) ListBanks(c *gin.Context) {
	page, size, ok := common.PageQuery(c)
	if !ok {
		return
	}
	for _, key := range []string{"subjectId", "ownerId"} {
		if value := c.Query(key); value != "" && !common.ValidUUID(value) {
			common.UUIDError(c, key)
			return
		}
	}
	filter := quizdomain.QuestionBankFilter{SubjectID: c.Query("subjectId"), OwnerID: c.Query("ownerId")}
	if raw := strings.TrimSpace(c.Query("scope")); raw != "" {
		if raw != string(quizdomain.QuestionBankScopePractice) && raw != string(quizdomain.QuestionBankScopeExam) {
			response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", response.FieldError{Field: "scope", Message: "must be latihan or ujian"})
			return
		}
		filter.Scope = quizdomain.QuestionBankScope(raw)
	}
	items, total, err := h.questionbank.ListBanks(c.Request.Context(), filter, page, size)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	out := make([]gin.H, len(items))
	for i, item := range items {
		out[i] = questionBankJSON(item)
	}
	response.WriteList(c, out, page, size, total)
}

func (h *QuestionBankHandler) CreateBank(c *gin.Context) {
	var req struct {
		Name      string `json:"name"`
		SubjectID string `json:"subjectId"`
		Scope     string `json:"scope"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ValidationBody(c)
		return
	}
	var fields []response.FieldError
	if strings.TrimSpace(req.Name) == "" {
		fields = append(fields, response.FieldError{Field: "name", Message: "required"})
	}
	if !common.ValidUUID(req.SubjectID) {
		fields = append(fields, response.FieldError{Field: "subjectId", Message: "must be a UUID"})
	}
	scope := quizdomain.QuestionBankScope(strings.TrimSpace(req.Scope))
	if scope != quizdomain.QuestionBankScopePractice && scope != quizdomain.QuestionBankScopeExam {
		fields = append(fields, response.FieldError{Field: "scope", Message: "must be latihan or ujian"})
	}
	if len(fields) > 0 {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", fields...)
		return
	}
	ownerID, err := middleware.GetUserID(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	item, err := h.questionbank.CreateBank(c.Request.Context(), req.Name, req.SubjectID, ownerID, scope)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteCreated(c, questionBankJSON(item))
}

func (h *QuestionBankHandler) ListQuestions(c *gin.Context) {
	bankID := c.Param("bankId")
	if !common.ValidUUID(bankID) {
		common.UUIDError(c, "bankId")
		return
	}
	page, size, ok := common.PageQuery(c)
	if !ok {
		return
	}
	items, total, err := h.questionbank.ListQuestions(c.Request.Context(), bankID, page, size)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	out := make([]gin.H, len(items))
	for i, item := range items {
		out[i] = questionJSON(item)
	}
	response.WriteList(c, out, page, size, total)
}

func (h *QuestionBankHandler) CreateQuestion(c *gin.Context) {
	bankID := c.Param("bankId")
	if !common.ValidUUID(bankID) {
		common.UUIDError(c, "bankId")
		return
	}
	input, ok := bindQuestionInput(c)
	if !ok {
		return
	}
	item, err := h.questionbank.CreateQuestion(c.Request.Context(), bankID, input)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteCreated(c, questionJSON(item))
}

func (h *QuestionBankHandler) UpdateQuestion(c *gin.Context) {
	questionID := c.Param("questionId")
	if !common.ValidUUID(questionID) {
		common.UUIDError(c, "questionId")
		return
	}
	input, ok := bindQuestionInput(c)
	if !ok {
		return
	}
	item, err := h.questionbank.UpdateQuestion(c.Request.Context(), questionID, input)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, questionJSON(item))
}

func (h *QuestionBankHandler) DeleteQuestion(c *gin.Context) {
	questionID := c.Param("questionId")
	if !common.ValidUUID(questionID) {
		common.UUIDError(c, "questionId")
		return
	}
	if err := h.questionbank.DeleteQuestion(c.Request.Context(), questionID); err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteNoContent(c)
}

func (h *QuestionBankHandler) GetBank(c *gin.Context) {
	bankID := c.Param("bankId")
	if !common.ValidUUID(bankID) {
		common.UUIDError(c, "bankId")
		return
	}
	item, err := h.questionbank.GetBank(c.Request.Context(), bankID)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, questionBankJSON(item))
}

func (h *QuestionBankHandler) UpdateBank(c *gin.Context) {
	bankID := c.Param("bankId")
	if !common.ValidUUID(bankID) {
		common.UUIDError(c, "bankId")
		return
	}
	var req struct {
		Name      string `json:"name"`
		SubjectID string `json:"subjectId"`
		Scope     string `json:"scope"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ValidationBody(c)
		return
	}
	var fields []response.FieldError
	if strings.TrimSpace(req.Name) == "" {
		fields = append(fields, response.FieldError{Field: "name", Message: "required"})
	}
	if !common.ValidUUID(req.SubjectID) {
		fields = append(fields, response.FieldError{Field: "subjectId", Message: "must be a UUID"})
	}
	scope := quizdomain.QuestionBankScope(strings.TrimSpace(req.Scope))
	if scope != quizdomain.QuestionBankScopePractice && scope != quizdomain.QuestionBankScopeExam {
		fields = append(fields, response.FieldError{Field: "scope", Message: "must be latihan or ujian"})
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
	item, err := h.questionbank.UpdateBank(c.Request.Context(), bankID, userID, roles, req.Name, req.SubjectID, scope)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, questionBankJSON(item))
}

func (h *QuestionBankHandler) DeleteBank(c *gin.Context) {
	bankID := c.Param("bankId")
	if !common.ValidUUID(bankID) {
		common.UUIDError(c, "bankId")
		return
	}
	userID, roles, err := currentUser(c)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	if err := h.questionbank.DeleteBank(c.Request.Context(), bankID, userID, roles); err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteNoContent(c)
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

func bindQuestionInput(c *gin.Context) (questionbankuc.QuestionInput, bool) {
	var req struct {
		Type      string          `json:"type"`
		Body      string          `json:"body"`
		Points    float64         `json:"points"`
		Options   json.RawMessage `json:"options"`
		AnswerKey json.RawMessage `json:"answerKey"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ValidationBody(c)
		return questionbankuc.QuestionInput{}, false
	}
	var fields []response.FieldError
	if !validQuestionType(quizdomain.QuestionType(strings.TrimSpace(req.Type))) {
		fields = append(fields, response.FieldError{Field: "type", Message: "invalid question type"})
	}
	if strings.TrimSpace(req.Body) == "" {
		fields = append(fields, response.FieldError{Field: "body", Message: "required"})
	}
	if req.Points < 0 {
		fields = append(fields, response.FieldError{Field: "points", Message: "must not be negative"})
	}
	if len(fields) > 0 {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", fields...)
		return questionbankuc.QuestionInput{}, false
	}
	return questionbankuc.QuestionInput{Type: quizdomain.QuestionType(strings.TrimSpace(req.Type)), Body: req.Body, Points: req.Points, Options: req.Options, AnswerKey: req.AnswerKey}, true
}

func validQuestionType(value quizdomain.QuestionType) bool {
	switch value {
	case quizdomain.QuestionTypeMultipleChoice, quizdomain.QuestionTypeMultipleSelect, quizdomain.QuestionTypeTrueFalse, quizdomain.QuestionTypeRange, quizdomain.QuestionTypeEssay, quizdomain.QuestionTypeImage:
		return true
	default:
		return false
	}
}

func questionBankJSON(item quizdomain.QuestionBankDetail) gin.H {
	return gin.H{"id": item.ID, "name": item.Name, "subjectId": item.SubjectID, "scope": item.Scope, "ownerId": item.OwnerID, "questionCount": item.QuestionCount}
}

func questionJSON(item quizdomain.Question) gin.H {
	return gin.H{"id": item.ID, "bankId": item.BankID, "type": item.Type, "body": item.Body, "points": item.Points, "options": item.Options, "answerKey": item.AnswerKey}
}
