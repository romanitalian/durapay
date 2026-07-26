package adminauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
	"golang.org/x/crypto/bcrypt"
)

const (
	CookieName     = "admin_session"
	CSRFFieldName  = "csrf_token"
	sessionTTL     = 24 * time.Hour
	AuthModeLocal  = "local"
	AuthModeCognito = "cognito"
)

type contextKey string

const (
	userKey    contextKey = "admin_user"
	sessionKey contextKey = "admin_session"
)

type RoleRank int

const (
	RoleViewer RoleRank = iota
	RoleOperator
	RoleAdmin
)

func RankOf(role string) RoleRank {
	switch role {
	case domain.AdminRoleAdmin:
		return RoleAdmin
	case domain.AdminRoleOperator:
		return RoleOperator
	default:
		return RoleViewer
	}
}

func RoleAtLeast(role string, min RoleRank) bool {
	return RankOf(role) >= min
}

type Manager struct {
	users    repo.AdminUserRepository
	sessions repo.SessionRepository
	secure   bool
}

func NewManager(users repo.AdminUserRepository, sessions repo.SessionRepository, secureCookie bool) *Manager {
	return &Manager{users: users, sessions: sessions, secure: secureCookie}
}

func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %v", err)
	}
	return string(b), nil
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("rand: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func NewState() (string, error) {
	return randomToken(24)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (m *Manager) CreateSession(ctx context.Context, userID string) (rawToken string, session domain.AdminSession, err error) {
	rawToken, err = randomToken(32)
	if err != nil {
		return "", domain.AdminSession{}, err
	}
	csrf, err := randomToken(24)
	if err != nil {
		return "", domain.AdminSession{}, err
	}
	now := time.Now().UTC()
	session = domain.AdminSession{
		ID:         hashToken(rawToken),
		UserID:     userID,
		CSRFSecret: csrf,
		ExpiresAt:  now.Add(sessionTTL),
		CreatedAt:  now,
	}
	if err := m.sessions.Create(ctx, session); err != nil {
		return "", domain.AdminSession{}, err
	}
	return rawToken, session, nil
}

func (m *Manager) SetSessionCookie(w http.ResponseWriter, rawToken string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   m.secure,
		MaxAge:   int(sessionTTL.Seconds()),
	})
}

func (m *Manager) ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   m.secure,
		MaxAge:   -1,
	})
}

func (m *Manager) DestroySession(ctx context.Context, r *http.Request, w http.ResponseWriter) {
	c, err := r.Cookie(CookieName)
	if err == nil && c.Value != "" {
		_ = m.sessions.Delete(ctx, hashToken(c.Value))
	}
	m.ClearSessionCookie(w)
}

func (m *Manager) LoginLocal(ctx context.Context, email, password string) (domain.AdminUser, string, domain.AdminSession, error) {
	user, err := m.users.GetByEmail(ctx, strings.TrimSpace(strings.ToLower(email)))
	if err != nil {
		return domain.AdminUser{}, "", domain.AdminSession{}, fmt.Errorf("invalid credentials")
	}
	if !user.Active {
		return domain.AdminUser{}, "", domain.AdminSession{}, fmt.Errorf("account disabled")
	}
	if user.PasswordHash == "" || !CheckPassword(user.PasswordHash, password) {
		return domain.AdminUser{}, "", domain.AdminSession{}, fmt.Errorf("invalid credentials")
	}
	raw, session, err := m.CreateSession(ctx, user.ID)
	if err != nil {
		return domain.AdminUser{}, "", domain.AdminSession{}, err
	}
	return user, raw, session, nil
}

func (m *Manager) BootstrapAdmin(ctx context.Context, email, password string) error {
	n, err := m.users.Count(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if email == "" || password == "" {
		return fmt.Errorf("bootstrap email and password required when no admin users exist")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return m.users.Create(ctx, domain.AdminUser{
		ID:           newUUID(),
		Email:        strings.ToLower(strings.TrimSpace(email)),
		PasswordHash: hash,
		Role:         domain.AdminRoleAdmin,
		Active:       true,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
}

func (m *Manager) LoadFromRequest(ctx context.Context, r *http.Request) (domain.AdminUser, domain.AdminSession, error) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return domain.AdminUser{}, domain.AdminSession{}, fmt.Errorf("no session")
	}
	session, err := m.sessions.GetByID(ctx, hashToken(c.Value))
	if err != nil {
		return domain.AdminUser{}, domain.AdminSession{}, err
	}
	if time.Now().UTC().After(session.ExpiresAt) {
		_ = m.sessions.Delete(ctx, session.ID)
		return domain.AdminUser{}, domain.AdminSession{}, fmt.Errorf("session expired")
	}
	user, err := m.users.GetByID(ctx, session.UserID)
	if err != nil {
		return domain.AdminUser{}, domain.AdminSession{}, err
	}
	if !user.Active {
		return domain.AdminUser{}, domain.AdminSession{}, fmt.Errorf("account disabled")
	}
	return user, session, nil
}

func (m *Manager) AuthMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, session, err := m.LoadFromRequest(r.Context(), r)
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), userKey, user)
		ctx = context.WithValue(ctx, sessionKey, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *Manager) RequireRole(min RoleRank) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := UserFromContext(r.Context())
			if !ok || !RoleAtLeast(user.Role, min) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (m *Manager) CSRFCheck(r *http.Request) bool {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		return false
	}
	token := r.FormValue(CSRFFieldName)
	if token == "" {
		token = r.Header.Get("X-CSRF-Token")
	}
	return token != "" && token == session.CSRFSecret
}

func UserFromContext(ctx context.Context) (domain.AdminUser, bool) {
	u, ok := ctx.Value(userKey).(domain.AdminUser)
	return u, ok
}

func SessionFromContext(ctx context.Context) (domain.AdminSession, bool) {
	s, ok := ctx.Value(sessionKey).(domain.AdminSession)
	return s, ok
}

func ValidRole(role string) bool {
	switch role {
	case domain.AdminRoleAdmin, domain.AdminRoleOperator, domain.AdminRoleViewer:
		return true
	default:
		return false
	}
}
