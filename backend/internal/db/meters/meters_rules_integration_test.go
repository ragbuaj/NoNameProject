//go:build integration

package meters_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/meters"
)

func TestAccumulationContract(t *testing.T) {
	w := newWorld(t, tenantA)
	s := meters.NewStore(appDB)
	ctx := w.as(authz.AssetManage, authz.AssetRead)
	m := newMeter(t, w, "Jam operasi", "jam", "")

	t0 := time.Now().Add(-10 * time.Hour).Truncate(time.Second)
	at := func(h int) *time.Time { v := t0.Add(time.Duration(h) * time.Hour); return &v }
	steps := []struct {
		reset  bool
		value  string
		readAt *time.Time
	}{
		{false, "100", at(0)}, {false, "150", at(1)}, {false, "200", at(2)}, {true, "10", at(3)}, {false, "40", at(4)},
	}
	for _, st := range steps {
		var err error
		if st.reset {
			_, err = s.Reset(ctx, w.actor, w.asset.ID, m.ID, meters.ResetInput{Value: st.value, Reason: "meter diganti", ReadAt: st.readAt})
		} else {
			_, err = s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: st.value, ReadAt: st.readAt})
		}
		if err != nil {
			t.Fatalf("%+v: %v", st, err)
		}
	}
	// 100 (baseline) -> 150 (+50) -> 200 (+50) -> reset to 10 (+0) -> 40 (+30).
	seq := func(n int32) meters.Since { return meters.Since{Seq: &n} }
	for name, tc := range map[string]struct {
		since  meters.Since
		total  string
		from   int32
		resets int
	}{
		"from the start":          {seq(0), "130.00", 0, 1},
		"after the baseline":      {seq(1), "130.00", 1, 1},
		"after 150":               {seq(2), "80.00", 2, 1},
		"after 200":               {seq(3), "30.00", 3, 1},
		"after the reset reading": {seq(4), "30.00", 4, 0},
		"nothing newer":           {seq(5), "0.00", 5, 0},
		"by time, before all":     {meters.Since{At: at(-5)}, "130.00", 0, 1},
		"by time, at 150":         {meters.Since{At: at(1)}, "80.00", 2, 1},
		"by time, at the reset":   {meters.Since{At: at(3)}, "30.00", 4, 0},
		"by time, after all":      {meters.Since{At: at(9)}, "0.00", 5, 0},
	} {
		t.Run(name, func(t *testing.T) {
			acc, err := s.Accumulated(ctx, readScope(ctx), w.asset.ID, m.ID, tc.since)
			if err != nil {
				t.Fatal(err)
			}
			if acc.Total != tc.total || acc.FromSeq != tc.from || acc.Resets != tc.resets || acc.ToSeq != 5 {
				t.Errorf("got %+v, want total %s from %d resets %d to 5", acc, tc.total, tc.from, tc.resets)
			}
		})
	}
	if _, err := s.Accumulated(ctx, readScope(ctx), w.asset.ID, m.ID, seq(6)); !errors.Is(err, meters.ErrNotFound) {
		t.Errorf("an anchor past the log = %v, want ErrNotFound", err)
	}
	if _, err := s.Accumulated(ctx, readScope(ctx), w.asset.ID, m.ID, meters.Since{}); fieldCode(err, "since") != "invalid" {
		t.Errorf("no anchor = %v", err)
	}
	if last, err := s.Latest(ctx, readScope(ctx), w.asset.ID, m.ID); err != nil || last.Value != "40.00" || last.Seq != 5 {
		t.Errorf("latest = %+v, %v", last, err)
	}

	// The same functions work inside a transaction for code with no user.
	err := appDB.InTx(ctxOf(w.id), func(ctx context.Context, tx db.Tx) error {
		acc, err := meters.AccumulatedSince(ctx, tx, m.ID, seq(2))
		if err != nil || acc.Total != "80.00" {
			t.Errorf("in tx: %+v, %v", acc, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	empty := newMeter(t, w, "Kosong", "km", "")
	if _, err := s.Latest(ctx, readScope(ctx), w.asset.ID, empty.ID); !errors.Is(err, meters.ErrNoReadings) {
		t.Errorf("latest of an empty meter = %v, want ErrNoReadings", err)
	}
}

// Many writers at once on one meter: whatever order they get in, the log
// stays a straight chain, each one is either stored or refused as backwards,
// and nobody sees a collision error.
func TestConcurrentReadingsKeepTheLogStraight(t *testing.T) {
	w := newWorld(t, tenantA)
	s := meters.NewStore(appDB)
	for round := range 3 {
		m := newMeter(t, w, fmt.Sprintf("Meter %d", round), "jam", "0")
		const writers = 24
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, writers)
		for i := range writers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				// Distinct values: only some orders of arrival accept them all.
				_, errs[i] = s.Record(w.as(authz.AssetManage), w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: fmt.Sprintf("%d.00", i+1)})
			}()
		}
		close(start)
		wg.Wait()

		stored, refused := 0, 0
		for i, err := range errs {
			switch {
			case err == nil:
				stored++
			case fieldCode(err, "value") == "backwards":
				refused++
			default:
				t.Errorf("writer %d: unexpected error %v", i, err)
			}
		}
		rows := assertSound(t, w, m.ID)
		if len(rows) != stored+1 || stored+refused != writers || stored < 1 {
			t.Errorf("round %d: %d rows, %d stored, %d refused of %d writers", round, len(rows), stored, refused, writers)
		}
		t.Logf("round %d: %d stored, %d refused as backwards", round, stored, refused)
	}

	// Equal values are not "backwards": every writer gets in.
	m := newMeter(t, w, "Sama", "km", "5")
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failures []error
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Record(w.as(authz.AssetManage), w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: "5"}); err != nil {
				mu.Lock()
				failures = append(failures, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(failures) > 0 {
		t.Errorf("equal readings failed: %v", failures)
	}
	if rows := assertSound(t, w, m.ID); len(rows) != 17 {
		t.Errorf("rows = %d, want 17", len(rows))
	}

	// A reset racing readings: whatever the order, the log is a legal chain.
	m = newMeter(t, w, "Reset race", "jam", "100")
	var wg2 sync.WaitGroup
	start := make(chan struct{})
	for i := range 8 {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			<-start
			ctx := w.as(authz.AssetManage)
			if i%4 == 0 {
				_, _ = s.Reset(ctx, w.actor, w.asset.ID, m.ID, meters.ResetInput{Value: "1", Reason: "meter diganti"})
				return
			}
			_, _ = s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: fmt.Sprintf("%d", 100+i)})
		}()
	}
	close(start)
	wg2.Wait()
	assertSound(t, w, m.ID)
}

// The store's lock is not what keeps the log straight: the table itself does.
// Two writers that both built their row on the same last reading cannot both
// commit, and the second one waits for the first before it is refused.
func TestDatabaseRefusesBranchesAndBadRows(t *testing.T) {
	w := newWorld(t, tenantA)
	m := newMeter(t, w, "Jam operasi", "jam", "10")
	var prevAt time.Time
	if err := asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT read_at FROM public.meter_readings WHERE meter_id = $1 AND seq = 1`, m.ID).Scan(&prevAt)
	}); err != nil {
		t.Fatal(err)
	}
	readAt := prevAt.Add(time.Minute)

	const insertSQL = `
		INSERT INTO public.meter_readings (meter_id, seq, kind, value, delta, read_at, reason, prev_seq, prev_value, prev_read_at, recorded_by)
		VALUES ($1, $2, $3, $4::numeric, $5::numeric, $6, $7, $8, $9::numeric, $10, $11)`
	raw := func(ctx context.Context, tx db.Tx, seq int, kind, value, delta string, reason *string, prevSeq int, prevValue string) error {
		_, err := tx.Exec(ctx, insertSQL, m.ID, seq, kind, value, delta, readAt, reason, prevSeq, prevValue, prevAt, w.actor)
		return err
	}
	inTx := func(fn func(ctx context.Context, tx db.Tx) error) error { return appDB.InTx(ctxOf(w.id), fn) }
	reason := "meter diganti"

	t.Run("a branch waits and then loses", func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		first := make(chan error, 1)
		go func() {
			first <- inTx(func(ctx context.Context, tx db.Tx) error {
				if err := raw(ctx, tx, 2, "READING", "20", "10", nil, 1, "10.00"); err != nil {
					return err
				}
				close(started)
				<-release
				return nil
			})
		}()
		<-started
		second := make(chan error, 1)
		go func() {
			second <- inTx(func(ctx context.Context, tx db.Tx) error {
				return raw(ctx, tx, 2, "READING", "30", "20", nil, 1, "10.00")
			})
		}()
		select {
		case err := <-second:
			t.Fatalf("the second writer did not wait for the first: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		close(release)
		if err := <-first; err != nil {
			t.Fatalf("first writer: %v", err)
		}
		if err := <-second; pgCode(err) != "23505" {
			t.Fatalf("second writer = %v, want unique violation 23505", err)
		}
		if rows := assertSound(t, w, m.ID); len(rows) != 2 || rows[1].Value != "20.00" {
			t.Errorf("rows = %+v", rows)
		}
	})

	t.Run("bad rows", func(t *testing.T) {
		// seq 3 on top of seq 2 (value 20.00, dated readAt); each case breaks
		// one rule. The raw helper puts prevAt (the first reading's time) in
		// prev_read_at, so the cases that need a true link use readAt below.
		link := func(ctx context.Context, tx db.Tx, seq int, kind, value, delta string, reason *string, prevValue string, at time.Time) error {
			_, err := tx.Exec(ctx, insertSQL, m.ID, seq, kind, value, delta, at, reason, seq-1, prevValue, readAt, w.actor)
			return err
		}
		cases := map[string]struct {
			code string
			do   func(ctx context.Context, tx db.Tx) error
		}{
			"lower reading, no reset": {"23514", func(ctx context.Context, tx db.Tx) error {
				return link(ctx, tx, 3, "READING", "5", "0", nil, "20.00", readAt)
			}},
			"reset without reason": {"23514", func(ctx context.Context, tx db.Tx) error {
				return link(ctx, tx, 3, "RESET", "5", "0", nil, "20.00", readAt)
			}},
			"reading with a reason": {"23514", func(ctx context.Context, tx db.Tx) error {
				return link(ctx, tx, 3, "READING", "25", "5", &reason, "20.00", readAt)
			}},
			"a delta that is not the step": {"23514", func(ctx context.Context, tx db.Tx) error {
				return link(ctx, tx, 3, "READING", "25", "9", nil, "20.00", readAt)
			}},
			"a gap in seq": {"23514", func(ctx context.Context, tx db.Tx) error {
				_, err := tx.Exec(ctx, insertSQL, m.ID, 4, "READING", "25", "5", readAt, nil, 2, "20.00", readAt, w.actor)
				return err
			}},
			"a made-up previous value": {"23503", func(ctx context.Context, tx db.Tx) error {
				// Claims the reading before was 1.00, so that 5 looks like a rise.
				return link(ctx, tx, 3, "READING", "5", "4", nil, "1.00", readAt)
			}},
			"negative value": {"23514", func(ctx context.Context, tx db.Tx) error {
				return link(ctx, tx, 3, "RESET", "-1", "0", &reason, "20.00", readAt)
			}},
			"time going back": {"23514", func(ctx context.Context, tx db.Tx) error {
				return link(ctx, tx, 3, "READING", "25", "5", nil, "20.00", readAt.Add(-time.Hour))
			}},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				if err := inTx(tc.do); pgCode(err) != tc.code {
					t.Errorf("err = %v, want code %s", err, tc.code)
				}
			})
		}
		if rows := chain(t, w, m.ID); len(rows) != 2 {
			t.Errorf("bad rows were stored: %+v", rows)
		}
	})

	t.Run("a log nobody can edit", func(t *testing.T) {
		for _, sql := range []string{
			`UPDATE public.meter_readings SET value = 1 WHERE meter_id = $1`,
			`DELETE FROM public.meter_readings WHERE meter_id = $1`,
			`UPDATE public.asset_meters SET unit = 'km' WHERE id = $1`,
			`DELETE FROM public.asset_meters WHERE id = $1`,
		} {
			err := inTx(func(ctx context.Context, tx db.Tx) error { _, err := tx.Exec(ctx, sql, m.ID); return err })
			if pgCode(err) != "42501" {
				t.Errorf("app role %q = %v, want 42501", sql, err)
			}
		}
		// Even the table owner is stopped by the trigger.
		for _, sql := range []string{
			`UPDATE public.meter_readings SET value = 1 WHERE meter_id = $1`,
			`DELETE FROM public.meter_readings WHERE meter_id = $1`,
		} {
			err := asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
				_, err := tx.Exec(context.Background(), sql, m.ID)
				return err
			})
			if pgCode(err) != "42501" || !strings.Contains(err.Error(), "append-only") {
				t.Errorf("owner %q = %v, want append-only", sql, err)
			}
		}
		err := asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), `TRUNCATE public.meter_readings`)
			return err
		})
		if pgCode(err) != "42501" {
			t.Errorf("owner TRUNCATE = %v, want 42501", err)
		}
	})
}

func TestMetersFollowTheAssetScope(t *testing.T) {
	w := newWorld(t, tenantA)
	s := meters.NewStore(appDB)
	m := newMeter(t, w, "Jam operasi", "jam", "10")

	for name, tc := range map[string]struct {
		ctx    context.Context
		reads  bool
		writes bool
	}{
		"tenant-wide":                {w.as(authz.AssetRead, authz.AssetManage), true, true},
		"own site":                   {w.asSite(w.site, uuid.Nil, authz.AssetRead, authz.AssetManage), true, true},
		"other site":                 {w.asSite(w.site2, uuid.Nil, authz.AssetRead, authz.AssetManage), false, false},
		"own site and department":    {w.asSite(w.site, w.dept, authz.AssetRead, authz.AssetManage), true, true},
		"own site, other department": {w.asSite(w.site, w.dept2, authz.AssetRead, authz.AssetManage), false, false},
		"read only":                  {w.as(authz.AssetRead), true, false},
		"manage only":                {w.as(authz.AssetManage), false, true},
		"no grants":                  {ctxOf(w.id), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			rs := readScope(tc.ctx)
			_, listErr := s.List(tc.ctx, rs, w.asset.ID)
			_, readsErr := s.Readings(tc.ctx, rs, w.asset.ID, m.ID, 0, 10)
			_, latestErr := s.Latest(tc.ctx, rs, w.asset.ID, m.ID)
			for what, err := range map[string]error{"List": listErr, "Readings": readsErr, "Latest": latestErr} {
				if (err == nil) != tc.reads {
					t.Errorf("%s: err = %v, want readable = %v", what, err, tc.reads)
				}
				if err != nil && !errors.Is(err, meters.ErrNotFound) {
					t.Errorf("%s refused with %v, want ErrNotFound (the same as a missing one)", what, err)
				}
			}
			_, recErr := s.Record(tc.ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: "11"})
			_, resErr := s.Reset(tc.ctx, w.actor, w.asset.ID, m.ID, meters.ResetInput{Value: "0", Reason: "meter diganti"})
			_, crErr := s.Create(tc.ctx, w.actor, w.asset.ID, meters.Input{Name: "Meter " + uuid.NewString()[:6], Unit: "km"})
			for what, err := range map[string]error{"Record": recErr, "Reset": resErr, "Create": crErr} {
				if (err == nil) != tc.writes {
					t.Errorf("%s: err = %v, want writable = %v", what, err, tc.writes)
				}
				if err != nil && !errors.Is(err, meters.ErrNotFound) {
					t.Errorf("%s refused with %v, want ErrNotFound", what, err)
				}
			}
		})
	}
}

func TestOtherTenantSeesNothing(t *testing.T) {
	a := newWorld(t, tenantA)
	b := newWorld(t, tenantB)
	s := meters.NewStore(appDB)
	m := newMeter(t, a, "Jam operasi", "jam", "10")

	// Tenant B holds every permission, and knows the ids.
	ctx := b.as(authz.AssetRead, authz.AssetManage)
	if _, err := s.List(ctx, readScope(ctx), a.asset.ID); !errors.Is(err, meters.ErrNotFound) {
		t.Errorf("List across tenants = %v", err)
	}
	if _, err := s.Readings(ctx, readScope(ctx), a.asset.ID, m.ID, 0, 10); !errors.Is(err, meters.ErrNotFound) {
		t.Errorf("Readings across tenants = %v", err)
	}
	if _, err := s.Record(ctx, b.actor, a.asset.ID, m.ID, meters.ReadInput{Value: "11"}); !errors.Is(err, meters.ErrNotFound) {
		t.Errorf("Record across tenants = %v", err)
	}
	// Even naming tenant B's own asset with tenant A's meter finds nothing.
	if _, err := s.Record(ctx, b.actor, b.asset.ID, m.ID, meters.ReadInput{Value: "11"}); !errors.Is(err, meters.ErrNotFound) {
		t.Errorf("Record with another tenant's meter on own asset = %v", err)
	}
	// Row level security alone hides the rows from the app login.
	err := appDB.InTx(ctxOf(tenantB), func(ctx context.Context, tx db.Tx) error {
		for _, table := range []string{"asset_meters", "meter_readings"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.`+table).Scan(&n); err != nil || n != 0 {
				t.Errorf("%s visible to tenant B: %d rows, %v", table, n, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A reading cannot be put on another tenant's meter even by raw SQL: the
	// composite foreign key includes the tenant.
	err = appDB.InTx(ctxOf(tenantB), func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO public.meter_readings (meter_id, seq, kind, value, delta, read_at, recorded_by)
			VALUES ($1, 1, 'READING', 1, 0, now(), $2)`, m.ID, b.actor)
		return err
	})
	if pgCode(err) != "23503" {
		t.Errorf("a reading on another tenant's meter = %v, want foreign key violation 23503", err)
	}
	if rows := chain(t, a, m.ID); len(rows) != 1 {
		t.Errorf("tenant A's log changed: %+v", rows)
	}
}

func TestLimitsDatesAndWrittenOffAssets(t *testing.T) {
	w := newWorld(t, tenantA)
	s := meters.NewStore(appDB)
	ctx := w.as(authz.AssetManage, authz.AssetRead)

	for i := range meters.MaxPerAsset {
		if _, err := s.Create(ctx, w.actor, w.asset.ID, meters.Input{Name: fmt.Sprintf("M%d", i), Unit: "jam"}); err != nil {
			t.Fatalf("meter %d: %v", i, err)
		}
	}
	if _, err := s.Create(ctx, w.actor, w.asset.ID, meters.Input{Name: "Terlalu banyak", Unit: "jam"}); !errors.Is(err, meters.ErrTooMany) {
		t.Errorf("over the cap = %v, want ErrTooMany", err)
	}

	w2 := newWorld(t, tenantA)
	for name, in := range map[string]meters.Input{
		"no name":        {Unit: "km"},
		"no unit":        {Name: "X"},
		"long name":      {Name: strings.Repeat("a", 61), Unit: "km"},
		"long unit":      {Name: "X", Unit: strings.Repeat("a", 13)},
		"control char":   {Name: "a\x00b", Unit: "km"},
		"bad first read": {Name: "X", Unit: "km", InitialValue: "-3"},
	} {
		if _, err := s.Create(w2.as(authz.AssetManage), w2.actor, w2.asset.ID, in); err == nil || !errors.As(err, new(*meters.FieldsError)) {
			t.Errorf("%s: err = %v, want a FieldsError", name, err)
		}
	}
	rctx := w2.as(authz.AssetRead)
	if list, err := s.List(rctx, readScope(rctx), w2.asset.ID); err != nil || len(list) != 0 {
		t.Errorf("invalid meters were stored: %v, %v", list, err)
	}

	// Dates: not in the future, not before the previous reading.
	m := newMeter(t, w2, "Jam operasi", "jam", "10")
	ctx2 := w2.as(authz.AssetManage)
	future := time.Now().Add(time.Hour)
	if _, err := s.Record(ctx2, w2.actor, w2.asset.ID, m.ID, meters.ReadInput{Value: "11", ReadAt: &future}); fieldCode(err, "read_at") != "future" {
		t.Errorf("future reading = %v", err)
	}
	old := time.Now().Add(-time.Hour)
	if _, err := s.Record(ctx2, w2.actor, w2.asset.ID, m.ID, meters.ReadInput{Value: "11", ReadAt: &old}); fieldCode(err, "read_at") != "before_previous" {
		t.Errorf("a reading dated before the previous one = %v", err)
	}

	// A written-off asset takes nothing new, but can still be read.
	ownerRow(t, w2.id, `UPDATE public.assets SET status = 'DIHAPUSKAN' WHERE id = $1 RETURNING id`, w2.asset.ID)
	if _, err := s.Record(ctx2, w2.actor, w2.asset.ID, m.ID, meters.ReadInput{Value: "12"}); !errors.Is(err, meters.ErrLocked) {
		t.Errorf("record on a written-off asset = %v, want ErrLocked", err)
	}
	if _, err := s.Reset(ctx2, w2.actor, w2.asset.ID, m.ID, meters.ResetInput{Value: "0", Reason: "meter diganti"}); !errors.Is(err, meters.ErrLocked) {
		t.Errorf("reset on a written-off asset = %v, want ErrLocked", err)
	}
	if _, err := s.Create(ctx2, w2.actor, w2.asset.ID, meters.Input{Name: "Baru", Unit: "km"}); !errors.Is(err, meters.ErrLocked) {
		t.Errorf("create on a written-off asset = %v, want ErrLocked", err)
	}
	if list, err := s.List(rctx, readScope(rctx), w2.asset.ID); err != nil || len(list) != 1 {
		t.Errorf("list of a written-off asset = %v, %v", list, err)
	}
}
