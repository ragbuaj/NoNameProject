// Package audit writes the append-only audit log (issue #13,
// docs/riwayat-audit.md, table audit_log in migration 00011).
//
// Contract for every module:
//
//   - Call Record inside the transaction of the change (the tx InTx hands
//     you), after the change succeeded and before returning. If Record
//     fails, return its error: the whole transaction rolls back, so a change
//     never exists without its audit row, and a rolled-back change leaves none.
//   - The actor is the signed-in user. Use uuid.Nil only for the platform
//     itself (bootstrap), never for a request.
//   - Data holds ids, codes, and the NAMES of changed fields. Never put
//     personal or sensitive values in it (vendor contact, tax id, e-mail,
//     phone, acquisition cost, secrets); Record refuses such keys.
//   - Per-asset history for people to read goes to asset_events instead
//     (internal/db/assets); the audit log is for accountability.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrInvalid: the entry is malformed (bad action or entity type).
	ErrInvalid = errors.New("audit: invalid entry")
	// ErrSensitiveKey: the data names a field that may hold personal or
	// sensitive values. Record the field's name or an id instead.
	ErrSensitiveKey = errors.New("audit: data has a sensitive key")
)

// Execer is the part of a transaction Record needs. db.Tx and pgx.Tx satisfy it.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Entry is one audit row.
type Entry struct {
	// Actor is the user who made the change; uuid.Nil means the platform.
	Actor uuid.UUID
	// Action is "noun.verb" in lower case, e.g. "role.created".
	Action string
	// EntityType is the kind of record, e.g. "role", "asset".
	EntityType string
	// EntityID is the record; uuid.Nil when the action has none.
	EntityID uuid.UUID
	// Data is a small object: ids, codes, names of changed fields.
	Data map[string]any
}

var (
	actionRe = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
	entityRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// sensitiveParts: a key containing any of these (lower case) is refused.
var sensitiveParts = []string{
	"password", "secret", "token", "npwp", "tax", "email", "phone", "contact", "cost", "nik", "address",
}

// Record appends the entry in tx. Errors: ErrInvalid, ErrSensitiveKey, or the
// database error (e.g. no tenant in tx).
func Record(ctx context.Context, tx Execer, e Entry) error {
	if len(e.Action) > 100 || !actionRe.MatchString(e.Action) {
		return fmt.Errorf("%w: action %q", ErrInvalid, e.Action)
	}
	if len(e.EntityType) > 60 || !entityRe.MatchString(e.EntityType) {
		return fmt.Errorf("%w: entity type %q", ErrInvalid, e.EntityType)
	}
	if key, bad := sensitiveKey(e.Data); bad {
		return fmt.Errorf("%w: %q", ErrSensitiveKey, key)
	}
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("%w: data: %w", ErrInvalid, err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO public.audit_log (actor_user_id, action, entity_type, entity_id, data) VALUES ($1, $2, $3, $4, $5)`,
		nullID(e.Actor), e.Action, e.EntityType, nullID(e.EntityID), raw)
	if err != nil {
		return fmt.Errorf("audit: write %s: %w", e.Action, err)
	}
	return nil
}

func nullID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// sensitiveKey looks at every key, at any depth.
func sensitiveKey(v any) (string, bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			lower := strings.ToLower(k)
			for _, part := range sensitiveParts {
				if strings.Contains(lower, part) {
					return k, true
				}
			}
			if key, bad := sensitiveKey(child); bad {
				return key, true
			}
		}
	case []any:
		for _, child := range x {
			if key, bad := sensitiveKey(child); bad {
				return key, true
			}
		}
	case []map[string]any:
		for _, child := range x {
			if key, bad := sensitiveKey(child); bad {
				return key, true
			}
		}
	}
	return "", false
}
