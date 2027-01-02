package semester

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"limen/internal/domain"
	academicdomain "limen/internal/domain/academic"

	"github.com/sirupsen/logrus"
)

type UseCase struct {
	semesters academicdomain.SemesterRepository
	logger    *logrus.Logger
}

func NewUseCase(semesters academicdomain.SemesterRepository, logger *logrus.Logger) *UseCase {
	if logger == nil {
		logger = logrus.StandardLogger()
	}
	return &UseCase{semesters: semesters, logger: logger}
}

// Input holds the writable fields; a nil field is left unchanged on update.
type Input struct {
	AcademicYear, StartDate, EndDate *string
	Term                             *int16
}

func (uc *UseCase) List(ctx context.Context, page, pageSize int) ([]academicdomain.Semester, int64, error) {
	items, total, err := uc.semesters.List(ctx, pageSize, (page-1)*pageSize)
	uc.logError(err, "semester_list")
	return items, total, err
}

func (uc *UseCase) Create(ctx context.Context, input Input) (academicdomain.Semester, error) {
	if input.AcademicYear == nil || input.Term == nil || input.StartDate == nil || input.EndDate == nil {
		return academicdomain.Semester{}, domain.ErrInvalid
	}
	item, err := apply(academicdomain.Semester{}, input)
	if err != nil {
		return academicdomain.Semester{}, err
	}
	id, err := uc.semesters.Create(ctx, item)
	if err != nil {
		uc.logError(err, "semester_create")
		return academicdomain.Semester{}, err
	}
	item.ID = id
	return item, nil
}

func (uc *UseCase) Update(ctx context.Context, id string, input Input) (academicdomain.Semester, error) {
	current, err := uc.semesters.FindByID(ctx, id)
	if err != nil {
		uc.logError(err, "semester_get")
		return academicdomain.Semester{}, err
	}
	item, err := apply(current, input)
	if err != nil {
		return academicdomain.Semester{}, err
	}
	if err := uc.semesters.Update(ctx, item); err != nil {
		uc.logError(err, "semester_update")
		return academicdomain.Semester{}, err
	}
	return item, nil
}

func (uc *UseCase) Delete(ctx context.Context, id string) error {
	err := uc.semesters.Delete(ctx, id)
	uc.logError(err, "semester_delete")
	return err
}

func apply(item academicdomain.Semester, input Input) (academicdomain.Semester, error) {
	if input.AcademicYear != nil {
		item.AcademicYear = strings.TrimSpace(*input.AcademicYear)
	}
	if input.Term != nil {
		item.Term = *input.Term
	}
	for _, date := range []struct {
		raw    *string
		target *time.Time
	}{{input.StartDate, &item.StartDate}, {input.EndDate, &item.EndDate}} {
		if date.raw == nil {
			continue
		}
		value, err := time.Parse("2006-01-02", *date.raw)
		if err != nil {
			return item, domain.ErrInvalid
		}
		*date.target = value
	}
	if !validAcademicYear(item.AcademicYear) || (item.Term != 1 && item.Term != 2) || !item.StartDate.Before(item.EndDate) {
		return item, domain.ErrInvalid
	}
	return item, nil
}

// validAcademicYear accepts two consecutive years such as "2026/2027".
func validAcademicYear(value string) bool {
	first, second, found := strings.Cut(value, "/")
	if !found || len(first) != 4 || len(second) != 4 {
		return false
	}
	from, fromErr := strconv.Atoi(first)
	to, toErr := strconv.Atoi(second)
	return fromErr == nil && toErr == nil && to == from+1
}

func (uc *UseCase) logError(err error, operation string) {
	if err == nil || errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrConflict) || errors.Is(err, domain.ErrAlreadyExists) {
		return
	}
	uc.logger.WithError(err).WithField("operation", operation).Error("usecase failed")
}
