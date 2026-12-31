package tenant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/no-emr/platform/pkg/db"
)

// LimitError is returned when a tenant has used up its requests for the hour or day
type LimitError struct {
	// Period is "hour" or "day" (UTC)
	Period string
	// RetryAfter is the time until the period ends
	RetryAfter time.Duration
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("request limit for this %s reached; retry in %d s", e.Period, e.Seconds())
}

// Seconds is RetryAfter in whole seconds, at least 1
func (e *LimitError) Seconds() int {
	return max(int((e.RetryAfter+time.Second-1)/time.Second), 1)
}

// Limiter counts requests against tenants.rate_limit_per_hour and
// rate_limit_per_day. Counts live in PostgreSQL, so all services and replicas
// share them. Refused requests are not counted.
type Limiter struct {
	db db.DB
}

// NewLimiter creates a limiter
func NewLimiter(database db.DB) *Limiter { return &Limiter{db: database} }

// Allow counts one request. It returns a *LimitError when a limit is reached;
// a limit of 0 is unlimited.
func (l *Limiter) Allow(ctx context.Context, tenantID string) error {
	var perHour, perDay int
	err := l.db.QueryRow(ctx, `SELECT COALESCE(rate_limit_per_hour, 0), COALESCE(rate_limit_per_day, 0) FROM tenants WHERE id = $1::uuid`,
		tenantID).Scan(&perHour, &perDay)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read rate limits: %w", err)
	}
	if perHour <= 0 && perDay <= 0 {
		return nil
	}
	// A request that started just before a boundary and commits after it must
	// not move the window back, hence > and GREATEST
	res, err := l.db.Exec(ctx, `
		INSERT INTO tenant_usage AS u (tenant_id, hour_start, hour_count, day_start, day_count)
		VALUES ($1::uuid, date_trunc('hour', NOW(), 'UTC'), 1, date_trunc('day', NOW(), 'UTC'), 1)
		ON CONFLICT (tenant_id) DO UPDATE SET
			hour_count = CASE WHEN EXCLUDED.hour_start > u.hour_start THEN 1 ELSE u.hour_count + 1 END,
			hour_start = GREATEST(EXCLUDED.hour_start, u.hour_start),
			day_count = CASE WHEN EXCLUDED.day_start > u.day_start THEN 1 ELSE u.day_count + 1 END,
			day_start = GREATEST(EXCLUDED.day_start, u.day_start)
		WHERE ($2::int <= 0 OR EXCLUDED.hour_start > u.hour_start OR u.hour_count < $2::int)
		  AND ($3::int <= 0 OR EXCLUDED.day_start > u.day_start OR u.day_count < $3::int)`, tenantID, perHour, perDay)
	if err != nil {
		return fmt.Errorf("count request: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}

	var dayReached bool
	var hourLeft, dayLeft float64
	err = l.db.QueryRow(ctx, `
		SELECT $2::int > 0 AND day_count >= $2::int,
		       EXTRACT(EPOCH FROM hour_start + INTERVAL '1 hour' - NOW())::float8,
		       EXTRACT(EPOCH FROM day_start + INTERVAL '24 hours' - NOW())::float8
		FROM tenant_usage WHERE tenant_id = $1::uuid`, tenantID, perDay).Scan(&dayReached, &hourLeft, &dayLeft)
	if err != nil {
		return fmt.Errorf("read request count: %w", err)
	}
	if dayReached {
		return &LimitError{Period: "day", RetryAfter: time.Duration(dayLeft * float64(time.Second))}
	}
	return &LimitError{Period: "hour", RetryAfter: time.Duration(hourLeft * float64(time.Second))}
}
