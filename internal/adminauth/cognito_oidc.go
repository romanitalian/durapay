package adminauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
)

type CognitoConfig struct {
	Region       string
	UserPoolID   string
	ClientID     string
	ClientSecret string
	Domain       string
	RedirectURI  string
	GroupAdmin   string
	GroupOperator string
	GroupViewer  string
}

type CognitoOIDC struct {
	cfg   CognitoConfig
	users repo.AdminUserRepository
	http  *http.Client
}

func NewCognitoOIDC(cfg CognitoConfig, users repo.AdminUserRepository) *CognitoOIDC {
	return &CognitoOIDC{
		cfg:   cfg,
		users: users,
		http:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *CognitoOIDC) AuthorizeURL(state string) string {
	var b strings.Builder
	b.WriteString("https://")
	b.WriteString(c.cfg.Domain)
	b.WriteString("/oauth2/authorize?client_id=")
	b.WriteString(url.QueryEscape(c.cfg.ClientID))
	b.WriteString("&response_type=code&scope=")
	b.WriteString(url.QueryEscape("openid email profile"))
	b.WriteString("&redirect_uri=")
	b.WriteString(url.QueryEscape(c.cfg.RedirectURI))
	b.WriteString("&state=")
	b.WriteString(url.QueryEscape(state))
	return b.String()
}

type tokenRS struct {
	IDToken string `json:"id_token"`
}

func (c *CognitoOIDC) ExchangeCode(ctx context.Context, code string) (domain.AdminUser, error) {
	tokenURL := fmt.Sprintf("https://%s/oauth2/token", c.cfg.Domain)
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", c.cfg.ClientID)
	form.Set("code", code)
	form.Set("redirect_uri", c.cfg.RedirectURI)
	if c.cfg.ClientSecret != "" {
		form.Set("client_secret", c.cfg.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return domain.AdminUser{}, fmt.Errorf("token request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return domain.AdminUser{}, fmt.Errorf("token exchange: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return domain.AdminUser{}, fmt.Errorf("read token body: %v", err)
	}
	if resp.StatusCode >= 300 {
		return domain.AdminUser{}, fmt.Errorf("token exchange status %d: %s", resp.StatusCode, string(body))
	}
	var tok tokenRS
	if err := json.Unmarshal(body, &tok); err != nil {
		return domain.AdminUser{}, fmt.Errorf("decode token: %v", err)
	}
	email, role, err := c.parseIDToken(tok.IDToken)
	if err != nil {
		return domain.AdminUser{}, err
	}
	now := time.Now().UTC()
	user := domain.AdminUser{
		ID:        newUUID(),
		Email:     strings.ToLower(email),
		Role:      role,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	return c.users.UpsertByEmail(ctx, user)
}

func (c *CognitoOIDC) parseIDToken(idToken string) (email string, role string, err error) {
	parsed, _, err := jwt.NewParser().ParseUnverified(idToken, jwt.MapClaims{})
	if err != nil {
		return "", "", fmt.Errorf("parse id token: %v", err)
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return "", "", fmt.Errorf("invalid id token claims")
	}
	email, _ = claims["email"].(string)
	if email == "" {
		return "", "", fmt.Errorf("email missing in id token")
	}
	groups := extractGroups(claims["cognito:groups"])
	role = c.mapRole(groups)
	return email, role, nil
}

func extractGroups(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if ok {
			out = append(out, s)
		}
	}
	return out
}

func (c *CognitoOIDC) mapRole(groups []string) string {
	adminG := c.cfg.GroupAdmin
	if adminG == "" {
		adminG = "admin"
	}
	opG := c.cfg.GroupOperator
	if opG == "" {
		opG = "operator"
	}
	viewG := c.cfg.GroupViewer
	if viewG == "" {
		viewG = "viewer"
	}
	for _, g := range groups {
		if g == adminG {
			return domain.AdminRoleAdmin
		}
	}
	for _, g := range groups {
		if g == opG {
			return domain.AdminRoleOperator
		}
	}
	for _, g := range groups {
		if g == viewG {
			return domain.AdminRoleViewer
		}
	}
	return domain.AdminRoleViewer
}
