package audit

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AuditRecord stores immutable security and operational audit trail records.
type AuditRecord struct {
	ID             string         `json:"id"`
	OrganizationID string         `json:"organization_id,omitempty"`
	UserID         string         `json:"user_id,omitempty"`
	Actor          string         `json:"actor"`
	Role           string         `json:"role,omitempty"`
	Action         string         `json:"action"`
	Target         string         `json:"target"`
	Status         string         `json:"status"`
	Details        string         `json:"details"`
	IPAddress      string         `json:"ip_address,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

// QueryFilter defines filtering parameters for audit logs.
type QueryFilter struct {
	OrganizationID string
	Actor          string
	Action         string
	StartTime      *time.Time
	EndTime        *time.Time
	Limit          int
}

// AuditLogger manages the ingestion, querying, and exporting of audit trails.
type AuditLogger interface {
	Log(ctx context.Context, record *AuditRecord) error
	Query(ctx context.Context, filter QueryFilter) ([]*AuditRecord, error)
	Export(ctx context.Context, filter QueryFilter, w io.Writer) error
}

type auditLogger struct {
	pool *pgxpool.Pool
	mu   sync.RWMutex
	mem  []*AuditRecord // fallback buffer when pool is nil (unit tests)
}

// New creates a PostgreSQL-backed AuditLogger (or in-memory when pool is nil).
func New(pool ...*pgxpool.Pool) AuditLogger {
	var p *pgxpool.Pool
	if len(pool) > 0 {
		p = pool[0]
	}
	return &auditLogger{pool: p}
}

func (a *auditLogger) Log(ctx context.Context, record *AuditRecord) error {
	if record == nil {
		return nil
	}
	if record.ID == "" {
		record.ID = uuid.NewString()
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	}
	if record.Status == "" {
		record.Status = "success"
	}
	if record.Metadata == nil {
		record.Metadata = map[string]any{}
	}

	if a.pool == nil {
		a.mu.Lock()
		a.mem = append([]*AuditRecord{record}, a.mem...)
		a.mu.Unlock()
		return nil
	}

	metaJSON, _ := json.Marshal(record.Metadata)
	var orgUUID, userUUID *string
	if _, err := uuid.Parse(record.OrganizationID); err == nil {
		orgUUID = &record.OrganizationID
	}
	if _, err := uuid.Parse(record.UserID); err == nil {
		userUUID = &record.UserID
	}

	_, err := a.pool.Exec(ctx, `
		INSERT INTO recoverx.audit_log (
			id, organization_id, user_id, actor, role, action, target, status, details, ip_address, metadata, created_at
		) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12)
	`, record.ID, orgUUID, userUUID, record.Actor, record.Role, record.Action, record.Target, record.Status, record.Details, record.IPAddress, string(metaJSON), record.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert audit_log: %w", err)
	}
	return nil
}

func (a *auditLogger) Query(ctx context.Context, filter QueryFilter) ([]*AuditRecord, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	if a.pool == nil {
		a.mu.RLock()
		defer a.mu.RUnlock()
		var out []*AuditRecord
		for _, r := range a.mem {
			if filter.OrganizationID != "" && r.OrganizationID != filter.OrganizationID {
				continue
			}
			if filter.Actor != "" && r.Actor != filter.Actor {
				continue
			}
			if filter.Action != "" && r.Action != filter.Action {
				continue
			}
			out = append(out, r)
			if len(out) >= limit {
				break
			}
		}
		return out, nil
	}

	query := `
		SELECT id::text, COALESCE(organization_id::text, ''), COALESCE(user_id::text, ''),
		       actor, COALESCE(role, ''), action, target, COALESCE(status, 'success'),
		       COALESCE(details, ''), COALESCE(ip_address, ''), COALESCE(metadata, '{}'::jsonb), created_at
		FROM recoverx.audit_log
		WHERE ($1 = '' OR organization_id::text = $1)
		  AND ($2 = '' OR actor = $2)
		  AND ($3 = '' OR action = $3)
		  AND ($4::timestamptz IS NULL OR created_at >= $4)
		  AND ($5::timestamptz IS NULL OR created_at <= $5)
		ORDER BY created_at DESC
		LIMIT $6
	`
	rows, err := a.pool.Query(ctx, query, filter.OrganizationID, filter.Actor, filter.Action, filter.StartTime, filter.EndTime, limit)
	if err != nil {
		return nil, fmt.Errorf("query audit_log: %w", err)
	}
	defer rows.Close()

	var results []*AuditRecord
	for rows.Next() {
		var r AuditRecord
		var metaRaw []byte
		if err := rows.Scan(
			&r.ID, &r.OrganizationID, &r.UserID,
			&r.Actor, &r.Role, &r.Action, &r.Target, &r.Status,
			&r.Details, &r.IPAddress, &metaRaw, &r.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan audit_log: %w", err)
		}
		if len(metaRaw) > 0 {
			_ = json.Unmarshal(metaRaw, &r.Metadata)
		}
		results = append(results, &r)
	}
	return results, nil
}

func (a *auditLogger) Export(ctx context.Context, filter QueryFilter, w io.Writer) error {
	records, err := a.Query(ctx, filter)
	if err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	defer cw.Flush()

	_ = cw.Write([]string{"id", "created_at", "organization_id", "user_id", "actor", "role", "action", "target", "status", "ip_address", "details"})
	for _, r := range records {
		_ = cw.Write([]string{
			r.ID,
			r.CreatedAt.Format(time.RFC3339),
			r.OrganizationID,
			r.UserID,
			r.Actor,
			r.Role,
			r.Action,
			r.Target,
			r.Status,
			r.IPAddress,
			r.Details,
		})
	}
	return cw.Error()
}
