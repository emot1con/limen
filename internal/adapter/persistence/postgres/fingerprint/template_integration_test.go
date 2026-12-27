package fingerprint

// Needs a PostgreSQL with all migrations; skipped unless LIMEN_TEST_DSN is set.

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"limen/internal/domain"
)

func TestIntegrationTemplateListAndDelete(t *testing.T) {
	dsn := os.Getenv("LIMEN_TEST_DSN")
	if dsn == "" {
		t.Skip("LIMEN_TEST_DSN not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := fmt.Sprintf("%08x", rand.Uint32())
	var user, other string
	for i, dst := range []*string{&user, &other} {
		if err := db.Raw(`INSERT INTO users(email,password_hash,full_name,phone) VALUES(?,?,?,?) RETURNING id`,
			fmt.Sprintf("fp-%s-%d@test.local", tag, i), "x", "FP User", fmt.Sprintf("+628%09d", rand.Intn(1_000_000_000))).Scan(dst).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM users WHERE id IN (?, ?)`, user, other) }) // cascades to subjects and templates

	insert := func(u string, n int) []int64 {
		var subject int64
		if err := db.Raw(`INSERT INTO fingerprint_subjects(user_id) VALUES(?) RETURNING id`, u).Scan(&subject).Error; err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for i := 0; i < n; i++ {
			var id int64
			if err := db.Raw(`INSERT INTO fingerprint_templates(subject_id, template, created_at) VALUES(?, ?, ?) RETURNING id`, subject, []byte{1, 2, 3}, time.Now().Add(time.Duration(i)*time.Second)).Scan(&id).Error; err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		return ids
	}
	mine, theirs := insert(user, 3), insert(other, 1)

	repo := NewTemplateRepository(db)
	items, err := repo.ListByUserID(ctx, user)
	if err != nil || len(items) != 3 || items[0].ID != mine[0] || items[2].ID != mine[2] || items[0].CreatedAt.IsZero() {
		t.Fatalf("%v %+v", err, items)
	}
	if none, err := repo.ListByUserID(ctx, "00000000-0000-4000-8000-00000000dead"); err != nil || len(none) != 0 {
		t.Fatalf("unknown user must list nothing: %v %v", err, none)
	}
	if err := repo.Delete(ctx, mine[1]); err != nil {
		t.Fatal(err)
	}
	if items, _ = repo.ListByUserID(ctx, user); len(items) != 2 {
		t.Fatalf("one template must be gone: %+v", items)
	}
	if err := repo.Delete(ctx, mine[1]); err != domain.ErrNotFound {
		t.Fatalf("deleting twice: %v", err)
	}
	if others, _ := repo.ListByUserID(ctx, other); len(others) != 1 || others[0].ID != theirs[0] {
		t.Fatal("another user's template must be untouched")
	}
}
