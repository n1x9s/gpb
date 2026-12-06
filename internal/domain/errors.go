package domain

import "errors"

type ErrorKind uint8

const (
	Invalid ErrorKind = iota
	Unauthorized
	Forbidden
	NotFound
	Conflict
	Unprocessable
	TooLarge
	Unsupported
	Unavailable
)

type Error struct {
	Kind          ErrorKind
	Code, Message string
}

func (e *Error) Error() string { return e.Message }

func NewError(kind ErrorKind, code, message string) error { return &Error{kind, code, message} }

var ErrNotFound = NewError(NotFound, "not_found", "Запись не найдена.")
var ErrForbidden = NewError(Forbidden, "forbidden", "Для этого действия недостаточно прав.")
var ErrRevision = NewError(Conflict, "revision_conflict", "Версия или ревизия изменилась. Обновите карточку.")
var ErrLease = errors.New("аренда задачи перешла другому исполнителю")
var ErrQueueEmpty = errors.New("очередь пуста")
