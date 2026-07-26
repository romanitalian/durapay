package adminui

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/romanitalian/durapay/internal/adminauth"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/service"
	"github.com/romanitalian/durapay/internal/telemetry"
)

//go:embed templates/*.html
var templateFS embed.FS

type Handler struct {
	svc      *service.AdminService
	auth     *adminauth.Manager
	cognito  *adminauth.CognitoOIDC
	authMode string
	logger   *telemetry.Logger
	tpl      *template.Template
}

func NewHandler(
	svc *service.AdminService,
	auth *adminauth.Manager,
	cognito *adminauth.CognitoOIDC,
	authMode string,
	logger *telemetry.Logger,
) (*Handler, error) {
	funcs := template.FuncMap{
		"canWrite": func(role string) bool {
			return adminauth.RoleAtLeast(role, adminauth.RoleOperator)
		},
		"canAdmin": func(role string) bool {
			return adminauth.RoleAtLeast(role, adminauth.RoleAdmin)
		},
		"fmtTime": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.UTC().Format(time.RFC3339)
		},
	}
	tpl, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %v", err)
	}
	return &Handler{
		svc:      svc,
		auth:     auth,
		cognito:  cognito,
		authMode: authMode,
		logger:   logger,
		tpl:      tpl,
	}, nil
}

func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /login", h.loginForm)
	mux.HandleFunc("POST /login", h.loginSubmit)
	mux.HandleFunc("POST /logout", h.logout)
	mux.HandleFunc("GET /auth/cognito", h.cognitoLogin)
	mux.HandleFunc("GET /auth/callback", h.cognitoCallback)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	protected := http.NewServeMux()
	protected.HandleFunc("GET /{$}", h.dashboard)
	protected.HandleFunc("GET /orders", h.ordersList)
	protected.HandleFunc("GET /orders/{id}", h.orderDetail)
	protected.Handle("POST /orders/{id}/cancel", h.withRole(adminauth.RoleOperator, h.cancelOrder))
	protected.Handle("POST /orders/{id}/retry", h.withRole(adminauth.RoleOperator, h.retryOrder))
	protected.Handle("POST /orders/{id}/resend", h.withRole(adminauth.RoleOperator, h.resendNotify))
	protected.HandleFunc("GET /flags", h.flagsList)
	protected.Handle("POST /flags", h.withRole(adminauth.RoleOperator, h.flagsSave))
	protected.Handle("GET /users", h.withRole(adminauth.RoleAdmin, h.usersList))
	protected.Handle("POST /users", h.withRole(adminauth.RoleAdmin, h.usersCreate))
	protected.Handle("POST /users/{id}", h.withRole(adminauth.RoleAdmin, h.usersUpdate))

	mux.Handle("/", h.auth.AuthMW(protected))
}

func (h *Handler) withRole(min adminauth.RoleRank, fn http.HandlerFunc) http.Handler {
	return h.auth.RequireRole(min)(fn)
}

type pageData struct {
	Title   string
	User    domain.AdminUser
	CSRF    string
	Flash   string
	Error   string
	AuthMode string
	Data    any
}

func (h *Handler) render(w http.ResponseWriter, r *http.Request, name string, title string, data any, flash, errMsg string) {
	user, _ := adminauth.UserFromContext(r.Context())
	session, _ := adminauth.SessionFromContext(r.Context())
	pd := pageData{
		Title:    title,
		User:     user,
		CSRF:     session.CSRFSecret,
		Flash:    flash,
		Error:    errMsg,
		AuthMode: h.authMode,
		Data:     data,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tpl.ExecuteTemplate(w, name, pd); err != nil {
		h.logger.Error("render template failed", map[string]any{"error": err.Error(), "template": name})
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

func (h *Handler) requireCSRF(w http.ResponseWriter, r *http.Request) bool {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return false
	}
	if !h.auth.CSRFCheck(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return false
	}
	return true
}

func (h *Handler) loginForm(w http.ResponseWriter, r *http.Request) {
	if h.authMode == adminauth.AuthModeCognito {
		http.Redirect(w, r, "/auth/cognito", http.StatusSeeOther)
		return
	}
	if _, _, err := h.auth.LoadFromRequest(r.Context(), r); err == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	_ = h.tpl.ExecuteTemplate(w, "login.html", pageData{Title: "Login", AuthMode: h.authMode})
}

func (h *Handler) loginSubmit(w http.ResponseWriter, r *http.Request) {
	if h.authMode != adminauth.AuthModeLocal {
		http.Error(w, "local auth disabled", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	user, raw, _, err := h.auth.LoginLocal(r.Context(), r.FormValue("email"), r.FormValue("password"))
	if err != nil {
		_ = h.tpl.ExecuteTemplate(w, "login.html", pageData{Title: "Login", Error: "invalid credentials", AuthMode: h.authMode})
		return
	}
	h.auth.SetSessionCookie(w, raw)
	h.logger.Info("admin login", map[string]any{"email": user.Email, "role": user.Role})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	h.auth.DestroySession(r.Context(), r, w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (h *Handler) cognitoLogin(w http.ResponseWriter, r *http.Request) {
	if h.cognito == nil {
		http.Error(w, "cognito not configured", http.StatusBadRequest)
		return
	}
	state, err := adminauth.NewState()
	if err != nil {
		http.Error(w, "state failed", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "admin_oidc_state",
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})
	http.Redirect(w, r, h.cognito.AuthorizeURL(state), http.StatusSeeOther)
}

func (h *Handler) cognitoCallback(w http.ResponseWriter, r *http.Request) {
	if h.cognito == nil {
		http.Error(w, "cognito not configured", http.StatusBadRequest)
		return
	}
	stateCookie, err := r.Cookie("admin_oidc_state")
	if err != nil || stateCookie.Value == "" || stateCookie.Value != r.URL.Query().Get("state") {
		http.Error(w, "invalid state", http.StatusBadRequest)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}
	user, err := h.cognito.ExchangeCode(r.Context(), code)
	if err != nil {
		h.logger.Error("cognito exchange failed", map[string]any{"error": err.Error()})
		http.Error(w, "auth failed", http.StatusUnauthorized)
		return
	}
	raw, _, err := h.auth.CreateSession(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "session failed", http.StatusInternalServerError)
		return
	}
	h.auth.SetSessionCookie(w, raw)
	http.SetCookie(w, &http.Cookie{Name: "admin_oidc_state", Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	counts, err := h.svc.Dashboard(r.Context())
	if err != nil {
		h.render(w, r, "layout.html", "Dashboard", nil, "", err.Error())
		return
	}
	h.render(w, r, "dashboard.html", "Dashboard", counts, "", "")
}

type ordersPageData struct {
	Orders []domain.Order
	Total  int
	Status string
	Limit  int
	Offset int
}

func (h *Handler) ordersList(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 {
		limit = 50
	}
	orders, total, err := h.svc.ListOrders(r.Context(), domain.OrderListFilter{
		Status: status,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		h.render(w, r, "orders.html", "Orders", ordersPageData{}, "", err.Error())
		return
	}
	h.render(w, r, "orders.html", "Orders", ordersPageData{
		Orders: orders,
		Total:  total,
		Status: status,
		Limit:  limit,
		Offset: offset,
	}, "", "")
}

func (h *Handler) orderDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	detail, err := h.svc.GetOrderDetail(r.Context(), id)
	flash := r.URL.Query().Get("flash")
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	h.render(w, r, "order_detail.html", "Order", detail, flash, errMsg)
}

func (h *Handler) cancelOrder(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	id := r.PathValue("id")
	if err := h.svc.CancelOrder(r.Context(), id); err != nil {
		http.Redirect(w, r, "/orders/"+id+"?flash="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/orders/"+id+"?flash=cancelled", http.StatusSeeOther)
}

func (h *Handler) retryOrder(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	id := r.PathValue("id")
	if err := h.svc.RetryOrder(r.Context(), id); err != nil {
		http.Redirect(w, r, "/orders/"+id+"?flash="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/orders/"+id+"?flash=retried", http.StatusSeeOther)
}

func (h *Handler) resendNotify(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	id := r.PathValue("id")
	if err := h.svc.ResendNotify(r.Context(), id); err != nil {
		http.Redirect(w, r, "/orders/"+id+"?flash="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/orders/"+id+"?flash=notify_resent", http.StatusSeeOther)
}

func (h *Handler) flagsList(w http.ResponseWriter, r *http.Request) {
	flags, err := h.svc.ListFlags(r.Context())
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	h.render(w, r, "flags.html", "Feature Flags", flags, r.URL.Query().Get("flash"), errMsg)
}

func (h *Handler) flagsSave(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	user, _ := adminauth.UserFromContext(r.Context())
	name := strings.TrimSpace(r.FormValue("name"))
	enabled := r.FormValue("enabled") == "on" || r.FormValue("enabled") == "true" || r.FormValue("enabled") == "1"
	if err := h.svc.SetFlag(r.Context(), name, enabled, user.Email); err != nil {
		http.Redirect(w, r, "/flags?flash="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/flags?flash=saved", http.StatusSeeOther)
}

func (h *Handler) usersList(w http.ResponseWriter, r *http.Request) {
	users, err := h.svc.ListUsers(r.Context())
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	h.render(w, r, "users.html", "Users", users, r.URL.Query().Get("flash"), errMsg)
}

func (h *Handler) usersCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	err := h.svc.CreateUser(r.Context(), service.CreateAdminUserRQ{
		Email:    r.FormValue("email"),
		Password: r.FormValue("password"),
		Role:     r.FormValue("role"),
	})
	if err != nil {
		http.Redirect(w, r, "/users?flash="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/users?flash=created", http.StatusSeeOther)
}

func (h *Handler) usersUpdate(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	active := r.FormValue("active") == "on" || r.FormValue("active") == "true" || r.FormValue("active") == "1"
	err := h.svc.UpdateUser(r.Context(), service.UpdateAdminUserRQ{
		ID:       r.PathValue("id"),
		Email:    r.FormValue("email"),
		Password: r.FormValue("password"),
		Role:     r.FormValue("role"),
		Active:   active,
	})
	if err != nil {
		http.Redirect(w, r, "/users?flash="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/users?flash=updated", http.StatusSeeOther)
}

func urlQuery(s string) string {
	return url.QueryEscape(s)
}
