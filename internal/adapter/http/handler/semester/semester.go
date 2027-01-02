package semester

import (
	"net/http"

	"limen/internal/adapter/http/handler/common"
	"limen/internal/adapter/http/response"
	academicdomain "limen/internal/domain/academic"
	semesteruc "limen/internal/usecase/semester"

	"github.com/gin-gonic/gin"
)

type SemesterHandler struct{ semester *semesteruc.UseCase }

func NewSemesterHandler(semester *semesteruc.UseCase) *SemesterHandler {
	return &SemesterHandler{semester: semester}
}

type request struct {
	AcademicYear *string `json:"academicYear"`
	Term         *int16  `json:"term"`
	StartDate    *string `json:"startDate"`
	EndDate      *string `json:"endDate"`
}

func (r request) input() semesteruc.Input {
	return semesteruc.Input{AcademicYear: r.AcademicYear, Term: r.Term, StartDate: r.StartDate, EndDate: r.EndDate}
}

func (h *SemesterHandler) List(c *gin.Context) {
	page, size, ok := common.PageQuery(c)
	if !ok {
		return
	}
	items, total, err := h.semester.List(c.Request.Context(), page, size)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	out := make([]gin.H, len(items))
	for i, item := range items {
		out[i] = semesterJSON(item)
	}
	response.WriteList(c, out, page, size, total)
}

func (h *SemesterHandler) Create(c *gin.Context) {
	var req request
	if !common.BindJSON(c, &req) {
		return
	}
	out, err := h.semester.Create(c.Request.Context(), req.input())
	if err != nil {
		common.WriteMappedError(c, err, "term")
		return
	}
	response.WriteCreated(c, semesterJSON(out))
}

func (h *SemesterHandler) Update(c *gin.Context) {
	id := c.Param("semesterId")
	if !common.ValidUUID(id) {
		common.UUIDError(c, "semesterId")
		return
	}
	var req request
	if !common.BindJSON(c, &req) {
		return
	}
	if req == (request{}) {
		response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", response.FieldError{Field: "request", Message: "at least one field is required"})
		return
	}
	out, err := h.semester.Update(c.Request.Context(), id, req.input())
	if err != nil {
		common.WriteMappedError(c, err, "term")
		return
	}
	response.WriteOK(c, semesterJSON(out))
}

func (h *SemesterHandler) Delete(c *gin.Context) {
	id := c.Param("semesterId")
	if !common.ValidUUID(id) {
		common.UUIDError(c, "semesterId")
		return
	}
	if err := h.semester.Delete(c.Request.Context(), id); err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteNoContent(c)
}

func semesterJSON(item academicdomain.Semester) gin.H {
	return gin.H{"id": item.ID, "academicYear": item.AcademicYear, "term": item.Term, "startDate": item.StartDate.Format("2006-01-02"), "endDate": item.EndDate.Format("2006-01-02")}
}
