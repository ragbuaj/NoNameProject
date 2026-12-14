package stock

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func strPtr(s string) *string { return &s }

func TestCreateUoMInputValidate(t *testing.T) {
	t.Parallel()

	t.Run("valid and normalized", func(t *testing.T) {
		in := CreateUoMInput{Code: "  drum_200l ", Name: "  Drum 200 Liter  "}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if in.Code != "DRUM_200L" {
			t.Fatalf("code = %q, want DRUM_200L", in.Code)
		}
		if in.Name != "Drum 200 Liter" {
			t.Fatalf("name = %q, want Drum 200 Liter", in.Name)
		}
	})

	t.Run("invalid code and empty name", func(t *testing.T) {
		in := CreateUoMInput{Code: "123-BAD", Name: "   "}
		err := in.Validate()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *ValidationError, got %T", err)
		}
		if ve.Fields["code"] != "invalid_format" {
			t.Fatalf("code error = %q, want invalid_format", ve.Fields["code"])
		}
		if ve.Fields["name"] != "required" {
			t.Fatalf("name error = %q, want required", ve.Fields["name"])
		}
	})
}

func TestCreateItemInputValidate(t *testing.T) {
	t.Parallel()
	uomID := uuid.New()

	t.Run("valid with defaults", func(t *testing.T) {
		in := CreateItemInput{
			SKU:             "  SP-FILT-001 ",
			Name:            "  Oil Filter 10 Micron ",
			BaseUoMID:       uomID,
			Category:        "  Hydraulic ",
			DefaultUnitCost: strPtr(" 125000.50 "),
			Notes:           "  OEM replacement ",
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if in.SKU != "SP-FILT-001" || in.Name != "Oil Filter 10 Micron" || in.MinStock != "0" {
			t.Fatalf("unexpected normalized values: %+v", in)
		}
		if in.DefaultUnitCost == nil || *in.DefaultUnitCost != "125000.50" {
			t.Fatalf("default_unit_cost = %v, want 125000.50", in.DefaultUnitCost)
		}
	})

	t.Run("invalid min_stock precision and negative cost", func(t *testing.T) {
		in := CreateItemInput{
			SKU:             "SP-002",
			Name:            "Belt",
			BaseUoMID:       uomID,
			MinStock:        "1.2345",
			DefaultUnitCost: strPtr("-50.00"),
		}
		err := in.Validate()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *ValidationError, got %T", err)
		}
		if ve.Fields["min_stock"] != "invalid_format" {
			t.Fatalf("min_stock = %q, want invalid_format", ve.Fields["min_stock"])
		}
		if ve.Fields["default_unit_cost"] != "invalid_format" {
			t.Fatalf("default_unit_cost = %q, want invalid_format", ve.Fields["default_unit_cost"])
		}
	})

	t.Run("missing required fields", func(t *testing.T) {
		in := CreateItemInput{}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *ValidationError, got %v", err)
		}
		for _, field := range []string{"sku", "name", "base_uom_id"} {
			if ve.Fields[field] != "required" {
				t.Fatalf("field %s = %q, want required", field, ve.Fields[field])
			}
		}
	})
}

func TestUpdateItemInputValidate(t *testing.T) {
	t.Parallel()
	uomID := uuid.New()

	t.Run("rejects version < 1", func(t *testing.T) {
		in := UpdateItemInput{
			Version:   0,
			SKU:       "SP-001",
			Name:      "Bearing",
			BaseUoMID: uomID,
			MinStock:  "2.500",
			IsActive:  true,
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["version"] != "invalid" {
			t.Fatalf("expected version=invalid, got %v", err)
		}
	})

	t.Run("valid update", func(t *testing.T) {
		in := UpdateItemInput{
			Version:         2,
			SKU:             "SP-001",
			Name:            "Bearing 6205",
			BaseUoMID:       uomID,
			MinStock:        "10.125",
			DefaultUnitCost: strPtr("45000"),
			IsActive:        false,
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestRecordTransactionInputValidate(t *testing.T) {
	t.Parallel()
	itemID := uuid.New()
	wh1 := uuid.New()
	wh2 := uuid.New()

	tests := []struct {
		name       string
		in         RecordTransactionInput
		wantFields map[string]string
	}{
		{
			name: "valid MASUK",
			in: RecordTransactionInput{
				TxType:              TxIn,
				StockItemID:         itemID,
				WarehouseLocationID: wh1,
				Qty:                 "12.500",
				UnitCost:            strPtr("15000.25"),
				ReferenceNo:         "PO-2026-001",
			},
		},
		{
			name: "MASUK rejects zero qty",
			in: RecordTransactionInput{
				TxType:              TxIn,
				StockItemID:         itemID,
				WarehouseLocationID: wh1,
				Qty:                 "0.000",
			},
			wantFields: map[string]string{"qty": "must_be_positive"},
		},
		{
			name: "KELUAR rejects negative qty",
			in: RecordTransactionInput{
				TxType:              TxOut,
				StockItemID:         itemID,
				WarehouseLocationID: wh1,
				Qty:                 "-5",
			},
			wantFields: map[string]string{"qty": "invalid_format"},
		},
		{
			name: "KELUAR rejects destination warehouse",
			in: RecordTransactionInput{
				TxType:                         TxOut,
				StockItemID:                    itemID,
				WarehouseLocationID:            wh1,
				DestinationWarehouseLocationID: &wh2,
				Qty:                            "2",
			},
			wantFields: map[string]string{"destination_warehouse_location_id": "not_allowed"},
		},
		{
			name: "TRANSFER requires destination warehouse",
			in: RecordTransactionInput{
				TxType:              TxTransfer,
				StockItemID:         itemID,
				WarehouseLocationID: wh1,
				Qty:                 "3",
			},
			wantFields: map[string]string{"destination_warehouse_location_id": "required"},
		},
		{
			name: "TRANSFER rejects same source and destination",
			in: RecordTransactionInput{
				TxType:                         TxTransfer,
				StockItemID:                    itemID,
				WarehouseLocationID:            wh1,
				DestinationWarehouseLocationID: &wh1,
				Qty:                            "3",
			},
			wantFields: map[string]string{"destination_warehouse_location_id": "same_warehouse"},
		},
		{
			name: "valid TRANSFER",
			in: RecordTransactionInput{
				TxType:                         TxTransfer,
				StockItemID:                    itemID,
				WarehouseLocationID:            wh1,
				DestinationWarehouseLocationID: &wh2,
				Qty:                            "3.25",
			},
		},
		{
			name: "PENYESUAIAN accepts negative qty with notes",
			in: RecordTransactionInput{
				TxType:              TxAdjust,
				StockItemID:         itemID,
				WarehouseLocationID: wh1,
				Qty:                 "-2.500",
				Notes:               "Cycle count variance",
			},
		},
		{
			name: "PENYESUAIAN requires notes and non-zero qty",
			in: RecordTransactionInput{
				TxType:              TxAdjust,
				StockItemID:         itemID,
				WarehouseLocationID: wh1,
				Qty:                 "-0.000",
				Notes:               "   ",
			},
			wantFields: map[string]string{
				"qty":   "must_be_nonzero",
				"notes": "required",
			},
		},
		{
			name: "qty rejects more than 3 decimal places",
			in: RecordTransactionInput{
				TxType:              TxIn,
				StockItemID:         itemID,
				WarehouseLocationID: wh1,
				Qty:                 "1.1234",
			},
			wantFields: map[string]string{"qty": "invalid_format"},
		},
		{
			name: "reference_no too long",
			in: RecordTransactionInput{
				TxType:              TxIn,
				StockItemID:         itemID,
				WarehouseLocationID: wh1,
				Qty:                 "1",
				ReferenceNo:         strings.Repeat("A", 101),
			},
			wantFields: map[string]string{"reference_no": "too_long"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.in
			err := in.Validate()
			if len(tc.wantFields) == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("expected *ValidationError, got %v", err)
			}
			for field, wantCode := range tc.wantFields {
				if ve.Fields[field] != wantCode {
					t.Errorf("field %s = %q, want %q (all: %v)", field, ve.Fields[field], wantCode, ve.Fields)
				}
			}
		})
	}
}
