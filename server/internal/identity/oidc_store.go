package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

type oidcQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

type oidcTicket struct {
	VerifiedIdentity
	FlowID    string
	SessionID *string
}

func saveTicket(ctx context.Context, db oidcQueryer, flowID, purpose string, user VerifiedIdentity, ttl time.Duration) (string, time.Time, error) {
	value := rand.Text()
	var expiry time.Time
	err := db.QueryRow(ctx, `
		INSERT INTO oidc_tickets
		(ticket_hash, flow_id, purpose, issuer, subject, email, email_verified, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, clock_timestamp() + $8::interval) RETURNING expires_at
	`,
		digest(value), flowID, purpose, user.Issuer, user.Subject, user.Email, user.EmailVerified, ttl).Scan(&expiry)
	return value, expiry, err
}

// Check the client proof and the allowed transition in the same statement as
// consumption. A failed transaction leaves no partial identity or session.
func (o *OIDC) consume(ctx context.Context, tx pgx.Tx, value, verifier string, purposes ...string) (oidcTicket, error) {
	var ticket oidcTicket
	if value == "" || !verifierPattern.MatchString(verifier) {
		return ticket, ErrOIDCProof
	}
	var expired bool
	err := tx.QueryRow(ctx, `
		UPDATE oidc_tickets t SET consumed_at = clock_timestamp()
		FROM oidc_flows f WHERE t.flow_id = f.id AND t.ticket_hash = $1 AND t.consumed_at IS NULL
		AND t.purpose = ANY($2) AND f.client_challenge = $3 AND t.issuer = $4 AND f.callback_uri = $5
		RETURNING t.flow_id::text, f.session_id::text, t.issuer, t.subject, t.email, t.email_verified,
		t.expires_at <= clock_timestamp()
	`, digest(value), purposes, oauth2.S256ChallengeFromVerifier(verifier), o.provider.Issuer(), o.callback).
		Scan(&ticket.FlowID, &ticket.SessionID, &ticket.Issuer, &ticket.Subject, &ticket.Email, &ticket.EmailVerified, &expired)
	if errors.Is(err, pgx.ErrNoRows) {
		return ticket, ErrOIDCProof
	}
	if expired {
		return ticket, ErrOIDCExpired
	}
	return ticket, err
}

// Both the session and its owner stay locked until the linking transaction
// commits. At start this query runs as a standalone statement.
func recentSession(ctx context.Context, db oidcQueryer, token string) (string, string, error) {
	var id, user string
	var recent bool
	err := db.QueryRow(ctx, `
		WITH locked AS MATERIALIZED (
			SELECT s.id, s.user_id, s.created_at, s.expires_at
			FROM sessions s JOIN users u ON s.user_id = u.id
			WHERE s.token_hash = $1 AND s.revoked_at IS NULL
			  AND u.disabled_at IS NULL AND u.confirmed_at IS NOT NULL
			FOR UPDATE OF u, s
		)
		SELECT id::text, user_id::text, created_at > clock_timestamp() - $2::interval
		FROM locked WHERE expires_at > clock_timestamp()
	`, digest(token), recentLogin).Scan(&id, &user, &recent)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrInvalidSession
	}
	if err != nil {
		return "", "", err
	}
	if !recent {
		return "", "", ErrOIDCRecent
	}
	return id, user, nil
}

// Cleanup removes bounded batches. A callback just before expiry still
// needs time for the Google request and both client handoffs. Retain the
// parent for ten minutes after consumption, even between ticket writes.
func (o *OIDC) Cleanup(ctx context.Context) error {
	_, err := o.pool.Exec(ctx, `
		DELETE FROM oidc_flows WHERE id IN (
			SELECT id FROM oidc_flows
			WHERE expires_at < now()
			  AND (consumed_at IS NULL OR consumed_at < now() - $1::interval)
			ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED
		)
	`, flowLifetime)
	return err
}
