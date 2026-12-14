package approvals

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func strPtr(s string) *string                 { return &s }
func i32Ptr(v int32) *int32                   { return &v }
func uuidPtr(id uuid.UUID) *uuid.UUID         { return &id }
func siteModePtr(m SiteMode) *SiteMode        { return &m }
func priorityPtr(p Priority) *Priority        { return &p }
func docTypePtr(d DocumentType) *DocumentType { return &d }

func validRuleInput() RuleInput {
	roleID := uuid.New()
	siteID := uuid.New()
	userID := uuid.New()
	return RuleInput{
		Name:          "High Cost WO",
		DocumentType:  DocWorkOrder,
		MinCost:       strPtr("1000000.00"),
		MaxCost:       strPtr("50000000.00"),
		PriorityOrder: 10,
		IsActive:      true,
		Steps: []RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(roleID),
				SiteMode:       siteModePtr(SiteModeDocument),
				ReminderHours:  i32Ptr(12),
				TimeoutHours:   i32Ptr(24),
				EscalationType: EscalateNextStep,
			},
			{
				StepNo:         2,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(roleID),
				SiteMode:       siteModePtr(SiteModeParent),
				ParentLevels:   i32Ptr(1),
				EscalationType: EscalateTenantAdmin,
			},
			{
				StepNo:           3,
				ApproverType:     ApproverRole,
				RoleID:           uuidPtr(roleID),
				SiteMode:         siteModePtr(SiteModeSpecific),
				SpecificSiteID:   uuidPtr(siteID),
				EscalationType:   EscalateUser,
				EscalationUserID: uuidPtr(userID),
			},
			{
				StepNo:           4,
				ApproverType:     ApproverUser,
				UserID:           uuidPtr(userID),
				EscalationType:   EscalateRole,
				EscalationRoleID: uuidPtr(roleID),
			},
		},
	}
}

func TestRuleInputValidate(t *testing.T) {
	t.Run("valid multi-step rule", func(t *testing.T) {
		if err := validRuleInput().Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("invalid cost range", func(t *testing.T) {
		in := validRuleInput()
		in.MinCost = strPtr("5000.00")
		in.MaxCost = strPtr("1000.00")
		err := in.Validate()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})

	t.Run("negative cost rejected", func(t *testing.T) {
		in := validRuleInput()
		in.MinCost = strPtr("-1.00")
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})

	t.Run("non-contiguous steps rejected", func(t *testing.T) {
		in := validRuleInput()
		in.Steps[1].StepNo = 3
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})

	t.Run("reminder must be less than timeout", func(t *testing.T) {
		in := validRuleInput()
		in.Steps[0].ReminderHours = i32Ptr(24)
		in.Steps[0].TimeoutHours = i32Ptr(24)
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})

	t.Run("parent site requires parent_levels", func(t *testing.T) {
		in := validRuleInput()
		in.Steps[1].ParentLevels = nil
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})

	t.Run("destination site mode valid without parent_levels or specific_site_id", func(t *testing.T) {
		in := validRuleInput()
		in.DocumentType = DocTransfer
		in.Steps[0].SiteMode = siteModePtr(SiteModeDestination)
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		in.Steps[0].ParentLevels = i32Ptr(1)
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation when parent_levels set", err)
		}
		in.Steps[0].ParentLevels = nil
		in.Steps[0].SpecificSiteID = uuidPtr(uuid.New())
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation when specific_site_id set", err)
		}
	})

	t.Run("user approver forbids site_mode", func(t *testing.T) {
		in := validRuleInput()
		in.Steps[3].SiteMode = siteModePtr(SiteModeDocument)
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})

	t.Run("escalation role requires escalation_role_id", func(t *testing.T) {
		in := validRuleInput()
		in.Steps[3].EscalationRoleID = nil
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})

	for _, badMoney := range []string{"1e1000000", "1/2", "+100", "1.234", "12345678901234567"} {
		t.Run("rejects malformed money "+badMoney, func(t *testing.T) {
			in := validRuleInput()
			in.MinCost = strPtr(badMoney)
			if err := in.Validate(); !errors.Is(err, ErrValidation) {
				t.Fatalf("MinCost=%q err = %v, want ErrValidation", badMoney, err)
			}
		})
	}

	t.Run("rejects NUL byte and invalid UTF-8 in name", func(t *testing.T) {
		in := validRuleInput()
		in.Name = "High\x00Cost"
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("NUL name err = %v, want ErrValidation", err)
		}
		in.Name = "Bad\xffUTF8"
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("invalid UTF-8 name err = %v, want ErrValidation", err)
		}
	})
}

func TestSubmitInputValidate(t *testing.T) {
	valid := SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocTransfer,
			DocumentID:      uuid.New(),
			DocumentRef:     "TRF-001",
			CompanyID:       uuid.New(),
			SiteID:          uuid.New(),
			Cost:            strPtr("250000.50"),
			Priority:        priorityPtr(PriorityHigh),
			RequesterUserID: uuid.New(),
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bad := valid
	bad.Cost = strPtr("-10")
	if err := bad.Validate(); !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}

	for _, badMoney := range []string{"1e1000000", "1/2", "+100", "1.234", "12345678901234567"} {
		b := valid
		b.Cost = strPtr(badMoney)
		if err := b.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("Cost=%q err = %v, want ErrValidation", badMoney, err)
		}
	}

	badRef := valid
	badRef.DocumentRef = "TRF\x00001"
	if err := badRef.Validate(); !errors.Is(err, ErrValidation) {
		t.Fatalf("NUL document_ref err = %v, want ErrValidation", err)
	}
}

func TestMapPGErrorForeignKey(t *testing.T) {
	pgErr := &pgconn.PgError{
		Code:           "23503",
		ConstraintName: "approval_rules_site_fk",
	}
	err := mapPGError(pgErr, "create rule")
	var valErr *ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	if valErr.Fields["site_id"] != "not_found" {
		t.Fatalf("Fields = %v, want site_id=not_found", valErr.Fields)
	}
}

func TestNormalizeTypedNilEnqueuer(t *testing.T) {
	var typedNil *struct{ Enqueuer }
	var enq Enqueuer = typedNil
	if got := normalizeEnqueuer(enq); got != nil {
		t.Fatalf("normalizeEnqueuer(typedNil) = %#v, want nil", got)
	}
}

func TestMatchRule(t *testing.T) {
	siteA := uuid.New()
	siteB := uuid.New()
	catA := uuid.New()

	baseDoc := DocumentContext{
		DocumentType:    DocWorkOrder,
		DocumentID:      uuid.New(),
		CompanyID:       uuid.New(),
		SiteID:          siteA,
		CategoryID:      uuidPtr(catA),
		Cost:            strPtr("10000000.00"),
		Priority:        priorityPtr(PriorityHigh),
		RequesterUserID: uuid.New(),
	}

	cases := []struct {
		name string
		rule Rule
		doc  DocumentContext
		want bool
	}{
		{
			name: "matches wildcard rule",
			rule: Rule{DocumentType: DocWorkOrder, IsActive: true},
			doc:  baseDoc,
			want: true,
		},
		{
			name: "inactive rule never matches",
			rule: Rule{DocumentType: DocWorkOrder, IsActive: false},
			doc:  baseDoc,
			want: false,
		},
		{
			name: "document type mismatch",
			rule: Rule{DocumentType: DocDisposal, IsActive: true},
			doc:  baseDoc,
			want: false,
		},
		{
			name: "cost within inclusive bounds",
			rule: Rule{
				DocumentType: DocWorkOrder,
				IsActive:     true,
				MinCost:      strPtr("10000000.00"),
				MaxCost:      strPtr("10000000.00"),
			},
			doc:  baseDoc,
			want: true,
		},
		{
			name: "cost below min_cost",
			rule: Rule{
				DocumentType: DocWorkOrder,
				IsActive:     true,
				MinCost:      strPtr("10000000.01"),
			},
			doc:  baseDoc,
			want: false,
		},
		{
			name: "nil doc cost fails cost-bounded rule",
			rule: Rule{
				DocumentType: DocWorkOrder,
				IsActive:     true,
				MinCost:      strPtr("0"),
			},
			doc: DocumentContext{
				DocumentType: DocWorkOrder,
				SiteID:       siteA,
			},
			want: false,
		},
		{
			name: "site mismatch",
			rule: Rule{DocumentType: DocWorkOrder, IsActive: true, SiteID: uuidPtr(siteB)},
			doc:  baseDoc,
			want: false,
		},
		{
			name: "category and priority match",
			rule: Rule{
				DocumentType: DocWorkOrder,
				IsActive:     true,
				SiteID:       uuidPtr(siteA),
				CategoryID:   uuidPtr(catA),
				Priority:     priorityPtr(PriorityHigh),
			},
			doc:  baseDoc,
			want: true,
		},
		{
			name: "priority mismatch",
			rule: Rule{
				DocumentType: DocWorkOrder,
				IsActive:     true,
				Priority:     priorityPtr(PriorityCritical),
			},
			doc:  baseDoc,
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchRule(tc.rule, tc.doc); got != tc.want {
				t.Fatalf("MatchRule() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWorkerKinds(t *testing.T) {
	if got := (ReminderArgs{}).Kind(); got != "approval_reminder" {
		t.Fatalf("ReminderArgs.Kind() = %q, want approval_reminder", got)
	}
	if got := (TimeoutArgs{}).Kind(); got != "approval_timeout" {
		t.Fatalf("TimeoutArgs.Kind() = %q, want approval_timeout", got)
	}
}
