package attendance

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"limen/internal/adapter/http/handler/common"
	"limen/internal/adapter/http/middleware"
	"limen/internal/adapter/http/response"
	"limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"
	attendanceuc "limen/internal/usecase/attendance"
)

type Handler struct {
	uc       *attendanceuc.UseCase
	holidays attendancedomain.HolidayRepository
}

func NewHandler(uc *attendanceuc.UseCase, holidays attendancedomain.HolidayRepository) *Handler {
	return &Handler{uc: uc, holidays: holidays}
}

func hasRole(c *gin.Context, roles ...string) bool {
	have, _ := middleware.GetUserRoles(c)
	for _, h := range have {
		for _, r := range roles {
			if h == r {
				return true
			}
		}
	}
	return false
}

// studentOnly is true for callers who may see only their own attendance.
func studentOnly(c *gin.Context) bool {
	return hasRole(c, "siswa") && !hasRole(c, "admin", "guru_mapel", "guru_wali", "guru_bk")
}

func actorOf(c *gin.Context) attendanceuc.Actor {
	id, _ := middleware.GetUserID(c)
	return attendanceuc.Actor{UserID: id, IsAdmin: hasRole(c, "admin")}
}

func validationField(c *gin.Context, field, msg string) {
	response.WriteError(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "validation failed", response.FieldError{Field: field, Message: msg})
}

func parseDate(raw string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", raw)
	return t, err == nil
}

func recordJSON(r attendancedomain.AttendanceRecord) gin.H {
	return gin.H{
		"id": r.ID, "subjectUserId": r.SubjectUserID, "date": r.AttendanceDate.Format("2006-01-02"),
		"status": r.Status, "source": r.Source, "checkInAt": r.CheckInAt, "lateMinutes": r.LateMinutes,
		"note": r.Note, "updatedAt": r.UpdatedAt,
	}
}

func correctionJSON(x attendancedomain.AttendanceCorrection) gin.H {
	return gin.H{
		"id": x.ID, "attendanceRecordId": x.AttendanceRecordID, "requestedBy": x.RequestedBy, "reason": x.Reason,
		"oldStatus": x.OldStatus, "newStatus": x.NewStatus, "status": x.Status, "reviewNote": x.ReviewNote,
		"reviewedBy": x.ReviewedBy, "reviewedAt": x.ReviewedAt, "createdAt": x.CreatedAt,
	}
}

func (h *Handler) List(c *gin.Context) {
	page, pageSize, ok := common.PageQuery(c)
	if !ok {
		return
	}
	var f attendancedomain.RecordFilter
	for _, k := range []string{"classId", "subjectUserId"} {
		if v := c.Query(k); v != "" && !common.ValidUUID(v) {
			common.UUIDError(c, k)
			return
		}
	}
	f.ClassID, f.SubjectUserID = c.Query("classId"), c.Query("subjectUserId")
	for key, dst := range map[string]**time.Time{"date": &f.Date, "dateFrom": &f.DateFrom, "dateTo": &f.DateTo} {
		if raw := strings.TrimSpace(c.Query(key)); raw != "" {
			t, ok := parseDate(raw)
			if !ok {
				validationField(c, key, "must be a date (YYYY-MM-DD)")
				return
			}
			*dst = &t
		}
	}
	if s := c.Query("status"); s != "" {
		switch attendancedomain.AttendanceStatus(s) {
		case attendancedomain.AttendanceStatusPresent, attendancedomain.AttendanceStatusLate, attendancedomain.AttendanceStatusExcused, attendancedomain.AttendanceStatusSick, attendancedomain.AttendanceStatusAbsent:
			f.Status = attendancedomain.AttendanceStatus(s)
		default:
			validationField(c, "status", "invalid status")
			return
		}
	}
	if studentOnly(c) {
		self, _ := middleware.GetUserID(c)
		if f.SubjectUserID != "" && f.SubjectUserID != self {
			response.WriteError(c, http.StatusForbidden, "FORBIDDEN", "insufficient permissions")
			return
		}
		f.SubjectUserID, f.ClassID = self, ""
	}
	items, total, err := h.uc.List(c.Request.Context(), f, page, pageSize)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	out := make([]gin.H, len(items))
	for i, it := range items {
		row := recordJSON(it.AttendanceRecord)
		row["studentName"], row["classId"], row["className"] = it.StudentName, it.ClassID, it.ClassName
		out[i] = row
	}
	response.WriteList(c, out, page, pageSize, total)
}

func (h *Handler) Get(c *gin.Context) {
	id := c.Param("recordId")
	if !common.ValidUUID(id) {
		common.UUIDError(c, "recordId")
		return
	}
	d, err := h.uc.Detail(c.Request.Context(), id)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	if self, _ := middleware.GetUserID(c); studentOnly(c) && d.Record.SubjectUserID != self {
		response.WriteError(c, http.StatusNotFound, "NOT_FOUND", "resource not found")
		return
	}
	events := make([]gin.H, len(d.Events))
	for i, e := range d.Events {
		events[i] = gin.H{"id": e.ID, "deviceId": e.DeviceID, "eventType": e.EventType, "occurredAt": e.OccurredAt}
	}
	corr := make([]gin.H, len(d.Corrections))
	for i, x := range d.Corrections {
		corr[i] = correctionJSON(x)
	}
	body := recordJSON(d.Record)
	body["events"], body["corrections"] = events, corr
	response.WriteOK(c, body)
}

func (h *Handler) Fill(c *gin.Context) {
	userID := c.Param("userId")
	if !common.ValidUUID(userID) {
		common.UUIDError(c, "userId")
		return
	}
	date, ok := parseDate(c.Param("date"))
	if !ok {
		validationField(c, "date", "must be a date (YYYY-MM-DD)")
		return
	}
	var req struct {
		Status string  `json:"status"`
		Note   *string `json:"note"`
	}
	if !common.BindJSON(c, &req) {
		return
	}
	rec, err := h.uc.FillManual(c.Request.Context(), actorOf(c), userID, date, attendancedomain.AttendanceStatus(req.Status), req.Note)
	if err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			response.WriteError(c, http.StatusConflict, "ALREADY_RECORDED", "attendance already recorded; submit a correction instead")
			return
		}
		if errors.Is(err, domain.ErrInvalid) {
			validationField(c, "status", "must be izin or sakit, and the date must not be in the future")
			return
		}
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, recordJSON(rec))
}

func (h *Handler) ListCorrections(c *gin.Context) {
	status := attendancedomain.CorrectionStatus(c.Query("status"))
	switch status {
	case "", attendancedomain.CorrectionStatusPending, attendancedomain.CorrectionStatusApproved, attendancedomain.CorrectionStatusRejected:
	default:
		validationField(c, "status", "must be pending, approved or rejected")
		return
	}
	items, err := h.uc.ListCorrections(c.Request.Context(), actorOf(c), status)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	out := make([]gin.H, len(items))
	for i, x := range items {
		out[i] = correctionJSON(x)
	}
	response.WriteOK(c, out)
}

func (h *Handler) CreateCorrection(c *gin.Context) {
	var req struct {
		AttendanceRecordID string `json:"attendanceRecordId"`
		NewStatus          string `json:"newStatus"`
		Reason             string `json:"reason"`
	}
	if !common.BindJSON(c, &req) {
		return
	}
	if !common.ValidUUID(req.AttendanceRecordID) {
		common.UUIDError(c, "attendanceRecordId")
		return
	}
	out, err := h.uc.RequestCorrection(c.Request.Context(), actorOf(c), req.AttendanceRecordID, attendancedomain.AttendanceStatus(req.NewStatus), req.Reason)
	if err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			response.WriteError(c, http.StatusConflict, "CORRECTION_PENDING", "a correction for this record is already pending")
			return
		}
		common.WriteMappedError(c, err)
		return
	}
	response.WriteCreated(c, correctionJSON(out))
}

func (h *Handler) review(c *gin.Context, approve bool) {
	id := c.Param("correctionId")
	if !common.ValidUUID(id) {
		common.UUIDError(c, "correctionId")
		return
	}
	var req struct {
		ReviewNote string `json:"reviewNote"`
	}
	_ = c.ShouldBindJSON(&req)
	if !approve && strings.TrimSpace(req.ReviewNote) == "" {
		validationField(c, "reviewNote", "required")
		return
	}
	admin, _ := middleware.GetUserID(c)
	out, err := h.uc.Review(c.Request.Context(), admin, id, approve, req.ReviewNote)
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			response.WriteError(c, http.StatusConflict, "CORRECTION_REVIEWED", "correction was already reviewed")
			return
		}
		common.WriteMappedError(c, err)
		return
	}
	response.WriteOK(c, correctionJSON(out))
}

func (h *Handler) Approve(c *gin.Context) { h.review(c, true) }
func (h *Handler) Reject(c *gin.Context)  { h.review(c, false) }

func (h *Handler) ListHolidays(c *gin.Context) {
	year := 0
	if raw := c.Query("year"); raw != "" {
		t, err := time.Parse("2006", raw)
		if err != nil {
			validationField(c, "year", "must be YYYY")
			return
		}
		year = t.Year()
	}
	items, err := h.holidays.List(c.Request.Context(), year)
	if err != nil {
		common.WriteMappedError(c, err)
		return
	}
	out := make([]gin.H, len(items))
	for i, x := range items {
		out[i] = gin.H{"date": x.Date.Format("2006-01-02"), "name": x.Name}
	}
	response.WriteOK(c, out)
}

func (h *Handler) CreateHoliday(c *gin.Context) {
	var req struct {
		Date string `json:"date"`
		Name string `json:"name"`
	}
	if !common.BindJSON(c, &req) {
		return
	}
	date, ok := parseDate(req.Date)
	if !ok {
		validationField(c, "date", "must be a date (YYYY-MM-DD)")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		validationField(c, "name", "required")
		return
	}
	actor, _ := middleware.GetUserID(c)
	if err := h.holidays.Create(c.Request.Context(), attendancedomain.Holiday{Date: date, Name: strings.TrimSpace(req.Name), CreatedBy: &actor}); err != nil {
		common.WriteMappedError(c, err, "date")
		return
	}
	response.WriteCreated(c, gin.H{"date": req.Date, "name": strings.TrimSpace(req.Name)})
}

func (h *Handler) DeleteHoliday(c *gin.Context) {
	date, ok := parseDate(c.Param("date"))
	if !ok {
		validationField(c, "date", "must be a date (YYYY-MM-DD)")
		return
	}
	if err := h.holidays.Delete(c.Request.Context(), date); err != nil {
		common.WriteMappedError(c, err)
		return
	}
	response.WriteNoContent(c)
}
