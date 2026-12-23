package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/httprate"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/identity"
)

type accountAccess struct {
	pool     *pgxpool.Pool
	rate     *httprate.RateLimiter
	rateKeys accountRateKeys
	enqueue  identity.EnqueueConfirmation
}

// WithAccounts enables local accounts and sessions before constructing the handler.
func (s *Server) WithAccounts(pool *pgxpool.Pool, enqueue identity.EnqueueConfirmation) *Server {
	s.accounts = &accountAccess{pool: pool, rate: s.newAccountRateLimiter(), rateKeys: accountRateKeys{keys: make(map[string]struct{}), max: maxAccountRateKeys}, enqueue: enqueue}
	return s
}

func passwordCapacity() PasswordCapacityApplicationProblemPlusJSONResponse {
	return PasswordCapacityApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusServiceUnavailable), Status: http.StatusServiceUnavailable}
}

func notImplemented() Problem {
	return Problem{Title: "Not Implemented", Status: http.StatusNotImplemented}
}

func invalidField(field, code string) ValidationFailedApplicationProblemPlusJSONResponse {
	return ValidationFailedApplicationProblemPlusJSONResponse{
		Title:  "Unprocessable Content",
		Status: http.StatusUnprocessableEntity,
		Errors: []FieldError{{Field: field, Code: code}},
	}
}

func unauthorized() UnauthorizedApplicationProblemPlusJSONResponse {
	challenge := "Bearer"
	return UnauthorizedApplicationProblemPlusJSONResponse{
		Body:    Problem{Title: "Unauthorized", Status: http.StatusUnauthorized},
		Headers: UnauthorizedResponseHeaders{WWWAuthenticate: &challenge},
	}
}

func (s *Server) RegisterAccount(ctx context.Context, req RegisterAccountRequestObject) (RegisterAccountResponseObject, error) {
	if s.accounts == nil {
		return RegisterAccountdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	err := identity.RegisterAccount(ctx, s.accounts.pool, req.Body.Email, req.Body.Password, time.Now().UTC(), s.accounts.enqueue)
	if errors.Is(err, identity.ErrPasswordCapacity) {
		return RegisterAccount503ApplicationProblemPlusJSONResponse{passwordCapacity()}, nil
	}
	switch {
	case errors.Is(err, identity.ErrInvalidEmail):
		return RegisterAccount422ApplicationProblemPlusJSONResponse{invalidField("email", "invalid_email")}, nil
	case errors.Is(err, identity.ErrInvalidPassword):
		return RegisterAccount422ApplicationProblemPlusJSONResponse{invalidField("password", "invalid_password")}, nil
	case err != nil:
		return nil, errors.New("register account failed")
	default:
		return RegisterAccount202Response{}, nil
	}
}

func (s *Server) ConfirmAccount(ctx context.Context, req ConfirmAccountRequestObject) (ConfirmAccountResponseObject, error) {
	if s.accounts == nil {
		return ConfirmAccountdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	err := identity.ConfirmAccount(ctx, s.accounts.pool, req.Body.Email, req.Body.Code, req.Body.Password, time.Now)
	if errors.Is(err, identity.ErrPasswordCapacity) {
		return ConfirmAccount503ApplicationProblemPlusJSONResponse{passwordCapacity()}, nil
	}
	if errors.Is(err, identity.ErrInvalidConfirmation) {
		return ConfirmAccount422ApplicationProblemPlusJSONResponse{invalidField("code", "invalid_confirmation")}, nil
	}
	if err != nil {
		return nil, errors.New("confirm account failed")
	}
	return ConfirmAccount204Response{}, nil
}

func (s *Server) GetAccount(ctx context.Context, _ GetAccountRequestObject) (GetAccountResponseObject, error) {
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return GetAccount401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	account, err := identity.GetAccount(ctx, s.accounts.pool, session.userID)
	if errors.Is(err, identity.ErrInvalidSession) {
		return GetAccount401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if err != nil {
		return nil, errors.New("read account failed")
	}
	id, err := uuid.Parse(account.ID)
	if err != nil {
		return nil, errors.New("invalid account identifier from database")
	}
	return GetAccount200JSONResponse{Id: id, Email: account.Email}, nil
}

func (s *Server) CreateSession(ctx context.Context, req CreateSessionRequestObject) (CreateSessionResponseObject, error) {
	if s.accounts == nil {
		return CreateSessiondefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, err := identity.CreateSession(ctx, s.accounts.pool, req.Body.Email, req.Body.Password, time.Now().UTC())
	if errors.Is(err, identity.ErrPasswordCapacity) {
		return CreateSession503ApplicationProblemPlusJSONResponse{passwordCapacity()}, nil
	}
	if errors.Is(err, identity.ErrInvalidCredentials) {
		return CreateSession401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if err != nil {
		return nil, errors.New("create session failed")
	}
	body, err := sessionResponse(session)
	return CreateSession201JSONResponse(body), err
}

func sessionResponse(session identity.AuthenticatedSession) (Session, error) {
	id, err := uuid.Parse(session.Account.ID)
	if err != nil {
		return Session{}, errors.New("invalid account identifier from database")
	}
	return Session{Account: Account{Id: id, Email: session.Account.Email}, Token: session.Token, ExpiresAt: session.ExpiresAt}, nil
}

func (s *Server) DeleteSession(ctx context.Context, _ DeleteSessionRequestObject) (DeleteSessionResponseObject, error) {
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return DeleteSession401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	err := identity.RevokeSession(ctx, s.accounts.pool, session.token, time.Now().UTC())
	if errors.Is(err, identity.ErrInvalidSession) {
		return DeleteSession401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if err != nil {
		return nil, errors.New("revoke session failed")
	}
	return DeleteSession204Response{}, nil
}
