package audit

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

type recorder struct {
	sql  string
	args []any
}

func (r *recorder) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.sql, r.args = sql, args
	return pgconn.CommandTag{}, nil
}

func TestRecordRefusesBadEntries(t *testing.T) {
	cases := []struct {
		name string
		e    Entry
		want error
	}{
		{"no dot", Entry{Action: "created", EntityType: "role"}, ErrInvalid},
		{"upper case", Entry{Action: "Role.created", EntityType: "role"}, ErrInvalid},
		{"bad entity", Entry{Action: "role.created", EntityType: "Role"}, ErrInvalid},
		{"sensitive key", Entry{Action: "vendor.updated", EntityType: "vendor", Data: map[string]any{"tax_id": "x"}}, ErrSensitiveKey},
		{"nested sensitive key", Entry{Action: "vendor.updated", EntityType: "vendor",
			Data: map[string]any{"after": map[string]any{"Contact_Email": "x"}}}, ErrSensitiveKey},
		{"sensitive key in list", Entry{Action: "vendor.updated", EntityType: "vendor",
			Data: map[string]any{"rows": []any{map[string]any{"phone": 1}}}}, ErrSensitiveKey},
		{"cost", Entry{Action: "asset.updated", EntityType: "asset", Data: map[string]any{"acquisition_cost": 1}}, ErrSensitiveKey},
	}
	for _, c := range cases {
		r := &recorder{}
		if err := Record(context.Background(), r, c.e); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if r.sql != "" {
			t.Errorf("%s: wrote a row anyway", c.name)
		}
	}
}

func TestRecordWritesNamesAndIDs(t *testing.T) {
	r := &recorder{}
	actor, ent := uuid.New(), uuid.New()
	err := Record(context.Background(), r, Entry{
		Actor: actor, Action: "vendor.updated", EntityType: "vendor", EntityID: ent,
		Data: map[string]any{"fields": []string{"name", "tax_id_changed_marker_not_a_key"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := r.args[0].(*uuid.UUID); !ok || *got != actor {
		t.Errorf("actor arg = %v", r.args[0])
	}
	if got, ok := r.args[3].(*uuid.UUID); !ok || *got != ent {
		t.Errorf("entity arg = %v", r.args[3])
	}
}

func TestPlatformActorAndNoEntityAreNull(t *testing.T) {
	r := &recorder{}
	if err := Record(context.Background(), r, Entry{Action: "role_assignment.created", EntityType: "role_assignment"}); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.args[0].(*uuid.UUID); !ok || got != nil {
		t.Errorf("actor arg = %v, want NULL", r.args[0])
	}
	if got, ok := r.args[3].(*uuid.UUID); !ok || got != nil {
		t.Errorf("entity arg = %v, want NULL", r.args[3])
	}
}
