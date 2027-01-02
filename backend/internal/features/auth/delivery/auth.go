package delivery

import (
	"context"
	"net/http"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/features/auth/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type AuthService interface {
	Register(ctx context.Context, email, password string) (model.User, error)
	Login(ctx context.Context, ip, email, password string) (model.Tokens, error)
	Refresh(ctx context.Context, token string) (model.Tokens, error)
	Authenticate(ctx context.Context, token string) (userID int64, sessionID string, err error)
	Logout(ctx context.Context, sessionID string) error
	ChangePassword(ctx context.Context, ip string, userID int64, sessionID, current, next string) error
	DeleteAccount(ctx context.Context, ip string, userID int64, password string) error
	ForgotPassword(ctx context.Context, ip, email string) error
	ResetPassword(ctx context.Context, ip, token, password string) error
}

type AuthHandler struct{ svc AuthService }

// Register создаёт пользователя.
//
//	@Summary	Регистрация
//	@ID	register
//	@Tags	auth
//	@Accept	json
//	@Produce	json
//	@Param	body	body	schema.RegisterRequest	true	"Почта и пароль"
//	@Success	201	{object}	schema.UserResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, password_too_long"
//	@Failure	409	{object}	httpx.ErrorResponse	"already_exists"
//	@Router	/auth/register [post]
func (h *AuthHandler) Register(c *gin.Context) {
	var req schema.RegisterRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	u, err := h.svc.Register(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusCreated, schema.UserResponse{
		ID:        u.ID,
		Email:     u.Email,
		CreatedAt: u.CreatedAt,
	})
}

// Login выдаёт access-токен и ставит cookie с refresh-токеном.
//
//	@Summary	Вход
//	@Description	Refresh-токен приходит в cookie `__Host-refresh_token`, коду на странице он недоступен.
//	@ID	login
//	@Tags	auth
//	@Accept	json
//	@Produce	json
//	@Param	body	body	schema.LoginRequest	true	"Почта и пароль"
//	@Success	200	{object}	schema.TokenResponse
//	@Header	200	{string}	Set-Cookie	"__Host-refresh_token"
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Failure	401	{object}	httpx.ErrorResponse	"invalid_credentials"
//	@Failure	403	{object}	httpx.ErrorResponse	"cross_origin"
//	@Failure	429	{object}	httpx.ErrorResponse	"too_many_attempts"
//	@Header	429	{integer}	Retry-After	"через сколько секунд повторить"
//	@Router	/auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req schema.LoginRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	tokens, err := h.svc.Login(c.Request.Context(), c.ClientIP(), req.Email, req.Password)
	if err != nil {
		_ = c.Error(err)
		return
	}

	sendTokens(c, tokens)
}

// Refresh меняет refresh-токен из cookie на новую пару.
//
//	@Summary	Новый access-токен
//	@Description	Тела нет: браузер сам отправит cookie `__Host-refresh_token` и сохранит новую.
//	@ID	refresh
//	@Tags	auth
//	@Produce	json
//	@Success	200	{object}	schema.TokenResponse
//	@Header	200	{string}	Set-Cookie	"__Host-refresh_token"
//	@Failure	401	{object}	httpx.ErrorResponse	"unauthorized, refresh_token_reused: войти заново"
//	@Failure	403	{object}	httpx.ErrorResponse	"cross_origin"
//	@Router	/auth/refresh [post]
func (h *AuthHandler) Refresh(c *gin.Context) {
	token, err := c.Request.Cookie(refreshCookie)
	if err != nil {
		_ = c.Error(apperr.ErrUnauthorized)
		return
	}

	tokens, err := h.svc.Refresh(c.Request.Context(), token.Value)
	if err != nil {
		_ = c.Error(err)
		return
	}

	sendTokens(c, tokens)
}

func sendTokens(c *gin.Context, t model.Tokens) {
	c.Header("Cache-Control", "no-store") // токены не должны остаться в кэше браузера или прокси
	setRefreshCookie(c, t.Refresh, t.RefreshTTL)
	c.JSON(http.StatusOK, schema.TokenResponse{AccessToken: t.Access})
}

// Logout закрывает текущую сессию.
//
//	@Summary	Выход
//	@ID	logout
//	@Tags	auth
//	@Produce	json
//	@Success	204
//	@Security	Bearer
//	@Router	/auth/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	if err := h.svc.Logout(c.Request.Context(), httpx.SessionID(c)); err != nil {
		_ = c.Error(err)
		return
	}

	clearRefreshCookie(c)
	c.Status(http.StatusNoContent)
}

// ChangePassword меняет пароль.
//
//	@Summary	Сменить пароль
//	@Description	Остальные сессии закрываются, текущая остаётся.
//	@ID	changePassword
//	@Tags	auth
//	@Accept	json
//	@Produce	json
//	@Param	body	body	schema.ChangePasswordRequest	true	"Текущий и новый пароль"
//	@Success	204
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, password_too_long"
//	@Failure	403	{object}	httpx.ErrorResponse	"wrong_password"
//	@Failure	429	{object}	httpx.ErrorResponse	"too_many_attempts"
//	@Header	429	{integer}	Retry-After	"через сколько секунд повторить"
//	@Security	Bearer
//	@Router	/auth/password [post]
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req schema.ChangePasswordRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	err := h.svc.ChangePassword(c.Request.Context(), c.ClientIP(), httpx.UserID(c), httpx.SessionID(c),
		req.CurrentPassword, req.NewPassword)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

// DeleteAccount удаляет аккаунт.
//
//	@Summary	Удалить аккаунт и все данные
//	@Description	Восстановить данные нельзя.
//	@ID	deleteAccount
//	@Tags	auth
//	@Accept	json
//	@Produce	json
//	@Param	body	body	schema.DeleteAccountRequest	true	"Пароль"
//	@Success	204
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Failure	403	{object}	httpx.ErrorResponse	"wrong_password"
//	@Failure	429	{object}	httpx.ErrorResponse	"too_many_attempts"
//	@Header	429	{integer}	Retry-After	"через сколько секунд повторить"
//	@Security	Bearer
//	@Router	/auth/delete-account [post]
func (h *AuthHandler) DeleteAccount(c *gin.Context) {
	var req schema.DeleteAccountRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	if err := h.svc.DeleteAccount(c.Request.Context(), c.ClientIP(), httpx.UserID(c), req.Password); err != nil {
		_ = c.Error(err)
		return
	}

	clearRefreshCookie(c)
	c.Status(http.StatusNoContent)
}

// ForgotPassword отправляет письмо со ссылкой.
//
//	@Summary	Письмо для сброса пароля
//	@Description	Ответ одинаковый, даже если такой почты нет.
//	@ID	forgotPassword
//	@Tags	auth
//	@Accept	json
//	@Produce	json
//	@Param	body	body	schema.ForgotPasswordRequest	true	"Почта"
//	@Success	204
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Failure	429	{object}	httpx.ErrorResponse	"too_many_attempts"
//	@Header	429	{integer}	Retry-After	"через сколько секунд повторить"
//	@Router	/auth/forgot-password [post]
func (h *AuthHandler) ForgotPassword(c *gin.Context) {
	var req schema.ForgotPasswordRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	if err := h.svc.ForgotPassword(c.Request.Context(), c.ClientIP(), req.Email); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

// ResetPassword меняет пароль по ссылке.
//
//	@Summary	Новый пароль по ссылке из письма
//	@Description	Все сессии закрываются.
//	@ID	resetPassword
//	@Tags	auth
//	@Accept	json
//	@Produce	json
//	@Param	body	body	schema.ResetPasswordRequest	true	"Токен из ссылки и новый пароль"
//	@Success	204
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, password_too_long, reset_link_invalid"
//	@Router	/auth/reset-password [post]
func (h *AuthHandler) ResetPassword(c *gin.Context) {
	var req schema.ResetPasswordRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	if err := h.svc.ResetPassword(c.Request.Context(), c.ClientIP(), req.Token, req.NewPassword); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

// Register подключает маршруты, доступные без токена.
func Register(r gin.IRoutes, svc AuthService) {
	h := &AuthHandler{svc: svc}
	r.POST("/auth/register", h.Register)
	// Эти двое ставят cookie, поэтому чужим сайтам они недоступны.
	r.POST("/auth/login", httpx.SameOrigin(), h.Login)
	r.POST("/auth/refresh", httpx.SameOrigin(), h.Refresh) // без access-токена: он к этому времени истёк
	r.POST("/auth/forgot-password", h.ForgotPassword)
	r.POST("/auth/reset-password", h.ResetPassword)
}

// RegisterPrivate подключает маршруты, которым нужен токен.
func RegisterPrivate(r gin.IRoutes, svc AuthService) {
	h := &AuthHandler{svc: svc}
	r.POST("/auth/logout", h.Logout)
	r.POST("/auth/password", h.ChangePassword)
	r.POST("/auth/delete-account", h.DeleteAccount) // не DELETE: ему нужно тело, а часть прокси его отбрасывает
}
