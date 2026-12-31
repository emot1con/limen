package quiz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"
	"time"

	"limen/internal/adapter/storage/cloudinary"
	"limen/internal/domain"
	quizuc "limen/internal/usecase/quiz"

	"github.com/gin-gonic/gin"
)

type fakeUploader struct {
	asset cloudinary.Asset
	err   error
	size  int64
	mime  string
}

func (f *fakeUploader) UploadImage(_ context.Context, _ io.Reader, size int64, contentType string) (cloudinary.Asset, error) {
	f.size = size
	f.mime = contentType
	return f.asset, f.err
}

type fakeSaver struct {
	result quizuc.SaveAnswerResult
	err    error
	answer json.RawMessage
}

func (f *fakeSaver) SaveAnswer(_ context.Context, _, _ string, _ int, userAnswer json.RawMessage) (quizuc.SaveAnswerResult, error) {
	f.answer = append(json.RawMessage(nil), userAnswer...)
	return f.result, f.err
}

func TestSaveImageAnswerValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &QuizHandler{answers: &fakeSaver{}, uploader: &fakeUploader{}}
	router := gin.New()
	router.POST("/api/v1/quiz-attempts/:attemptId/answers/:questionId/image", func(c *gin.Context) {
		c.Set("user_id", "student-1")
		handler.SaveImageAnswer(c)
	})

	cases := []struct {
		name   string
		path   string
		status int
		field  string
	}{
		{name: "attempt", path: "/api/v1/quiz-attempts/not-uuid/answers/1/image", status: http.StatusUnprocessableEntity, field: "attemptId"},
		{name: "question", path: "/api/v1/quiz-attempts/11111111-1111-4111-8111-111111111111/answers/0/image", status: http.StatusUnprocessableEntity, field: "questionId"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(nil))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tc.status {
				t.Fatalf("status %d body %s", response.Code, response.Body.String())
			}
			var body struct {
				Error struct {
					Details struct {
						Fields []struct{ Field string } `json:"fields"`
					} `json:"details"`
				} `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Error.Details.Fields) == 0 || body.Error.Details.Fields[0].Field != tc.field {
				t.Fatalf("field %#v", body.Error.Details.Fields)
			}
		})
	}
}

func TestSaveImageAnswerSuccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	updated := time.Date(2026, 12, 31, 1, 2, 3, 0, time.UTC)
	saver := &fakeSaver{result: quizuc.SaveAnswerResult{QuestionID: 2, UserAnswer: json.RawMessage(`"https://cdn.example/a.png"`), IsCompleted: true, UpdatedAt: updated}}
	uploader := &fakeUploader{asset: cloudinary.Asset{URL: "https://cdn.example/a.png", PublicID: "quiz/a", Format: "png", Bytes: 4, Width: 10, Height: 20}}
	handler := &QuizHandler{answers: saver, uploader: uploader}
	router := gin.New()
	router.POST("/api/v1/quiz-attempts/:attemptId/answers/:questionId/image", func(c *gin.Context) {
		c.Set("user_id", "student-1")
		handler.SaveImageAnswer(c)
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreatePart(fileHeader("file", "answer.png", "image/png"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("png")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/quiz-attempts/11111111-1111-4111-8111-111111111111/answers/2/image", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
	if string(saver.answer) != `"https://cdn.example/a.png"` || uploader.size != 3 || uploader.mime != "image/png" {
		t.Fatalf("saver %s uploader %#v", saver.answer, uploader)
	}
	if !bytes.Contains(response.Body.Bytes(), []byte(`"publicId":"quiz/a"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"isCompleted":true`)) {
		t.Fatalf("body %s", response.Body.String())
	}
}

func TestSaveImageAnswerRejectsUnsupportedMime(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &QuizHandler{answers: &fakeSaver{}, uploader: &fakeUploader{}}
	router := gin.New()
	router.POST("/api/v1/quiz-attempts/:attemptId/answers/:questionId/image", handler.SaveImageAnswer)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreatePart(fileHeader("file", "answer.txt", "text/plain"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("not an image"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/quiz-attempts/11111111-1111-4111-8111-111111111111/answers/1/image", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestSaveImageAnswerUploaderUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/v1/quiz-attempts/:attemptId/answers/:questionId/image", (&QuizHandler{answers: &fakeSaver{}}).SaveImageAnswer)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/quiz-attempts/11111111-1111-4111-8111-111111111111/answers/1/image", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestSaveImageAnswerRequiresUserContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &QuizHandler{answers: &fakeSaver{}, uploader: &fakeUploader{asset: cloudinary.Asset{URL: "https://cdn.example/a.png"}}}
	router := gin.New()
	router.POST("/api/v1/quiz-attempts/:attemptId/answers/:questionId/image", handler.SaveImageAnswer)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreatePart(fileHeader("file", "answer.png", "image/png"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("png"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/quiz-attempts/11111111-1111-4111-8111-111111111111/answers/1/image", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestSaveImageAnswerRejectsBadFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &QuizHandler{answers: &fakeSaver{}, uploader: &fakeUploader{}}
	router := gin.New()
	router.POST("/api/v1/quiz-attempts/:attemptId/answers/:questionId/image", handler.SaveImageAnswer)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/quiz-attempts/11111111-1111-4111-8111-111111111111/answers/1/image", bytes.NewReader(nil))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d", response.Code)
	}
}

func TestSaveImageAnswerMapsUseCaseError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &QuizHandler{answers: &fakeSaver{err: domain.ErrNotFound}, uploader: &fakeUploader{asset: cloudinary.Asset{URL: "https://cdn.example/a.png"}}}
	router := gin.New()
	router.POST("/api/v1/quiz-attempts/:attemptId/answers/:questionId/image", func(c *gin.Context) {
		c.Set("user_id", "student-1")
		handler.SaveImageAnswer(c)
	})
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreatePart(fileHeader("file", "answer.png", "image/png"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "png"); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/quiz-attempts/11111111-1111-4111-8111-111111111111/answers/1/image", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestSaveImageAnswerUploadFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &QuizHandler{answers: &fakeSaver{}, uploader: &fakeUploader{err: errors.New("cloudinary down")}}
	router := gin.New()
	router.POST("/api/v1/quiz-attempts/:attemptId/answers/:questionId/image", handler.SaveImageAnswer)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreatePart(fileHeader("file", "answer.png", "image/png"))
	if err != nil {
		t.Fatal(err)
	}
	part.Write([]byte("png"))
	writer.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/quiz-attempts/11111111-1111-4111-8111-111111111111/answers/1/image", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func fileHeader(field, filename, contentType string) textproto.MIMEHeader {
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+filename+`"`)
	header.Set("Content-Type", contentType)
	return header
}
