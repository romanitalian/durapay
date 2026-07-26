package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/lestrrat-go/jwx/v2/jwk"
)

type Claims struct {
	Sub   string
	Email string
	Scope string
}

type contextKey string

const claimsKey contextKey = "auth_claims"

type Validator interface {
	Validate(token string) (Claims, error)
}

type CognitoValidator struct {
	region     string
	userPoolID string
	clientID   string
	mu         sync.RWMutex
	keys       jwk.Set
	fetchedAt  time.Time
}

func NewCognitoValidator(region, userPoolID, clientID string) *CognitoValidator {
	return &CognitoValidator{
		region:     region,
		userPoolID: userPoolID,
		clientID:   clientID,
	}
}

func (v *CognitoValidator) jwksURL() string {
	var b strings.Builder
	b.WriteString("https://cognito-idp.")
	b.WriteString(v.region)
	b.WriteString(".amazonaws.com/")
	b.WriteString(v.userPoolID)
	b.WriteString("/.well-known/jwks.json")
	return b.String()
}

func (v *CognitoValidator) issuer() string {
	var b strings.Builder
	b.WriteString("https://cognito-idp.")
	b.WriteString(v.region)
	b.WriteString(".amazonaws.com/")
	b.WriteString(v.userPoolID)
	return b.String()
}

func (v *CognitoValidator) refreshKeys(ctx context.Context) error {
	set, err := jwk.Fetch(ctx, v.jwksURL())
	if err != nil {
		return fmt.Errorf("fetch jwks: %v", err)
	}
	v.mu.Lock()
	v.keys = set
	v.fetchedAt = time.Now()
	v.mu.Unlock()
	return nil
}

func (v *CognitoValidator) keyFunc(token *jwt.Token) (any, error) {
	if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
		return nil, fmt.Errorf("unexpected signing method")
	}
	v.mu.RLock()
	keys := v.keys
	stale := time.Since(v.fetchedAt) > time.Hour
	v.mu.RUnlock()
	if keys == nil || stale {
		if err := v.refreshKeys(context.Background()); err != nil {
			return nil, err
		}
		v.mu.RLock()
		keys = v.keys
		v.mu.RUnlock()
	}
	kid, _ := token.Header["kid"].(string)
	key, found := keys.LookupKeyID(kid)
	if !found {
		return nil, fmt.Errorf("kid not found")
	}
	var raw any
	if err := key.Raw(&raw); err != nil {
		return nil, fmt.Errorf("raw key: %v", err)
	}
	return raw, nil
}

func (v *CognitoValidator) Validate(tokenStr string) (Claims, error) {
	parsed, err := jwt.Parse(tokenStr, v.keyFunc, jwt.WithIssuer(v.issuer()), jwt.WithAudience(v.clientID))
	if err != nil {
		return Claims{}, fmt.Errorf("parse jwt: %v", err)
	}
	if !parsed.Valid {
		return Claims{}, fmt.Errorf("invalid jwt")
	}
	mapClaims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return Claims{}, fmt.Errorf("invalid claims type")
	}
	sub, _ := mapClaims["sub"].(string)
	email, _ := mapClaims["email"].(string)
	scope, _ := mapClaims["scope"].(string)
	return Claims{Sub: sub, Email: email, Scope: scope}, nil
}

type DisabledValidator struct{}

func (DisabledValidator) Validate(_ string) (Claims, error) {
	return Claims{Sub: "local-dev", Email: "dev@local"}, nil
}

func MW(validator Validator, disabled bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/healthz", "/readyz", "/metrics", "/openapi.yaml":
				next.ServeHTTP(w, r)
				return
			}
			if disabled {
				ctx := context.WithValue(r.Context(), claimsKey, Claims{Sub: "local-dev", Email: "dev@local"})
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			authHeader := r.Header.Get("Authorization")
			if !strings.HasPrefix(authHeader, "Bearer ") {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing bearer token"})
				return
			}
			token := strings.TrimPrefix(authHeader, "Bearer ")
			claims, err := validator.Validate(token)
			if err != nil {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid token"})
				return
			}
			ctx := context.WithValue(r.Context(), claimsKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func ClaimsFromContext(ctx context.Context) (Claims, bool) {
	c, ok := ctx.Value(claimsKey).(Claims)
	return c, ok
}

func writeJSON(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
