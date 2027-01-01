package auth

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"limen/internal/domain"
	userdomain "limen/internal/domain/user"
)

type loginUserRepoMock struct {
	user      userdomain.User
	err       error
	idErr     error
	updateErr error
	updated   userdomain.User
}

func (m *loginUserRepoMock) Create(context.Context, userdomain.User) (string, error) { return "", nil }
func (m *loginUserRepoMock) CreateWithRoles(context.Context, userdomain.User, []userdomain.UserRole, bool) (string, error) {
	return "", nil
}
func (m *loginUserRepoMock) FindByID(context.Context, string) (userdomain.User, error) {
	return m.user, m.idErr
}
func (m *loginUserRepoMock) FindByEmail(context.Context, string) (userdomain.User, error) {
	return m.user, m.err
}
func (m *loginUserRepoMock) List(context.Context, string, string, string, int, int) ([]userdomain.User, int64, error) {
	return nil, 0, nil
}
func (m *loginUserRepoMock) Update(_ context.Context, user userdomain.User) error {
	m.updated = user
	return m.updateErr
}
func (m *loginUserRepoMock) Delete(context.Context, string) error { return nil }

type loginRoleRepoMock struct {
	roles []userdomain.UserRole
	err   error
}

func (m *loginRoleRepoMock) Grant(context.Context, userdomain.UserRole) error             { return nil }
func (m *loginRoleRepoMock) Revoke(context.Context, string, string) error                 { return nil }
func (m *loginRoleRepoMock) Replace(context.Context, string, []userdomain.UserRole) error { return nil }
func (m *loginRoleRepoMock) ListByUserID(context.Context, string) ([]userdomain.UserRole, error) {
	return m.roles, m.err
}
func (m *loginRoleRepoMock) ListByUserIDs(context.Context, []string) (map[string][]userdomain.UserRole, error) {
	return nil, nil
}

type loginSessionRepoMock struct {
	session      userdomain.Session
	err          error
	revokeErr    error
	revokeAllErr error
	revokedID    string
}

func (m *loginSessionRepoMock) Create(_ context.Context, session userdomain.Session) (string, error) {
	m.session = session
	return "session-id", m.err
}
func (m *loginSessionRepoMock) FindByTokenHash(context.Context, string) (userdomain.Session, error) {
	return userdomain.Session{}, nil
}
func (m *loginSessionRepoMock) Touch(context.Context, string, time.Time, time.Time) error { return nil }
func (m *loginSessionRepoMock) Revoke(_ context.Context, id string, _ time.Time) error {
	m.revokedID = id
	return m.revokeErr
}
func (m *loginSessionRepoMock) RevokeAllByUserID(context.Context, string, time.Time) error {
	return m.revokeAllErr
}

func TestLoginExecuteSuccess(t *testing.T) {
	hash, err := HashArgon2idPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	users := &loginUserRepoMock{user: userdomain.User{ID: "user-1", Email: "user@example.com", FullName: "Test User", Status: userdomain.StatusActive, PasswordHash: hash}}
	roles := &loginRoleRepoMock{roles: []userdomain.UserRole{{RoleCode: "admin"}}}
	sessions := &loginSessionRepoMock{}
	uc := NewUseCase(users, roles, sessions, logrus.New())
	out, err := uc.Login(context.Background(), LoginInput{Email: "user@example.com", Password: "secret", IP: net.ParseIP("127.0.0.1"), UserAgent: "test-agent"})
	if err != nil {
		t.Fatal(err)
	}
	if out.UserID != "user-1" || out.Email != "user@example.com" || out.FullName != "Test User" {
		t.Fatalf("unexpected output: %#v", out)
	}
	if len(out.SessionToken) == 0 {
		t.Fatal("expected generated session token")
	}
	if len(out.Roles) != 1 || out.Roles[0] != "admin" {
		t.Fatalf("unexpected roles: %#v", out.Roles)
	}
	if sessions.session.UserID != "user-1" || sessions.session.TokenHash == out.SessionToken || sessions.session.UserAgent != "test-agent" {
		t.Fatalf("unexpected persisted session: %#v", sessions.session)
	}
	if users.updated.LastLoginAt == nil {
		t.Fatal("expected last login timestamp update")
	}
}

func TestLoginExecuteRejectsInvalidCredentials(t *testing.T) {
	hash, err := HashArgon2idPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		user     userdomain.User
		findErr  error
		password string
	}{
		{name: "missing user", findErr: domain.ErrNotFound, password: "secret"},
		{name: "wrong password", user: userdomain.User{ID: "user-1", Status: userdomain.StatusActive, PasswordHash: hash}, password: "wrong"},
		{name: "inactive user", user: userdomain.User{ID: "user-1", Status: userdomain.StatusInactive, PasswordHash: hash}, password: "secret"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uc := NewUseCase(&loginUserRepoMock{user: tc.user, err: tc.findErr}, &loginRoleRepoMock{}, &loginSessionRepoMock{}, logrus.New())
			_, err := uc.Login(context.Background(), LoginInput{Email: "user@example.com", Password: tc.password})
			if !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
		})
	}
}

func TestLoginExecuteReturnsSessionError(t *testing.T) {
	hash, err := HashArgon2idPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("session storage unavailable")
	uc := NewUseCase(&loginUserRepoMock{user: userdomain.User{ID: "user-1", Status: userdomain.StatusActive, PasswordHash: hash}}, &loginRoleRepoMock{}, &loginSessionRepoMock{err: wantErr}, logrus.New())
	if _, err := uc.Login(context.Background(), LoginInput{Password: "secret"}); !errors.Is(err, wantErr) {
		t.Fatalf("expected session error, got %v", err)
	}
}

func TestLoginRepositoryErrors(t *testing.T) {
	wantErr := errors.New("repository unavailable")
	hash, err := HashArgon2idPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		users *loginUserRepoMock
		roles *loginRoleRepoMock
	}{
		{name: "find user", users: &loginUserRepoMock{err: wantErr}},
		{name: "list roles", users: &loginUserRepoMock{user: userdomain.User{ID: "u", Status: userdomain.StatusActive, PasswordHash: hash}}, roles: &loginRoleRepoMock{err: wantErr}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			roles := tc.roles
			if roles == nil {
				roles = &loginRoleRepoMock{}
			}
			uc := NewUseCase(tc.users, roles, &loginSessionRepoMock{}, logrus.New())
			if _, err := uc.Login(context.Background(), LoginInput{Password: "secret"}); !errors.Is(err, wantErr) {
				t.Fatalf("expected %v, got %v", wantErr, err)
			}
		})
	}
}

func TestLogout(t *testing.T) {
	wantErr := errors.New("revoke failed")
	for _, tc := range []struct {
		name string
		err  error
	}{{name: "success"}, {name: "failure", err: wantErr}} {
		t.Run(tc.name, func(t *testing.T) {
			sessions := &loginSessionRepoMock{revokeErr: tc.err}
			uc := NewUseCase(&loginUserRepoMock{}, &loginRoleRepoMock{}, sessions, logrus.New())
			err := uc.Logout(context.Background(), LogoutInput{SessionID: "s-1"})
			if !errors.Is(err, tc.err) || sessions.revokedID != "s-1" {
				t.Fatalf("unexpected logout result: err=%v id=%q", err, sessions.revokedID)
			}
		})
	}
}

func TestMe(t *testing.T) {
	wantErr := errors.New("lookup failed")
	user := userdomain.User{ID: "u-1", Email: "u@example.com", Status: userdomain.StatusActive}
	t.Run("success", func(t *testing.T) {
		uc := NewUseCase(&loginUserRepoMock{user: user}, &loginRoleRepoMock{roles: []userdomain.UserRole{{RoleCode: "admin"}}}, &loginSessionRepoMock{}, logrus.New())
		out, err := uc.Me(context.Background(), "u-1")
		if err != nil || out.UserID != "u-1" || len(out.Roles) != 1 {
			t.Fatalf("unexpected result: %#v, %v", out, err)
		}
	})
	t.Run("find failure", func(t *testing.T) {
		uc := NewUseCase(&loginUserRepoMock{idErr: wantErr}, &loginRoleRepoMock{}, &loginSessionRepoMock{}, logrus.New())
		if _, err := uc.Me(context.Background(), "u-1"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("roles failure", func(t *testing.T) {
		uc := NewUseCase(&loginUserRepoMock{user: user}, &loginRoleRepoMock{err: wantErr}, &loginSessionRepoMock{}, logrus.New())
		if _, err := uc.Me(context.Background(), "u-1"); !errors.Is(err, wantErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestResetPassword(t *testing.T) {
	wantErr := errors.New("operation failed")
	user := userdomain.User{ID: "u-1"}
	cases := []struct {
		name     string
		users    *loginUserRepoMock
		sessions *loginSessionRepoMock
		want     error
	}{
		{name: "success", users: &loginUserRepoMock{user: user}, sessions: &loginSessionRepoMock{}},
		{name: "find failure", users: &loginUserRepoMock{idErr: wantErr}, sessions: &loginSessionRepoMock{}, want: wantErr},
		{name: "update failure", users: &loginUserRepoMock{user: user, updateErr: wantErr}, sessions: &loginSessionRepoMock{}, want: wantErr},
		{name: "revoke failure", users: &loginUserRepoMock{user: user}, sessions: &loginSessionRepoMock{revokeAllErr: wantErr}, want: wantErr},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uc := NewUseCase(tc.users, &loginRoleRepoMock{}, tc.sessions, logrus.New())
			err := uc.ResetPassword(context.Background(), ResetPasswordInput{UserID: "u-1", NewPassword: "new-secret"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if tc.want == nil && !VerifyArgon2idPassword(tc.users.updated.PasswordHash, "new-secret") {
				t.Fatal("password hash not updated")
			}
		})
	}
}

func TestArgon2idPasswordHelpers(t *testing.T) {
	hash, err := HashArgon2idPassword("secret")
	if err != nil || !VerifyArgon2idPassword(hash, "secret") || VerifyArgon2idPassword(hash, "wrong") {
		t.Fatalf("unexpected password verification: %v", err)
	}
	for _, malformed := range []string{"", "bad", "$argon2id$v=x$m=1,t=1,p=1$AA$AA", "$argon2id$v=19$m=x,t=1,p=1$AA$AA", "$argon2id$v=19$m=1,t=1,p=1$!$AA", "$argon2id$v=19$m=1,t=1,p=1$AA$!"} {
		if VerifyArgon2idPassword(malformed, "secret") {
			t.Errorf("accepted malformed hash %q", malformed)
		}
	}
	if hashToken("token") == "token" || len(generateRandomToken(32)) == 0 {
		t.Fatal("token helpers returned invalid values")
	}
	if subtleCompare([]byte("same"), []byte("same")) != true || subtleCompare([]byte("same"), []byte("diff")) || subtleCompare([]byte("a"), []byte("ab")) {
		t.Fatal("unexpected byte comparison")
	}
}

func TestNewUseCaseDefaultLogger(t *testing.T) {
	if NewUseCase(&loginUserRepoMock{}, &loginRoleRepoMock{}, &loginSessionRepoMock{}, nil).logger == nil {
		t.Fatal("expected default logger")
	}
}
