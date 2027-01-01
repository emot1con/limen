package notification

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"limen/internal/domain"
	auditdomain "limen/internal/domain/audit"
)

type notificationRepoMock struct {
	created        auditdomain.Notification
	item           auditdomain.Notification
	items          []auditdomain.Notification
	total          int64
	createErr      error
	findErr        error
	listErr        error
	markReadErr    error
	markedID       string
	markedUserID   string
	markedAt       time.Time
	listUserID     string
	listUnreadOnly bool
	listLimit      int
	listOffset     int
}

func (m *notificationRepoMock) Create(_ context.Context, item auditdomain.Notification) (string, error) {
	m.created = item
	return "notification-1", m.createErr
}
func (m *notificationRepoMock) FindByID(context.Context, string) (auditdomain.Notification, error) {
	return m.item, m.findErr
}
func (m *notificationRepoMock) ListByUserID(_ context.Context, userID string, unreadOnly bool, limit, offset int) ([]auditdomain.Notification, int64, error) {
	m.listUserID, m.listUnreadOnly, m.listLimit, m.listOffset = userID, unreadOnly, limit, offset
	return m.items, m.total, m.listErr
}
func (m *notificationRepoMock) MarkRead(_ context.Context, id, userID string, at time.Time) error {
	m.markedID, m.markedUserID, m.markedAt = id, userID, at
	return m.markReadErr
}

func TestCreate(t *testing.T) {
	wantErr := errors.New("repository failed")
	t.Run("empty type", func(t *testing.T) {
		uc := NewUseCase(&notificationRepoMock{}, logrus.New())
		if _, err := uc.Create(context.Background(), CreateInput{UserID: "user-1"}); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("expected ErrInvalid, got %v", err)
		}
	})
	t.Run("repository create failure", func(t *testing.T) {
		uc := NewUseCase(&notificationRepoMock{createErr: wantErr}, logrus.New())
		if _, err := uc.Create(context.Background(), CreateInput{Type: "alert"}); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("readback failure", func(t *testing.T) {
		uc := NewUseCase(&notificationRepoMock{findErr: wantErr}, logrus.New())
		if _, err := uc.Create(context.Background(), CreateInput{Type: "alert"}); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("success", func(t *testing.T) {
		payload := json.RawMessage(`{"message":"hello"}`)
		repo := &notificationRepoMock{item: auditdomain.Notification{ID: "notification-1", Type: "alert", Payload: payload}}
		uc := NewUseCase(repo, logrus.New())
		got, err := uc.Create(context.Background(), CreateInput{UserID: "user-1", Type: "alert", Payload: payload})
		if err != nil || got.ID != "notification-1" || got.Type != "alert" || string(repo.created.Payload) != string(payload) || repo.created.UserID != "user-1" {
			t.Fatalf("unexpected result: %#v, %#v, %v", got, repo.created, err)
		}
	})
}

func TestList(t *testing.T) {
	wantErr := errors.New("list failed")
	t.Run("normalizes pagination", func(t *testing.T) {
		repo := &notificationRepoMock{items: []auditdomain.Notification{{ID: "notification-1", Type: "alert"}}, total: 1}
		uc := NewUseCase(repo, logrus.New())
		got, err := uc.List(context.Background(), ListInput{UserID: "user-1", UnreadOnly: true, Page: 3, PageSize: 25})
		if err != nil || got.Total != 1 || got.Page != 3 || got.PageSize != 25 || len(got.Items) != 1 {
			t.Fatalf("unexpected result: %#v, %v", got, err)
		}
		if repo.listUserID != "user-1" || !repo.listUnreadOnly || repo.listLimit != 25 || repo.listOffset != 50 {
			t.Fatalf("unexpected repository args: %#v", repo)
		}
	})
	t.Run("defaults invalid pagination", func(t *testing.T) {
		repo := &notificationRepoMock{}
		uc := NewUseCase(repo, logrus.New())
		got, err := uc.List(context.Background(), ListInput{Page: 0, PageSize: 101})
		if err != nil || got.Page != 1 || got.PageSize != 20 || repo.listLimit != 20 || repo.listOffset != 0 {
			t.Fatalf("unexpected pagination: %#v, %v", got, err)
		}
	})
	t.Run("repository failure", func(t *testing.T) {
		uc := NewUseCase(&notificationRepoMock{listErr: wantErr}, logrus.New())
		if _, err := uc.List(context.Background(), ListInput{}); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestMarkRead(t *testing.T) {
	wantErr := errors.New("repository failed")
	fixedNow := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	t.Run("find failure", func(t *testing.T) {
		uc := NewUseCase(&notificationRepoMock{findErr: wantErr}, logrus.New())
		if _, err := uc.MarkRead(context.Background(), MarkReadInput{NotificationID: "notification-1"}); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("wrong owner", func(t *testing.T) {
		repo := &notificationRepoMock{item: auditdomain.Notification{ID: "notification-1", UserID: "owner"}}
		uc := NewUseCase(repo, logrus.New())
		if _, err := uc.MarkRead(context.Background(), MarkReadInput{NotificationID: "notification-1", UserID: "other"}); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}
		if repo.markedID != "" {
			t.Fatal("unexpected mark-read call")
		}
	})
	t.Run("mark failure", func(t *testing.T) {
		repo := &notificationRepoMock{item: auditdomain.Notification{ID: "notification-1", UserID: "user-1"}, markReadErr: wantErr}
		uc := NewUseCase(repo, logrus.New())
		uc.now = func() time.Time { return fixedNow }
		if _, err := uc.MarkRead(context.Background(), MarkReadInput{NotificationID: "notification-1", UserID: "user-1"}); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
		if !repo.markedAt.Equal(fixedNow) {
			t.Fatalf("unexpected timestamp: %v", repo.markedAt)
		}
	})
	t.Run("marks unread notification", func(t *testing.T) {
		repo := &notificationRepoMock{item: auditdomain.Notification{ID: "notification-1", UserID: "user-1", Type: "alert"}}
		uc := NewUseCase(repo, logrus.New())
		uc.now = func() time.Time { return fixedNow }
		got, err := uc.MarkRead(context.Background(), MarkReadInput{NotificationID: "notification-1", UserID: "user-1"})
		if err != nil || got.ReadAt == nil || !got.ReadAt.Equal(fixedNow) || repo.markedID != "notification-1" || repo.markedUserID != "user-1" {
			t.Fatalf("unexpected result: %#v, %#v, %v", got, repo, err)
		}
	})
	t.Run("already read notification", func(t *testing.T) {
		readAt := fixedNow.Add(-time.Hour)
		repo := &notificationRepoMock{item: auditdomain.Notification{ID: "notification-1", UserID: "user-1", ReadAt: &readAt}}
		uc := NewUseCase(repo, logrus.New())
		got, err := uc.MarkRead(context.Background(), MarkReadInput{NotificationID: "notification-1", UserID: "user-1"})
		if err != nil || got.ReadAt == nil || !got.ReadAt.Equal(readAt) || repo.markedID != "" {
			t.Fatalf("unexpected result: %#v, %v", got, err)
		}
	})
}

func TestNormalizePage(t *testing.T) {
	for _, tc := range []struct{ page, pageSize, wantPage, wantSize int }{{1, 1, 1, 1}, {-2, 0, 1, 20}, {2, 101, 2, 20}} {
		page, size := normalizePage(tc.page, tc.pageSize)
		if page != tc.wantPage || size != tc.wantSize {
			t.Errorf("normalizePage(%d, %d) = (%d, %d), want (%d, %d)", tc.page, tc.pageSize, page, size, tc.wantPage, tc.wantSize)
		}
	}
}

func TestNewUseCaseDefaultLogger(t *testing.T) {
	if NewUseCase(&notificationRepoMock{}, nil).logger == nil {
		t.Fatal("expected default logger")
	}
}
