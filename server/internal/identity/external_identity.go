package identity

import (
	"context"
	"errors"
	"net/mail"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func verifiedAddress(id VerifiedIdentity) bool {
	address, err := mail.ParseAddress(id.Email)
	return id.EmailVerified && len(id.Email) <= 254 && err == nil && address.Address == id.Email
}

func externalAccount(ctx context.Context, tx pgx.Tx, id VerifiedIdentity) (*Account, error) {
	var account Account
	var active bool
	err := tx.QueryRow(ctx, `
		SELECT u.id::text, u.email, u.disabled_at IS NULL AND u.confirmed_at IS NOT NULL
		FROM external_identities i JOIN users u ON i.user_id = u.id
		WHERE i.provider = $1 AND i.subject = $2 FOR UPDATE OF u
	`, id.Issuer, id.Subject).Scan(&account.ID, &account.Email, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, ErrInvalidSession
	}
	return &account, nil
}

// An email match can block registration but can never authenticate a user.
func emailOwner(ctx context.Context, tx pgx.Tx, email string) (string, error) {
	var owner string
	err := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE lower(email) = lower($1)`, email).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return owner, err
}

func attachIdentity(ctx context.Context, tx pgx.Tx, user string, id VerifiedIdentity) error {
	_, err := tx.Exec(ctx, `INSERT INTO external_identities (user_id, provider, subject) VALUES ($1, $2, $3)`, user, id.Issuer, id.Subject)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "external_identities_provider_subject":
			return ErrIdentityLinked
		case "external_identities_user_provider":
			return ErrProviderLinked
		}
	}
	return err
}

func (o *OIDC) Register(ctx context.Context, proof, verifier string) (AuthenticatedSession, error) {
	var session AuthenticatedSession
	err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
		ticket, err := o.consume(ctx, tx, proof, verifier, "choice")
		if err != nil {
			return err
		}
		if ticket.SessionID != nil || !verifiedAddress(ticket.VerifiedIdentity) {
			return ErrOIDCProof
		}
		var account Account
		err = tx.QueryRow(ctx, `
			INSERT INTO users (email, confirmed_at) VALUES ($1, now())
			ON CONFLICT (lower(email)) DO NOTHING RETURNING id::text, email
		`, ticket.Email).Scan(&account.ID, &account.Email)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLinkRequired
		}
		if err != nil {
			return err
		}
		if err = attachIdentity(ctx, tx, account.ID, ticket.VerifiedIdentity); err != nil {
			return err
		}
		session, err = issueSession(ctx, tx, account, time.Now().UTC())
		return err
	})
	if err != nil {
		return AuthenticatedSession{}, err
	}
	return session, nil
}

func (o *OIDC) Link(ctx context.Context, token, proof, verifier string) error {
	return pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
		session, user, err := recentSession(ctx, tx, token)
		if err != nil {
			return err
		}
		ticket, err := o.consume(ctx, tx, proof, verifier, "choice", "link")
		if err != nil {
			return err
		}
		if ticket.SessionID != nil && *ticket.SessionID != session {
			return ErrOIDCProof
		}
		if !verifiedAddress(ticket.VerifiedIdentity) {
			return ErrOIDCEmail
		}
		var owner string
		err = tx.QueryRow(ctx, `
			SELECT user_id::text FROM external_identities
			WHERE provider = $1 AND subject = $2
		`, ticket.Issuer, ticket.Subject).Scan(&owner)
		if err == nil {
			if owner == user {
				return nil
			}
			return ErrIdentityLinked
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		owner, err = emailOwner(ctx, tx, ticket.Email)
		if err != nil {
			return err
		}
		if owner != "" && owner != user {
			return ErrIdentityLinked
		}
		return attachIdentity(ctx, tx, user, ticket.VerifiedIdentity)
	})
}
