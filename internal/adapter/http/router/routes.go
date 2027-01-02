package router

import (
	"limen/internal/adapter/http/handler/academic"
	"limen/internal/adapter/http/handler/admin"
	"limen/internal/adapter/http/handler/aptitude"
	"limen/internal/adapter/http/handler/assessment"
	"limen/internal/adapter/http/handler/assignment"
	attendancehandler "limen/internal/adapter/http/handler/attendance"
	authhandler "limen/internal/adapter/http/handler/auth"
	"limen/internal/adapter/http/handler/counseling"
	"limen/internal/adapter/http/handler/fingerprint"
	"limen/internal/adapter/http/handler/notification"
	"limen/internal/adapter/http/handler/question_bank"
	"limen/internal/adapter/http/handler/quiz"
	"limen/internal/adapter/http/handler/report"
	"limen/internal/adapter/http/handler/schedule"
	"limen/internal/adapter/http/handler/semester"
	"limen/internal/adapter/http/middleware"
	postgresacademic "limen/internal/adapter/persistence/postgres/academic"
	postgresassessment "limen/internal/adapter/persistence/postgres/assessment"
	postgresassignment "limen/internal/adapter/persistence/postgres/assignment"
	postgresattendance "limen/internal/adapter/persistence/postgres/attendance"
	postgresaudit "limen/internal/adapter/persistence/postgres/audit"
	postgrescounseling "limen/internal/adapter/persistence/postgres/counseling"
	postgresfingerprint "limen/internal/adapter/persistence/postgres/fingerprint"
	postgresquiz "limen/internal/adapter/persistence/postgres/quiz"
	postgresreports "limen/internal/adapter/persistence/postgres/reports"
	postgresuser "limen/internal/adapter/persistence/postgres/user"
	cloudinarystorage "limen/internal/adapter/storage/cloudinary"
	fingerprintdomain "limen/internal/domain/fingerprint"
	"limen/internal/platform/cache"
	"limen/internal/platform/config"
	academicuc "limen/internal/usecase/academic"
	aptitudeuc "limen/internal/usecase/aptitude"
	assessmentuc "limen/internal/usecase/assessment"
	assignmentuc "limen/internal/usecase/assignment"
	"limen/internal/usecase/auth"
	counselinguc "limen/internal/usecase/counseling"
	deviceuc "limen/internal/usecase/device"
	fingerprintuc "limen/internal/usecase/fingerprint"
	notificationuc "limen/internal/usecase/notification"
	questionbankuc "limen/internal/usecase/question_bank"
	quizuc "limen/internal/usecase/quiz"
	reportsuc "limen/internal/usecase/reports"
	scheduleuc "limen/internal/usecase/schedule"
	semesteruc "limen/internal/usecase/semester"
	settingsuc "limen/internal/usecase/settings"
	useruc "limen/internal/usecase/user"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"gorm.io/gorm"
)

func New(postgresDB *gorm.DB, redisClient *redis.Client, cacheClient cache.Cache, cfg *config.Config, logger *logrus.Logger, fingerprintGateway fingerprintdomain.Gateway) *gin.Engine {
	router := gin.New()
	if cfg.OtelEnabled {
		router.Use(otelgin.Middleware(cfg.OtelServiceName))
	}
	router.Use(middleware.RequestID(), gin.Recovery(), middleware.RequestLogger(logger), middleware.CORS(cfg.CorsAllowedOrigins))

	userRepo := postgresuser.NewUserRepository(postgresDB)
	userRoleRepo := postgresuser.NewUserRoleRepository(postgresDB)
	sessionRepo := postgresuser.NewSessionRepository(postgresDB)
	studentRepo := postgresacademic.NewStudentRepository(postgresDB)

	authUseCase := auth.NewUseCase(userRepo, userRoleRepo, sessionRepo, logger)

	authHandler := authhandler.NewAuthHandler(authUseCase)
	authMiddleware := middleware.NewAuthMiddleware(sessionRepo, userRoleRepo)

	v1 := router.Group("/api/v1")
	v1.Use(middleware.RateLimiterMiddleware(redisClient, middleware.CustomRateLimiter(300, 100)))

	loginIPLimiter := middleware.ScopedIPRateLimiterMiddleware(redisClient, middleware.CustomRateLimiter(60, 1), "login")
	loginAccountLimiter := middleware.IdentifierRateLimiterMiddleware(redisClient, middleware.LoginEmailRateLimiter().WithFailClosed())
	v1.POST("/auth/login", loginIPLimiter, loginAccountLimiter, authHandler.Login)
	v1.POST("/auth/logout", authMiddleware.Authenticate(), authMiddleware.RequireCSRF(), authHandler.Logout)
	v1.GET("/auth/me", authMiddleware.Authenticate(), authHandler.Me)

	passwordResetLimiter := middleware.UserOperationRateLimiterMiddleware(redisClient, middleware.StrictRateLimiter().WithFailClosed(), "password_reset")
	v1.POST("/users/:userId/password-reset", authMiddleware.Authenticate(), authMiddleware.RequireCSRF(), authMiddleware.RequireRole("admin"), passwordResetLimiter, authHandler.ResetPassword)

	settingsRepo := postgresattendance.NewSchoolSettingsRepository(postgresDB)
	deviceRepo := postgresattendance.NewDeviceRepository(postgresDB)
	adminHandler := admin.NewAdminHandler(settingsuc.NewUseCase(settingsRepo, cacheClient, cfg.CacheTTLSchoolSettings, logger), deviceuc.NewUseCase(deviceRepo, cacheClient, cfg.CacheTTLAcademic, logger), useruc.NewUseCase(userRepo, userRoleRepo, sessionRepo, logger))

	writeLimiter := middleware.UserOperationRateLimiterMiddleware(redisClient, middleware.ConservativeRateLimiter(), "write")
	sensitiveReadLimiter := middleware.UserOperationRateLimiterMiddleware(redisClient, middleware.ModerateRateLimiter(), "read_sensitive")
	masterReadLimiter := middleware.UserOperationRateLimiterMiddleware(redisClient, middleware.GenerousRateLimiter(), "read_master")

	adminRead := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireRole("admin"))
	adminWrite := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireCSRF(), authMiddleware.RequireRole("admin"))
	teacherAdminRead := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireRole("guru_mapel", "guru_wali", "guru_bk", "admin"))
	teacherAdminWrite := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireCSRF(), authMiddleware.RequireRole("guru_mapel", "guru_wali", "guru_bk", "admin"))
	counselingWrite := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireCSRF(), authMiddleware.RequireRole("guru_wali", "guru_bk"))
	studentWrite := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireCSRF(), authMiddleware.RequireRole("siswa"))
	authRead := v1.Group("", authMiddleware.Authenticate())
	authWrite := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireCSRF())

	adminRead.GET("/settings/school", masterReadLimiter, adminHandler.GetSettings)
	adminWrite.PUT("/settings/school", writeLimiter, adminHandler.UpdateSettings)

	adminRead.GET("/devices", masterReadLimiter, adminHandler.ListDevices)
	adminWrite.POST("/devices", writeLimiter, adminHandler.CreateDevice)
	adminWrite.PUT("/devices/:deviceId", writeLimiter, adminHandler.UpdateDevice)

	teacherAdminRead.GET("/users", sensitiveReadLimiter, adminHandler.ListUsers)
	adminWrite.POST("/users", writeLimiter, adminHandler.CreateUser)
	teacherAdminRead.GET("/users/:userId", sensitiveReadLimiter, adminHandler.GetUser)
	adminWrite.PUT("/users/:userId", writeLimiter, adminHandler.UpdateUser)

	academicHandler := academic.NewAcademicHandler(academicuc.NewUseCase(
		postgresacademic.NewClassRepository(postgresDB),
		postgresacademic.NewSubjectRepository(postgresDB),
		postgresacademic.NewTeachingAssignmentRepository(postgresDB),
		userRepo,
		studentRepo,
		postgresacademic.NewQueryRepository(postgresDB),
		cacheClient,
		cfg.CacheTTLAcademic,
		logger,
	))

	authRead.GET("/classes", masterReadLimiter, academicHandler.ListClasses)
	adminWrite.POST("/classes", writeLimiter, academicHandler.CreateClass)
	adminWrite.PUT("/classes/:classId", writeLimiter, academicHandler.UpdateClass)

	authRead.GET("/subjects", masterReadLimiter, academicHandler.ListSubjects)
	adminWrite.POST("/subjects", writeLimiter, academicHandler.CreateSubject)

	teacherAdminRead.GET("/students", sensitiveReadLimiter, academicHandler.ListStudents)
	authRead.GET("/students/:studentId", sensitiveReadLimiter, academicHandler.GetStudent)
	adminWrite.PATCH("/students/:studentId", writeLimiter, academicHandler.UpdateStudent)

	semesterRepo := postgresacademic.NewSemesterRepository(postgresDB)
	semesterHandler := semester.NewSemesterHandler(semesteruc.NewUseCase(semesterRepo, logger))

	authRead.GET("/semesters", masterReadLimiter, semesterHandler.List)
	adminWrite.POST("/semesters", writeLimiter, semesterHandler.Create)
	adminWrite.PUT("/semesters/:semesterId", writeLimiter, semesterHandler.Update)
	adminWrite.DELETE("/semesters/:semesterId", writeLimiter, semesterHandler.Delete)

	scheduleHandler := schedule.NewScheduleHandler(scheduleuc.NewUseCase(
		postgresacademic.NewScheduleRepository(postgresDB),
		semesterRepo,
		postgresacademic.NewClassRepository(postgresDB),
		postgresacademic.NewSubjectRepository(postgresDB),
		userRepo,
		cacheClient,
		cfg.CacheTTLSchedules,
		logger,
	))

	authRead.GET("/schedules", masterReadLimiter, scheduleHandler.ListSchedules)
	adminWrite.POST("/schedules", writeLimiter, scheduleHandler.CreateSchedule)
	adminWrite.PUT("/schedules/:scheduleId", writeLimiter, scheduleHandler.UpdateSchedule)
	adminWrite.DELETE("/schedules/:scheduleId", writeLimiter, scheduleHandler.DeleteSchedule)

	authRead.GET("/teaching-assignments", masterReadLimiter, academicHandler.ListAssignments)
	adminWrite.POST("/teaching-assignments", writeLimiter, academicHandler.CreateAssignment)

	assessmentHandler := assessment.NewAssessmentHandler(assessmentuc.NewUseCase(
		postgresassessment.NewAssessmentRepository(postgresDB),
		postgresassessment.NewAssessmentScoreRepository(postgresDB),
		postgresacademic.NewClassRepository(postgresDB),
		postgresacademic.NewSubjectRepository(postgresDB),
		studentRepo,
		userRepo,
		logger,
	))

	teacherAdminRead.GET("/assessments", masterReadLimiter, assessmentHandler.List)
	teacherAdminWrite.POST("/assessments", writeLimiter, assessmentHandler.Create)
	teacherAdminRead.GET("/assessments/:assessmentId/scores", sensitiveReadLimiter, assessmentHandler.ListScores)
	teacherAdminWrite.PUT("/assessments/:assessmentId/scores/:studentUserId", writeLimiter, assessmentHandler.UpsertScore)

	aptitudeHandler := aptitude.NewAptitudeHandler(aptitudeuc.NewUseCase(
		postgrescounseling.NewAptitudeResultRepository(postgresDB),
		postgrescounseling.NewTargetMajorRepository(postgresDB),
		postgrescounseling.NewPassingGradeRepository(postgresDB),
		studentRepo,
		cacheClient,
		cfg.CacheTTLPassingGrades,
		logger,
	))

	authRead.GET("/students/:studentId/aptitude-results", authMiddleware.RequireRole("siswa", "guru_wali", "guru_bk", "admin"), sensitiveReadLimiter, aptitudeHandler.ListAptitudeResults)
	authWrite.POST("/students/:studentId/target-majors", authMiddleware.RequireRole("siswa", "admin"), writeLimiter, aptitudeHandler.CreateTargetMajor)
	authRead.GET("/passing-grades", masterReadLimiter, aptitudeHandler.ListPassingGrades)
	authRead.GET("/passing-grades/:passingGradeId", masterReadLimiter, aptitudeHandler.GetPassingGrade)

	counselingHandler := counseling.NewCounselingHandler(counselinguc.NewUseCase(
		postgrescounseling.NewCounselingNoteRepository(postgresDB),
		postgrescounseling.NewCounselingFollowupRepository(postgresDB),
		studentRepo,
		logger,
	))

	authRead.GET("/counseling-notes", authMiddleware.RequireRole("guru_wali", "guru_bk", "admin"), sensitiveReadLimiter, counselingHandler.ListNotes)
	counselingWrite.POST("/counseling-notes", writeLimiter, counselingHandler.CreateNote)
	counselingWrite.PUT("/counseling-notes/:noteId", writeLimiter, counselingHandler.UpdateNote)
	counselingWrite.POST("/counseling-notes/:noteId/followups", writeLimiter, counselingHandler.AddFollowup)

	reportHandler := report.NewReportsHandler(reportsuc.NewUseCase(
		postgresreports.NewQueryRepository(postgresDB),
		studentRepo,
		logger,
	))

	authRead.GET("/reports/attendance", sensitiveReadLimiter, reportHandler.Attendance)
	teacherAdminRead.GET("/reports/grades", sensitiveReadLimiter, reportHandler.Grades)
	authRead.GET("/students/:studentId/report-card", sensitiveReadLimiter, reportHandler.ReportCard)

	assignmentHandler := assignment.NewAssignmentHandler(assignmentuc.NewUseCase(
		postgresassignment.NewAssignmentRepository(postgresDB),
		postgresassignment.NewAssignmentSubmissionRepository(postgresDB),
		postgresacademic.NewClassRepository(postgresDB),
		postgresacademic.NewSubjectRepository(postgresDB),
		studentRepo,
		userRepo,
		logger,
	))

	authRead.GET("/assignments", sensitiveReadLimiter, assignmentHandler.List)
	teacherAdminWrite.POST("/assignments", writeLimiter, assignmentHandler.Create)
	teacherAdminWrite.PUT("/assignments/:assignmentId", writeLimiter, assignmentHandler.Update)
	teacherAdminRead.GET("/assignments/:assignmentId/submissions", sensitiveReadLimiter, assignmentHandler.ListSubmissions)
	teacherAdminWrite.PUT("/assignments/:assignmentId/submissions/:studentUserId", writeLimiter, assignmentHandler.GradeSubmission)

	questionBankHandler := question_bank.NewQuestionBankHandler(questionbankuc.NewUseCase(
		postgresquiz.NewQuestionBankRepository(postgresDB),
		postgresquiz.NewQuestionRepository(postgresDB),
		postgresacademic.NewSubjectRepository(postgresDB),
		logger,
	))

	teacherAdminRead.GET("/question-banks", sensitiveReadLimiter, questionBankHandler.ListBanks)
	teacherAdminWrite.POST("/question-banks", writeLimiter, questionBankHandler.CreateBank)
	teacherAdminRead.GET("/question-banks/:bankId", sensitiveReadLimiter, questionBankHandler.GetBank)
	teacherAdminWrite.PUT("/question-banks/:bankId", writeLimiter, questionBankHandler.UpdateBank)
	teacherAdminWrite.DELETE("/question-banks/:bankId", writeLimiter, questionBankHandler.DeleteBank)
	teacherAdminRead.GET("/question-banks/:bankId/questions", sensitiveReadLimiter, questionBankHandler.ListQuestions)
	teacherAdminWrite.POST("/question-banks/:bankId/questions", writeLimiter, questionBankHandler.CreateQuestion)
	teacherAdminWrite.PUT("/questions/:questionId", writeLimiter, questionBankHandler.UpdateQuestion)
	teacherAdminWrite.DELETE("/questions/:questionId", writeLimiter, questionBankHandler.DeleteQuestion)

	var imageUploader cloudinarystorage.Uploader
	if uploader, err := cloudinarystorage.NewFromEnv(); err != nil {
		logger.WithError(err).Warn("cloudinary uploader unavailable")
	} else {
		imageUploader = uploader
	}
	quizHandler := quiz.NewQuizHandlerWithUploader(quizuc.NewUseCase(
		postgresquiz.NewQuizRepository(postgresDB),
		postgresquiz.NewQuestionRepository(postgresDB),
		postgresquiz.NewQuizQuestionRepository(postgresDB),
		postgresquiz.NewQuizAttemptRepository(postgresDB),
		postgresquiz.NewQuizAnswerRepository(postgresDB),
		postgresquiz.NewQueryRepository(postgresDB),
		postgresquiz.NewQuestionBankRepository(postgresDB),
		postgresacademic.NewStudentRepository(postgresDB),
		postgresacademic.NewTeachingAssignmentRepository(postgresDB),
		postgresacademic.NewSubjectRepository(postgresDB),
		cacheClient,
		cfg.CacheTTLQuiz,
		logger,
	), imageUploader)

	authRead.GET("/quizzes", sensitiveReadLimiter, quizHandler.ListQuizzes)
	teacherAdminWrite.POST("/quizzes", writeLimiter, quizHandler.CreateQuiz)
	teacherAdminWrite.PUT("/quizzes/:quizId", writeLimiter, quizHandler.UpdateQuiz)
	teacherAdminWrite.DELETE("/quizzes/:quizId", writeLimiter, quizHandler.DeleteQuiz)
	teacherAdminWrite.POST("/quizzes/:quizId/release-scores", writeLimiter, quizHandler.ReleaseScores)
	authRead.GET("/quizzes/:quizId", sensitiveReadLimiter, quizHandler.GetQuiz)
	studentWrite.POST("/quizzes/:quizId/attempts", writeLimiter, quizHandler.StartAttempt)
	authRead.GET("/quiz-attempts", sensitiveReadLimiter, quizHandler.ListAttempts)
	authRead.GET("/quiz-attempts/:attemptId", sensitiveReadLimiter, quizHandler.GetAttempt)
	studentWrite.PATCH("/quiz-attempts/:attemptId/answers/:questionId", writeLimiter, quizHandler.SaveAnswer)
	studentWrite.POST("/quiz-attempts/:attemptId/answers/:questionId/image", writeLimiter, quizHandler.SaveImageAnswer)
	studentWrite.POST("/quiz-attempts/:attemptId/submit", writeLimiter, quizHandler.SubmitAttempt)
	teacherAdminWrite.PUT("/quiz-attempts/:attemptId/answers/:answerId/grade", writeLimiter, quizHandler.GradeAnswer)
	adminWrite.POST("/quiz-attempts/:attemptId/regrade", writeLimiter, quizHandler.RegradeAttempt)

	notificationHandler := notification.NewNotificationHandler(notificationuc.NewUseCase(
		postgresaudit.NewNotificationRepository(postgresDB),
		logger,
	))

	authRead.GET("/notifications", masterReadLimiter, notificationHandler.List)
	authWrite.POST("/notifications", authMiddleware.RequireRole(), writeLimiter, notificationHandler.Create)
	authWrite.POST("/notifications/:notificationId/read", writeLimiter, notificationHandler.MarkRead)

	attendanceUC := NewAttendanceUseCase(postgresDB, cfg, cacheClient, logger)
	fingerprintUC := fingerprintuc.NewUseCase(
		fingerprintGateway,
		postgresfingerprint.NewIdentificationRepository(postgresDB),
		userRepo,
		attendanceUC,
		logger,
	)
	fingerprintUC.SetTemplates(postgresfingerprint.NewTemplateRepository(postgresDB))
	fingerprintHandler := fingerprint.NewFingerprintHandler(fingerprintUC)
	v1.POST("/fingerprint/identify", middleware.DeviceAuth(deviceRepo, logger), middleware.DeviceRateLimiter(redisClient, middleware.CustomRateLimiter(30, 2)), fingerprintHandler.Identify)
	adminRead.GET("/fingerprint/subjects/:userId", sensitiveReadLimiter, fingerprintHandler.Subject)
	adminWrite.DELETE("/fingerprint/templates/:id", writeLimiter, fingerprintHandler.DeleteTemplate)
	adminWrite.POST("/devices/:deviceId/rotate-key", writeLimiter, adminHandler.RotateDeviceKey)

	attHandler := attendancehandler.NewHandler(attendanceUC, postgresattendance.NewHolidayRepository(postgresDB))
	classTeacherRead := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireRole("admin", "guru_wali"))
	classTeacherWrite := v1.Group("", authMiddleware.Authenticate(), authMiddleware.RequireCSRF(), authMiddleware.RequireRole("admin", "guru_wali"))
	authRead.GET("/attendance/records", sensitiveReadLimiter, attHandler.List)
	authRead.GET("/attendance/records/:recordId", sensitiveReadLimiter, attHandler.Get)
	classTeacherWrite.PUT("/attendance/records/:userId/:date", writeLimiter, attHandler.Fill)
	classTeacherRead.GET("/attendance/corrections", sensitiveReadLimiter, attHandler.ListCorrections)
	classTeacherWrite.POST("/attendance/corrections", writeLimiter, attHandler.CreateCorrection)
	adminWrite.POST("/attendance/corrections/:correctionId/approve", writeLimiter, attHandler.Approve)
	adminWrite.POST("/attendance/corrections/:correctionId/reject", writeLimiter, attHandler.Reject)
	adminRead.GET("/school-holidays", masterReadLimiter, attHandler.ListHolidays)
	adminWrite.POST("/school-holidays", writeLimiter, attHandler.CreateHoliday)
	adminWrite.DELETE("/school-holidays/:date", writeLimiter, attHandler.DeleteHoliday)
	adminWrite.POST("/fingerprint/enroll", fingerprintHandler.Enroll)
	adminWrite.POST("/fingerprint/enroll/raw", fingerprintHandler.EnrollRaw)
	adminRead.GET("/fingerprint/latest", fingerprintHandler.Latest)
	adminRead.GET("/fingerprint/stream", fingerprintHandler.Stream)

	return router
}
