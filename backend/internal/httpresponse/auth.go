package httpresponse

import (
	"encoding/json"
	"net/http"
)

type authError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// Once headers are committed there is no second response on write failure.
	_ = json.NewEncoder(w).Encode(value)
}

func RejectAuth(w http.ResponseWriter, status int) {
	w.Header().Set("Cache-Control", "no-store")
	var value authError
	switch status {
	case http.StatusBadRequest:
		value = authError{"BAD_REQUEST", "Синтаксически некорректный запрос."}
	case http.StatusForbidden:
		value = authError{"FORBIDDEN", "Origin или CSRF-токен отсутствует или недопустим."}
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
	JSON(w, status, value)
}
