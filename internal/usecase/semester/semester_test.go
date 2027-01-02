package semester

import (
	"context"
	"errors"
	"io"
	"testing"

	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"

	"github.com/sirupsen/logrus"
)

type fakeRepo struct {
	item academicdomain.Semester
	err  error
}

func (f *fakeRepo) Create(_ context.Context, item academicdomain.Semester) (string, error) {
	f.item = item
	return "sem-1", f.err
}
func (f *fakeRepo) FindByID(_ context.Context, id string) (academicdomain.Semester, error) {
	if id != "sem-1" {
		return academicdomain.Semester{}, domain.ErrNotFound
	}
	return f.item, nil
}
func (f *fakeRepo) List(context.Context, int, int) ([]academicdomain.Semester, int64, error) {
	return []academicdomain.Semester{f.item}, 1, f.err
}
func (f *fakeRepo) Update(_ context.Context, item academicdomain.Semester) error {
	f.item = item
	return f.err
}
func (f *fakeRepo) Delete(context.Context, string) error { return f.err }

func ptr[T any](v T) *T { return &v }

func valid() Input {
	return Input{AcademicYear: ptr("2026/2027"), Term: ptr(int16(1)), StartDate: ptr("2026-07-13"), EndDate: ptr("2026-12-19")}
}

func newUseCase() (*UseCase, *fakeRepo) {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	repo := &fakeRepo{}
	return NewUseCase(repo, logger), repo
}

func TestCreateValidation(t *testing.T) {
	uc, _ := newUseCase()
	for name, mutate := range map[string]func(*Input){
		"missing year":  func(i *Input) { i.AcademicYear = nil },
		"missing term":  func(i *Input) { i.Term = nil },
		"missing start": func(i *Input) { i.StartDate = nil },
		"missing end":   func(i *Input) { i.EndDate = nil },
		"one year":      func(i *Input) { i.AcademicYear = ptr("2026") },
		"gap years":     func(i *Input) { i.AcademicYear = ptr("2026/2028") },
		"not numbers":   func(i *Input) { i.AcademicYear = ptr("abcd/efgh") },
		"term 3":        func(i *Input) { i.Term = ptr(int16(3)) },
		"bad date":      func(i *Input) { i.StartDate = ptr("13-07-2026") },
		"reversed":      func(i *Input) { i.EndDate = ptr("2026-01-01") },
	} {
		input := valid()
		mutate(&input)
		if _, err := uc.Create(context.Background(), input); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestLifecycle(t *testing.T) {
	uc, repo := newUseCase()
	ctx := context.Background()
	created, err := uc.Create(ctx, valid())
	if err != nil || created.ID != "sem-1" || created.Term != 1 {
		t.Fatalf("create: %+v %v", created, err)
	}
	updated, err := uc.Update(ctx, "sem-1", Input{Term: ptr(int16(2))})
	if err != nil || updated.Term != 2 || updated.AcademicYear != "2026/2027" {
		t.Fatalf("partial update: %+v %v", updated, err)
	}
	if _, err := uc.Update(ctx, "sem-1", Input{EndDate: ptr("2020-01-01")}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("invalid update: %v", err)
	}
	if _, err := uc.Update(ctx, "other", Input{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if items, total, err := uc.List(ctx, 1, 20); err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("list: %v %d %v", items, total, err)
	}
	if err := uc.Delete(ctx, "sem-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}

	repo.err = errors.New("db down")
	if _, err := uc.Create(ctx, valid()); err == nil {
		t.Fatal("create must propagate repository errors")
	}
	if _, err := uc.Update(ctx, "sem-1", valid()); err == nil {
		t.Fatal("update must propagate repository errors")
	}
	if err := uc.Delete(ctx, "sem-1"); err == nil {
		t.Fatal("delete must propagate repository errors")
	}
}

func TestNewUseCaseDefaultLogger(t *testing.T) {
	if NewUseCase(&fakeRepo{}, nil).logger == nil {
		t.Fatal("logger must default")
	}
}
