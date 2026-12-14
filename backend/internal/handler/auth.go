package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/service"
)

const LoginBodyLimit = 8192

type AuthService interface {
	Login(context.Context, string, string) (model.Session, string, error)
}

type SessionService interface {
	Logout(context.Context, model.Session) error
}

type Auth struct {
	LoginService   AuthService
	SessionService SessionService
	SecureCookie   bool
}

type verifiedSessionKey struct{}

// WithVerifiedSession is for server code that has already validated the session.
func WithVerifiedSession(ctx context.Context, session model.Session) context.Context {
	return context.WithValue(ctx, verifiedSessionKey{}, session)
}

type sessionDTO struct {
	Email     string    `json:"email"`
	CSRFToken string    `json:"csrf_token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type authError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// Once headers are committed there is no second response on write failure.
	_ = json.NewEncoder(w).Encode(value)
}

func rejectAuth(w http.ResponseWriter, status int) {
	var value authError
	switch status {
	case http.StatusBadRequest:
		value = authError{"BAD_REQUEST", "Синтаксически некорректный запрос."}
	case http.StatusUnauthorized:
		value = authError{"UNAUTHORIZED", "Сессия отсутствует или истекла, либо неверные данные входа."}
	case http.StatusRequestEntityTooLarge:
		value = authError{"PAYLOAD_TOO_LARGE", "Превышен размер файла или тела."}
	case http.StatusUnsupportedMediaType:
		value = authError{"UNSUPPORTED_MEDIA_TYPE", "Неподдерживаемый Content-Type."}
	case http.StatusUnprocessableEntity:
		value = authError{"VALIDATION_ERROR", "Недопустимое значение поля."}
	default:
		value = authError{"INTERNAL_ERROR", "Внутренняя ошибка."}
	}
	writeJSON(w, status, value)
}

func readLogin(w http.ResponseWriter, r *http.Request) (email, password string, status int) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return "", "", http.StatusUnsupportedMediaType
	}
	body := http.MaxBytesReader(w, r.Body, LoginBodyLimit)
	data, err := io.ReadAll(body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return "", "", http.StatusRequestEntityTooLarge
	}
	if err != nil || !utf8.Valid(data) || !json.Valid(data) || !validJSONSurrogates(data) {
		return "", "", http.StatusBadRequest
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || len(fields) != 2 ||
		json.Unmarshal(fields["email"], &email) != nil ||
		json.Unmarshal(fields["password"], &password) != nil {
		return "", "", http.StatusUnprocessableEntity
	}
	normalized, valid := service.NormalizeEmail(email)
	if !valid || !service.ValidPassword(password) {
		return "", "", http.StatusUnprocessableEntity
	}
	return normalized, password, 0
}

// validJSONSurrogates requires syntactically valid JSON. It consumes escaped
// backslashes as a unit so literal sequences such as "\\uD800" stay literal.
func validJSONSurrogates(data []byte) bool {
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		i++
		if data[i] != 'u' {
			continue
		}
		unit, _ := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		i += 4
		switch {
		case unit >= 0xDC00 && unit <= 0xDFFF:
			return false
		case unit >= 0xD800 && unit <= 0xDBFF:
			if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
				return false
			}
			low, _ := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
			if low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}

func (h Auth) cookie(value string, expiry time.Time) *http.Cookie {
	return &http.Cookie{
		Name: "session_id", Value: value, Path: "/", Expires: expiry,
		HttpOnly: true, Secure: h.SecureCookie, SameSite: http.SameSiteLaxMode,
	}
}

func respondSession(w http.ResponseWriter, session model.Session) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, sessionDTO{session.User.Email, service.EncodeCSRF(session), session.ExpiresAt.UTC()})
}

func respondServiceError(w http.ResponseWriter, err error) {
	if errors.Is(err, service.ErrUnauthorized) {
		rejectAuth(w, http.StatusUnauthorized)
		return
	}
	rejectAuth(w, http.StatusInternalServerError)
}

func (h Auth) Login(w http.ResponseWriter, r *http.Request) {
	email, password, status := readLogin(w, r)
	if status != 0 {
		rejectAuth(w, status)
		return
	}
	session, token, err := h.LoginService.Login(r.Context(), email, password)
	if err != nil {
		respondServiceError(w, err)
		return
	}
	http.SetCookie(w, h.cookie(token, session.ExpiresAt))
	respondSession(w, session)
}

func (h Auth) Session(w http.ResponseWriter, r *http.Request) {
	session, ok := r.Context().Value(verifiedSessionKey{}).(model.Session)
	if !ok {
		rejectAuth(w, http.StatusUnauthorized)
		return
	}
	respondSession(w, session)
}

func (h Auth) Logout(w http.ResponseWriter, r *http.Request) {
	session, ok := r.Context().Value(verifiedSessionKey{}).(model.Session)
	if !ok {
		rejectAuth(w, http.StatusUnauthorized)
		return
	}
	if err := h.SessionService.Logout(r.Context(), session); err != nil {
		respondServiceError(w, err)
		return
	}
	cookie := h.cookie("", time.Unix(1, 0))
	cookie.MaxAge = -1
	http.SetCookie(w, cookie)
	w.WriteHeader(http.StatusNoContent)
}
