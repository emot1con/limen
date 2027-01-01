package counseling

import (
	"context"
	"errors"
	"testing"

	"github.com/sirupsen/logrus"
	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"
	counselingdomain "limen/internal/domain/counseling"
)

type noteRepoMock struct {
	created    counselingdomain.CounselingNote
	item       counselingdomain.CounselingNote
	listItems  []counselingdomain.CounselingNote
	listTotal  int64
	listErr    error
	createErr  error
	findErr    error
	updateErr  error
	findCalls  int
	updated    counselingdomain.CounselingNote
	listFilter counselingdomain.CounselingNoteFilter
	listLimit  int
	listOffset int
}

func (m *noteRepoMock) Create(_ context.Context, note counselingdomain.CounselingNote) (string, error) {
	m.created = note
	return "note-1", m.createErr
}
func (m *noteRepoMock) FindByID(_ context.Context, _ string) (counselingdomain.CounselingNote, error) {
	m.findCalls++
	return m.item, m.findErr
}
func (m *noteRepoMock) Update(_ context.Context, note counselingdomain.CounselingNote) error {
	m.updated = note
	return m.updateErr
}
func (m *noteRepoMock) List(_ context.Context, filter counselingdomain.CounselingNoteFilter, limit, offset int) ([]counselingdomain.CounselingNote, int64, error) {
	m.listFilter, m.listLimit, m.listOffset = filter, limit, offset
	return m.listItems, m.listTotal, m.listErr
}

type followupRepoMock struct {
	created   counselingdomain.CounselingFollowup
	item      counselingdomain.CounselingFollowup
	createErr error
	findErr   error
}

func (m *followupRepoMock) Create(_ context.Context, item counselingdomain.CounselingFollowup) (string, error) {
	m.created = item
	return "followup-1", m.createErr
}
func (m *followupRepoMock) FindByID(context.Context, string) (counselingdomain.CounselingFollowup, error) {
	return m.item, m.findErr
}
func (m *followupRepoMock) ListByNoteID(context.Context, string) ([]counselingdomain.CounselingFollowup, error) {
	return nil, nil
}

type studentRepoMock struct{ err error }

func (m *studentRepoMock) Create(context.Context, academicdomain.Student) (string, error) {
	return "", nil
}
func (m *studentRepoMock) FindByUserID(context.Context, string) (academicdomain.Student, error) {
	return academicdomain.Student{}, m.err
}
func (m *studentRepoMock) FindByNIS(context.Context, string) (academicdomain.Student, error) {
	return academicdomain.Student{}, nil
}
func (m *studentRepoMock) Update(context.Context, academicdomain.Student) error { return nil }
func (m *studentRepoMock) ListByClassID(context.Context, string) ([]academicdomain.Student, error) {
	return nil, nil
}

func TestListNotes(t *testing.T) {
	wantErr := errors.New("list failed")
	filter := counselingdomain.CounselingNoteFilter{StudentUserID: "student-1"}
	for _, tc := range []struct {
		name string
		err  error
	}{{name: "success"}, {name: "error", err: wantErr}} {
		t.Run(tc.name, func(t *testing.T) {
			notes := &noteRepoMock{listItems: []counselingdomain.CounselingNote{{ID: "note-1"}}, listTotal: 1, listErr: tc.err}
			uc := NewUseCase(notes, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
			items, total, err := uc.ListNotes(context.Background(), filter, 3, 10)
			if !errors.Is(err, tc.err) || total != 1 || len(items) != 1 {
				t.Fatalf("unexpected result: %#v, %d, %v", items, total, err)
			}
			if notes.listFilter != filter || notes.listLimit != 10 || notes.listOffset != 20 {
				t.Fatalf("unexpected list arguments: %#v %d %d", notes.listFilter, notes.listLimit, notes.listOffset)
			}
		})
	}
}

func TestCreateNote(t *testing.T) {
	wantErr := errors.New("repository failed")
	t.Run("empty note", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{}, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		if _, err := uc.CreateNote(context.Background(), "student-1", "author-1", "  \t "); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("expected ErrInvalid, got %v", err)
		}
	})
	t.Run("student failure", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{}, &followupRepoMock{}, &studentRepoMock{err: wantErr}, logrus.New())
		if _, err := uc.CreateNote(context.Background(), "student-1", "author-1", "note"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("create failure", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{createErr: wantErr}, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		if _, err := uc.CreateNote(context.Background(), "student-1", "author-1", "note"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("readback failure", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{findErr: wantErr}, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		if _, err := uc.CreateNote(context.Background(), "student-1", "author-1", "note"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("success trims note", func(t *testing.T) {
		notes := &noteRepoMock{item: counselingdomain.CounselingNote{ID: "note-1", Note: "clean"}}
		uc := NewUseCase(notes, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		item, err := uc.CreateNote(context.Background(), "student-1", "author-1", "  clean  ")
		if err != nil || item.ID != "note-1" || notes.created.Note != "clean" || notes.created.AuthorID != "author-1" {
			t.Fatalf("unexpected result: %#v, %#v, %v", item, notes.created, err)
		}
	})
}

func TestUpdateNote(t *testing.T) {
	wantErr := errors.New("repository failed")
	t.Run("empty note", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{}, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		if _, err := uc.UpdateNote(context.Background(), "note-1", " "); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("expected ErrInvalid, got %v", err)
		}
	})
	t.Run("find failure", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{findErr: wantErr}, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		if _, err := uc.UpdateNote(context.Background(), "note-1", "updated"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("update failure", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{item: counselingdomain.CounselingNote{ID: "note-1"}, updateErr: wantErr}, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		if _, err := uc.UpdateNote(context.Background(), "note-1", "updated"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("readback failure", func(t *testing.T) {
		notes := &noteRepoMock{item: counselingdomain.CounselingNote{ID: "note-1"}}
		uc := NewUseCase(notes, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		notes.findErr = nil
		item, err := uc.UpdateNote(context.Background(), "note-1", "updated")
		if err != nil || item.Note != "" {
			t.Fatalf("unexpected result: %#v, %v", item, err)
		}
	})
	t.Run("success", func(t *testing.T) {
		notes := &noteRepoMock{item: counselingdomain.CounselingNote{ID: "note-1"}}
		uc := NewUseCase(notes, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		item, err := uc.UpdateNote(context.Background(), "note-1", "  updated  ")
		if err != nil || notes.updated.Note != "updated" || item.ID != "note-1" {
			t.Fatalf("unexpected result: %#v, %#v, %v", item, notes.updated, err)
		}
	})
}

func TestAddFollowup(t *testing.T) {
	wantErr := errors.New("repository failed")
	t.Run("empty note", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{}, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		if _, err := uc.AddFollowup(context.Background(), "note-1", "author-1", " \n "); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("expected ErrInvalid, got %v", err)
		}
	})
	t.Run("note lookup failure", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{findErr: wantErr}, &followupRepoMock{}, &studentRepoMock{}, logrus.New())
		if _, err := uc.AddFollowup(context.Background(), "note-1", "author-1", "followup"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("create failure", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{}, &followupRepoMock{createErr: wantErr}, &studentRepoMock{}, logrus.New())
		if _, err := uc.AddFollowup(context.Background(), "note-1", "author-1", "followup"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("readback failure", func(t *testing.T) {
		uc := NewUseCase(&noteRepoMock{}, &followupRepoMock{findErr: wantErr}, &studentRepoMock{}, logrus.New())
		if _, err := uc.AddFollowup(context.Background(), "note-1", "author-1", "followup"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("success trims note", func(t *testing.T) {
		followups := &followupRepoMock{item: counselingdomain.CounselingFollowup{ID: "followup-1"}}
		uc := NewUseCase(&noteRepoMock{}, followups, &studentRepoMock{}, logrus.New())
		item, err := uc.AddFollowup(context.Background(), "note-1", "author-1", " followup ")
		if err != nil || item.ID != "followup-1" || followups.created.Note != "followup" || followups.created.CreatedBy != "author-1" {
			t.Fatalf("unexpected result: %#v, %#v, %v", item, followups.created, err)
		}
	})
}

func TestNewUseCaseDefaultLogger(t *testing.T) {
	if NewUseCase(&noteRepoMock{}, &followupRepoMock{}, &studentRepoMock{}, nil).logger == nil {
		t.Fatal("expected default logger")
	}
}
