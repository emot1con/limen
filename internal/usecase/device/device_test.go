package device

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"limen/internal/domain"
	attendancedomain "limen/internal/domain/attendance"
	"limen/internal/platform/cache"
)

type fakeRepo struct {
	attendancedomain.DeviceRepository
	items   map[string]attendancedomain.Device
	n       int
	failOn  string
	updated attendancedomain.Device
}

func newRepo() *fakeRepo { return &fakeRepo{items: map[string]attendancedomain.Device{}} }

func (f *fakeRepo) Create(_ context.Context, d attendancedomain.Device) (string, error) {
	if f.failOn == "create" {
		return "", errors.New("boom")
	}
	f.n++
	d.ID = string(rune('a' + f.n))
	f.items[d.ID] = d
	return d.ID, nil
}
func (f *fakeRepo) FindByID(_ context.Context, id string) (attendancedomain.Device, error) {
	if f.failOn == "find" {
		return attendancedomain.Device{}, errors.New("boom")
	}
	d, ok := f.items[id]
	if !ok {
		return attendancedomain.Device{}, domain.ErrNotFound
	}
	return d, nil
}
func (f *fakeRepo) Update(_ context.Context, d attendancedomain.Device) error {
	if f.failOn == "update" {
		return errors.New("boom")
	}
	f.items[d.ID], f.updated = d, d
	return nil
}
func (f *fakeRepo) Delete(_ context.Context, id string) error {
	if _, ok := f.items[id]; !ok {
		return domain.ErrNotFound
	}
	delete(f.items, id)
	return nil
}
func (f *fakeRepo) List(context.Context, int, int, *bool) ([]attendancedomain.Device, int64, error) {
	var out []attendancedomain.Device
	for _, d := range f.items {
		out = append(out, d)
	}
	return out, int64(len(out)), nil
}

func quiet() *logrus.Logger { l := logrus.New(); l.SetLevel(logrus.PanicLevel); return l }

func newUC(r *fakeRepo) *UseCase { return NewUseCase(r, cache.NewNoop(), time.Minute, quiet()) }

func TestCreateStoresOnlyTheHash(t *testing.T) {
	repo := newRepo()
	out, err := newUC(repo).Create(context.Background(), CreateInput{Name: "  Gerbang 1 ", Location: ptr(" depan "), Serial: ptr("  ")})
	if err != nil {
		t.Fatal(err)
	}
	stored := repo.items[out.ID]
	if out.DeviceKey == "" || stored.CredentialRef == nil || *stored.CredentialRef == out.DeviceKey || *stored.CredentialRef != HashKey(out.DeviceKey) {
		t.Fatalf("key must be stored hashed: %+v", stored)
	}
	if out.Name != "Gerbang 1" || *out.Location != "depan" || out.Serial != nil || !out.IsActive {
		t.Fatalf("%+v", out)
	}
	if _, err := newUC(repo).Create(context.Background(), CreateInput{Name: " "}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal(err)
	}
	repo.failOn = "create"
	if _, err := newUC(repo).Create(context.Background(), CreateInput{Name: "x"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestRotateKey(t *testing.T) {
	ctx := context.Background()
	repo := newRepo()
	uc := newUC(repo)
	created, _ := uc.Create(ctx, CreateInput{Name: "g"})
	oldHash := *repo.items[created.ID].CredentialRef

	dev, key, err := uc.RotateKey(ctx, created.ID)
	if err != nil || key == "" || key == created.DeviceKey || dev.ID != created.ID {
		t.Fatalf("%v %q", err, key)
	}
	newHash := *repo.items[created.ID].CredentialRef
	if newHash == oldHash || newHash != HashKey(key) {
		t.Fatal("stored hash must be the new key's hash")
	}
	if _, _, err := uc.RotateKey(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	repo.failOn = "update"
	if _, _, err := uc.RotateKey(ctx, created.ID); err == nil {
		t.Fatal("expected update error")
	}
}

func TestGetListUpdateDelete(t *testing.T) {
	ctx := context.Background()
	repo := newRepo()
	uc := newUC(repo)
	c, _ := uc.Create(ctx, CreateInput{Name: "g"})
	if d, err := uc.Get(ctx, c.ID); err != nil || d.Name != "g" {
		t.Fatal(err)
	}
	if _, err := uc.Get(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	page, err := uc.List(ctx, 0, 1000, nil)
	if err != nil || page.Total != 1 || page.Page != 1 || page.PageSize != 100 {
		t.Fatalf("%+v %v", page, err)
	}
	off := false
	upd, err := uc.Update(ctx, UpdateInput{ID: c.ID, Name: ptr(" new "), Location: ptr("x"), Serial: ptr("s"), IsActive: &off})
	if err != nil || upd.Name != "new" || upd.IsActive {
		t.Fatalf("%+v %v", upd, err)
	}
	if _, err := uc.Update(ctx, UpdateInput{ID: c.ID, Name: ptr(" ")}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := uc.Update(ctx, UpdateInput{ID: "missing"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	if err := uc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := uc.Delete(ctx, c.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	if normalizePageSize := func() int { _, s := normalizePage(1, 0); return s }(); normalizePageSize != 20 {
		t.Fatal("default page size")
	}
}

func ptr(s string) *string { return &s }

func TestCreateFailsWhenSavedDeviceCannotBeRead(t *testing.T) {
	repo := newRepo()
	repo.failOn = "find"
	if _, err := newUC(repo).Create(context.Background(), CreateInput{Name: "g"}); err == nil {
		t.Fatal("expected error")
	}
	off := false
	out, err := newUC(newRepo()).Create(context.Background(), CreateInput{Name: "g", IsActive: &off})
	if err != nil || out.IsActive {
		t.Fatalf("explicit isActive=false must be honoured: %+v %v", out, err)
	}
}

func TestRotateKeyFindError(t *testing.T) {
	repo := newRepo()
	repo.failOn = "find"
	if _, _, err := newUC(repo).RotateKey(context.Background(), "x"); err == nil {
		t.Fatal("expected error")
	}
}
