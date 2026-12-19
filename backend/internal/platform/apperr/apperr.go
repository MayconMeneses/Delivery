// Package apperr define os erros de domínio e traduz erros do PostgreSQL.
package apperr

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrNotFound            = errors.New("não encontrado")
	ErrConflict            = errors.New("conflito de estado ou versão")
	ErrInvalid             = errors.New("dados inválidos")
	ErrForbidden           = errors.New("acesso negado")
	ErrIdempotencyMismatch = errors.New("chave de idempotência reutilizada com outro conteúdo")
	// ErrUnauthenticated: sessão ausente, expirada, revogada ou credencial inválida.
	ErrUnauthenticated = errors.New("não autenticado")
	// ErrRateLimited: excesso de tentativas; use RateLimitError para obter o tempo de espera.
	ErrRateLimited = errors.New("muitas tentativas")
	// ErrSubscriptionBlocked: assinatura vencida além da carência (D-08); só pedido novo é barrado.
	ErrSubscriptionBlocked = errors.New("assinatura vencida")
)

// RateLimitError informa quanto tempo falta para nova tentativa.
type RateLimitError struct{ RetryAfterSeconds int }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("%v: tente novamente em %d s", ErrRateLimited, e.RetryAfterSeconds)
}
func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

// New cria um erro de domínio com detalhe legível.
func New(kind error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", kind, fmt.Sprintf(format, args...))
}

// FromDB traduz erros do banco para erros de domínio, preservando a causa.
func FromDB(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505": // unique_violation
			return fmt.Errorf("%w: %s", ErrConflict, pg.ConstraintName)
		case "23503": // foreign_key_violation: inclui referência a registro de outro tenant
			return fmt.Errorf("%w: referência inexistente (%s)", ErrNotFound, pg.ConstraintName)
		case "23514", "23502", "22P02", "22003": // check, not null, uuid inválido, overflow
			return fmt.Errorf("%w: %s", ErrInvalid, pg.Message)
		case "40P01", "40001": // deadlock ou falha de serialização: proteção extra; a ordem de travas deve evitá-los
			return fmt.Errorf("%w: operação concorrente, tente novamente (%s)", ErrConflict, pg.Code)
		case "DL402": // gatilho de assinatura (migração 00016)
			return fmt.Errorf("%w: %s", ErrSubscriptionBlocked, pg.Message)
		case "42501": // RLS WITH CHECK ou falta de privilégio
			return fmt.Errorf("%w: %s", ErrForbidden, pg.Message)
		}
	}
	return err
}

// IsNotFound informa se o erro é de registro inexistente (ou invisível pelo RLS).
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
