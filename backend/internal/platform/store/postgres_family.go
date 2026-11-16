package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// --- families (R15/D108) ---

func (p *PostgresStore) CreateFamily(ctx context.Context, f domain.Family, leader domain.FamilyMember) (domain.Family, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.Family{}, err
	}
	defer tx.Rollback(ctx)
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	}
	_, err = tx.Exec(ctx, `
INSERT INTO families (id, manager_user_id, status, admin_note, created_at, submitted_at, reviewed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		f.ID, f.ManagerUserID, string(f.Status), f.AdminNote, f.CreatedAt, f.SubmittedAt, f.ReviewedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			switch pgErr.ConstraintName {
			case "families_manager_user_id_key":
				return domain.Family{}, domain.ErrAlreadyFamilyManager
			default:
				return domain.Family{}, domain.ErrAlreadyInFamily
			}
		}
		return domain.Family{}, err
	}
	leader.FamilyID = f.ID
	if leader.JoinedAt.IsZero() {
		leader.JoinedAt = f.CreatedAt
	}
	_, err = tx.Exec(ctx, `
INSERT INTO family_members (family_id, user_id, joined_at, active_at)
VALUES ($1, $2, $3, $4)`, leader.FamilyID, leader.UserID, leader.JoinedAt, leader.ActiveAt)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Family{}, domain.ErrAlreadyInFamily
		}
		return domain.Family{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Family{}, err
	}
	return f, nil
}

func (p *PostgresStore) GetFamily(ctx context.Context, id string) (domain.Family, error) {
	row := p.pool.QueryRow(ctx, `
SELECT id, manager_user_id, status, admin_note, created_at, submitted_at, reviewed_at
FROM families WHERE id = $1`, id)
	return scanFamily(row)
}

func (p *PostgresStore) GetFamilyByManager(ctx context.Context, managerUserID string) (domain.Family, error) {
	row := p.pool.QueryRow(ctx, `
SELECT id, manager_user_id, status, admin_note, created_at, submitted_at, reviewed_at
FROM families WHERE manager_user_id = $1`, managerUserID)
	return scanFamily(row)
}

func (p *PostgresStore) GetFamilyByUser(ctx context.Context, userID string) (domain.Family, error) {
	row := p.pool.QueryRow(ctx, `
SELECT f.id, f.manager_user_id, f.status, f.admin_note, f.created_at, f.submitted_at, f.reviewed_at
FROM families f JOIN family_members m ON m.family_id = f.id
WHERE m.user_id = $1`, userID)
	return scanFamily(row)
}

func (p *PostgresStore) ListFamiliesByStatus(ctx context.Context, statuses []domain.FamilyStatus) ([]domain.Family, error) {
	query := `
SELECT id, manager_user_id, status, admin_note, created_at, submitted_at, reviewed_at
FROM families`
	args := []any{}
	if len(statuses) > 0 {
		vals := make([]string, 0, len(statuses))
		for _, s := range statuses {
			vals = append(vals, string(s))
		}
		query += ` WHERE status = ANY($1)`
		args = append(args, vals)
	}
	query += ` ORDER BY COALESCE(submitted_at, created_at), id`
	rows, err := p.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Family{}
	for rows.Next() {
		f, err := scanFamily(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (p *PostgresStore) UpdateFamily(ctx context.Context, f domain.Family) error {
	tag, err := p.pool.Exec(ctx, `
UPDATE families SET status = $2, admin_note = $3, submitted_at = $4, reviewed_at = $5
WHERE id = $1`, f.ID, string(f.Status), f.AdminNote, f.SubmittedAt, f.ReviewedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (p *PostgresStore) ListFamilyMembers(ctx context.Context, familyID string) ([]domain.FamilyMember, error) {
	rows, err := p.pool.Query(ctx, `
SELECT family_id, user_id, joined_at, active_at
FROM family_members WHERE family_id = $1
ORDER BY joined_at, user_id`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.FamilyMember{}
	for rows.Next() {
		m, err := scanFamilyMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetFamilyMember(ctx context.Context, familyID, userID string) (domain.FamilyMember, error) {
	row := p.pool.QueryRow(ctx, `
SELECT family_id, user_id, joined_at, active_at
FROM family_members WHERE family_id = $1 AND user_id = $2`, familyID, userID)
	return scanFamilyMember(row)
}

func (p *PostgresStore) CreateFamilyInvite(ctx context.Context, inv domain.FamilyInvite) (domain.FamilyInvite, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.FamilyInvite{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
UPDATE family_invites SET revoked_at = now()
WHERE family_id = $1 AND used_at IS NULL AND revoked_at IS NULL`, inv.FamilyID); err != nil {
		return domain.FamilyInvite{}, err
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = time.Now().UTC()
	}
	_, err = tx.Exec(ctx, `
INSERT INTO family_invites (id, family_id, token_hash, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5)`, inv.ID, inv.FamilyID, inv.TokenHash, inv.CreatedAt, inv.ExpiresAt)
	if err != nil {
		return domain.FamilyInvite{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.FamilyInvite{}, err
	}
	return inv, nil
}

func (p *PostgresStore) GetFamilyInviteByHash(ctx context.Context, tokenHash string) (domain.FamilyInvite, error) {
	row := p.pool.QueryRow(ctx, `
SELECT id, family_id, token_hash, created_at, expires_at, used_at, revoked_at
FROM family_invites WHERE token_hash = $1`, tokenHash)
	return scanFamilyInvite(row)
}

func (p *PostgresStore) CurrentFamilyInvite(ctx context.Context, familyID string) (domain.FamilyInvite, error) {
	row := p.pool.QueryRow(ctx, `
SELECT id, family_id, token_hash, created_at, expires_at, used_at, revoked_at
FROM family_invites
WHERE family_id = $1 AND used_at IS NULL AND revoked_at IS NULL AND expires_at > now()
ORDER BY created_at DESC LIMIT 1`, familyID)
	return scanFamilyInvite(row)
}

func (p *PostgresStore) AcceptFamilyInvite(ctx context.Context, inviteID, userID string, at time.Time) (domain.Family, domain.FamilyMember, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.Family{}, domain.FamilyMember{}, err
	}
	defer tx.Rollback(ctx)

	inv, err := scanFamilyInvite(tx.QueryRow(ctx, `
SELECT id, family_id, token_hash, created_at, expires_at, used_at, revoked_at
FROM family_invites WHERE id = $1 FOR UPDATE`, inviteID))
	if err != nil {
		return domain.Family{}, domain.FamilyMember{}, err
	}
	if inv.UsedAt != nil {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrInviteUsed
	}
	if inv.RevokedAt != nil {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrInviteRevoked
	}
	if !at.Before(inv.ExpiresAt) {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrInviteExpired
	}
	f, err := scanFamily(tx.QueryRow(ctx, `
SELECT id, manager_user_id, status, admin_note, created_at, submitted_at, reviewed_at
FROM families WHERE id = $1 FOR UPDATE`, inv.FamilyID))
	if err != nil {
		return domain.Family{}, domain.FamilyMember{}, err
	}
	switch f.Status {
	case domain.FamilyStatusDraft, domain.FamilyStatusRejected, domain.FamilyStatusActive:
	default:
		return domain.Family{}, domain.FamilyMember{}, domain.ErrFamilyPending
	}
	mem := domain.FamilyMember{FamilyID: f.ID, UserID: userID, JoinedAt: at.UTC()}
	if _, err := tx.Exec(ctx, `
INSERT INTO family_members (family_id, user_id, joined_at)
VALUES ($1, $2, $3)`, mem.FamilyID, mem.UserID, mem.JoinedAt); err != nil {
		if isUniqueViolation(err) {
			return domain.Family{}, domain.FamilyMember{}, domain.ErrAlreadyInFamily
		}
		return domain.Family{}, domain.FamilyMember{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE family_invites SET used_at = $2 WHERE id = $1`, inv.ID, at.UTC()); err != nil {
		return domain.Family{}, domain.FamilyMember{}, err
	}
	// The family stays active while additions wait so the leader can invite one
	// member at a time before submitting one combined family update (R15.5).
	if err := tx.Commit(ctx); err != nil {
		return domain.Family{}, domain.FamilyMember{}, err
	}
	return f, mem, nil
}

func (p *PostgresStore) ApproveFamily(ctx context.Context, familyID, note string, at time.Time) (domain.Family, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.Family{}, err
	}
	defer tx.Rollback(ctx)
	f, err := scanFamily(tx.QueryRow(ctx, `
SELECT id, manager_user_id, status, admin_note, created_at, submitted_at, reviewed_at
FROM families WHERE id = $1 FOR UPDATE`, familyID))
	if err != nil {
		return domain.Family{}, err
	}
	if f.Status != domain.FamilyStatusPendingReview && f.Status != domain.FamilyStatusUpdatePending {
		return domain.Family{}, domain.ErrFamilyNotActive
	}
	if _, err := tx.Exec(ctx, `
UPDATE family_members SET active_at = $2 WHERE family_id = $1 AND active_at IS NULL`, familyID, at.UTC()); err != nil {
		return domain.Family{}, err
	}
	reviewed := at.UTC()
	if _, err := tx.Exec(ctx, `
UPDATE families SET status = $2, admin_note = $3, reviewed_at = $4 WHERE id = $1`,
		familyID, string(domain.FamilyStatusActive), note, reviewed); err != nil {
		return domain.Family{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Family{}, err
	}
	f.Status = domain.FamilyStatusActive
	f.AdminNote = note
	f.ReviewedAt = &reviewed
	return f, nil
}

func (p *PostgresStore) RejectFamily(ctx context.Context, familyID, note string, at time.Time) (domain.Family, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.Family{}, err
	}
	defer tx.Rollback(ctx)
	f, err := scanFamily(tx.QueryRow(ctx, `
SELECT id, manager_user_id, status, admin_note, created_at, submitted_at, reviewed_at
FROM families WHERE id = $1 FOR UPDATE`, familyID))
	if err != nil {
		return domain.Family{}, err
	}
	reviewed := at.UTC()
	switch f.Status {
	case domain.FamilyStatusPendingReview:
		f.Status = domain.FamilyStatusRejected
	case domain.FamilyStatusUpdatePending:
		if _, err := tx.Exec(ctx, `DELETE FROM family_members WHERE family_id = $1 AND active_at IS NULL`, familyID); err != nil {
			return domain.Family{}, err
		}
		f.Status = domain.FamilyStatusActive
	default:
		return domain.Family{}, domain.ErrFamilyNotActive
	}
	f.AdminNote = note
	f.ReviewedAt = &reviewed
	if _, err := tx.Exec(ctx, `
UPDATE families SET status = $2, admin_note = $3, reviewed_at = $4 WHERE id = $1`,
		familyID, string(f.Status), note, reviewed); err != nil {
		return domain.Family{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Family{}, err
	}
	return f, nil
}

func (p *PostgresStore) RemoveFamilyMember(ctx context.Context, familyID, userID string, allowedStatuses []domain.FamilyStatus) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	f, err := scanFamily(tx.QueryRow(ctx, `
SELECT id, manager_user_id, status, admin_note, created_at, submitted_at, reviewed_at
FROM families WHERE id = $1 FOR UPDATE`, familyID))
	if err != nil {
		return err
	}
	if f.ManagerUserID == userID {
		return domain.ErrFamilyLeaderRemove
	}
	if !statusAllowed(f.Status, allowedStatuses) {
		return domain.ErrFamilyReviewLocked
	}
	tag, err := tx.Exec(ctx, `DELETE FROM family_members WHERE family_id = $1 AND user_id = $2`, familyID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit(ctx)
}

func (p *PostgresStore) DisbandFamily(ctx context.Context, familyID string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM families WHERE id = $1`, familyID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- family row helpers ---

func scanFamily(row pgx.Row) (domain.Family, error) {
	var f domain.Family
	var status string
	if err := row.Scan(&f.ID, &f.ManagerUserID, &status, &f.AdminNote, &f.CreatedAt, &f.SubmittedAt, &f.ReviewedAt); err != nil {
		return domain.Family{}, mapNoRows(err)
	}
	f.Status = domain.FamilyStatus(status)
	return f, nil
}

func scanFamilyMember(row pgx.Row) (domain.FamilyMember, error) {
	var m domain.FamilyMember
	if err := row.Scan(&m.FamilyID, &m.UserID, &m.JoinedAt, &m.ActiveAt); err != nil {
		return domain.FamilyMember{}, mapNoRows(err)
	}
	return m, nil
}

func scanFamilyInvite(row pgx.Row) (domain.FamilyInvite, error) {
	var i domain.FamilyInvite
	if err := row.Scan(&i.ID, &i.FamilyID, &i.TokenHash, &i.CreatedAt, &i.ExpiresAt, &i.UsedAt, &i.RevokedAt); err != nil {
		return domain.FamilyInvite{}, mapNoRows(err)
	}
	return i, nil
}
