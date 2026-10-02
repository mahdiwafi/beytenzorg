package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// --- registrations by event (R5 admin queue) ---

func (p *PostgresStore) ListRegistrationsByEvent(ctx context.Context, eventID string) ([]domain.Registration, error) {
	rows, err := p.pool.Query(ctx, `
SELECT id, event_id, user_id, status, proof_code, admin_note, challonge_participant_id, created_at, confirmed_at
FROM registrations WHERE event_id = $1 ORDER BY created_at`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Registration{}
	for rows.Next() {
		r, err := scanRegistration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- catalog (R7 seed; R4 validation) ---

func (p *PostgresStore) CreatePart(ctx context.Context, part domain.BeyPart) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO parts (id, type, name, enabled, created_at)
VALUES ($1, $2, $3, $4, $5)`,
		part.ID, string(part.Type), part.Name, part.Enabled, part.CreatedAt)
	if isUniqueViolation(err) {
		return domain.ErrPartNameTaken
	}
	return err
}

func (p *PostgresStore) UpdatePart(ctx context.Context, part domain.BeyPart) error {
	tag, err := p.pool.Exec(ctx, `
UPDATE parts SET enabled = $2 WHERE id = $1`, part.ID, part.Enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (p *PostgresStore) GetPart(ctx context.Context, id string) (domain.BeyPart, error) {
	row := p.pool.QueryRow(ctx, `
SELECT id, type, name, enabled, created_at FROM parts WHERE id = $1`, id)
	var pt domain.BeyPart
	if err := row.Scan(&pt.ID, &pt.Type, &pt.Name, &pt.Enabled, &pt.CreatedAt); err != nil {
		return domain.BeyPart{}, mapNoRows(err)
	}
	return pt, nil
}

func (p *PostgresStore) ListParts(ctx context.Context) ([]domain.BeyPart, error) {
	rows, err := p.pool.Query(ctx, `
SELECT id, type, name, enabled, created_at FROM parts
ORDER BY type, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BeyPart{}
	for rows.Next() {
		var pt domain.BeyPart
		if err := rows.Scan(&pt.ID, &pt.Type, &pt.Name, &pt.Enabled, &pt.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, pt)
	}
	return out, rows.Err()
}

// --- beys (R4/R5, parts only) ---

func (p *PostgresStore) CreateBey(ctx context.Context, b domain.Bey) (domain.Bey, error) {
	_, err := p.pool.Exec(ctx, `
INSERT INTO beys (id, registration_id, blade_id, chip_id, over_blade_id, assist_blade_id,
                  ratchet_id, bit_id, source, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		b.ID, b.RegistrationID, b.BladeID, nullable(b.ChipID), nullable(b.OverBladeID),
		nullable(b.AssistBladeID), nullable(b.RatchetID), b.BitID,
		string(b.Source), b.CreatedAt)
	if isFKViolation(err) {
		return domain.Bey{}, domain.ErrNotFound // registration or part missing
	}
	return b, err
}

func (p *PostgresStore) GetBey(ctx context.Context, id string) (domain.Bey, error) {
	row := p.pool.QueryRow(ctx, `
SELECT id, registration_id, blade_id, chip_id, over_blade_id, assist_blade_id,
       ratchet_id, bit_id, source, created_at
FROM beys WHERE id = $1`, id)
	return scanBey(row)
}

func (p *PostgresStore) UpdateBey(ctx context.Context, b domain.Bey) error {
	tag, err := p.pool.Exec(ctx, `
UPDATE beys SET blade_id = $2, chip_id = $3, over_blade_id = $4, assist_blade_id = $5,
                ratchet_id = $6, bit_id = $7
WHERE id = $1`,
		b.ID, b.BladeID, nullable(b.ChipID), nullable(b.OverBladeID),
		nullable(b.AssistBladeID), nullable(b.RatchetID), b.BitID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (p *PostgresStore) DeleteBey(ctx context.Context, id string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM beys WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (p *PostgresStore) ListBeysByRegistration(ctx context.Context, registrationID string) ([]domain.Bey, error) {
	rows, err := p.pool.Query(ctx, `
SELECT id, registration_id, blade_id, chip_id, over_blade_id, assist_blade_id,
       ratchet_id, bit_id, source, created_at
FROM beys WHERE registration_id = $1 ORDER BY created_at`, registrationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Bey{}
	for rows.Next() {
		b, err := scanBey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func scanBey(row pgx.Row) (domain.Bey, error) {
	var b domain.Bey
	var chip, over, assist, ratchet *string
	if err := row.Scan(&b.ID, &b.RegistrationID, &b.BladeID, &chip, &over, &assist,
		&ratchet, &b.BitID, &b.Source, &b.CreatedAt); err != nil {
		return domain.Bey{}, mapNoRows(err)
	}
	// A CX bey omits slots and a ratchet-integrated blade omits the ratchet, so
	// the absent columns come back NULL rather than "".
	b.ChipID, b.OverBladeID = str(chip), str(over)
	b.AssistBladeID, b.RatchetID = str(assist), str(ratchet)
	return b, nil
}

// nullable maps the zero string to SQL NULL: an absent slot is not a part id.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// --- deck photo (R4/R5) ---

func (p *PostgresStore) SetRegistrationPhoto(ctx context.Context, registrationID string, photo []byte, contentType string) error {
	tag, err := p.pool.Exec(ctx, `
INSERT INTO registration_photos (registration_id, photo, content_type)
VALUES ($1, $2, $3)
ON CONFLICT (registration_id) DO UPDATE SET photo = EXCLUDED.photo, content_type = EXCLUDED.content_type`,
		registrationID, photo, contentType)
	if err != nil {
		if isFKViolation(err) {
			return domain.ErrNotFound // registration missing
		}
		return err
	}
	_ = tag
	return nil
}

func (p *PostgresStore) RegistrationPhoto(ctx context.Context, registrationID string) ([]byte, string, error) {
	row := p.pool.QueryRow(ctx, `
SELECT photo, content_type FROM registration_photos WHERE registration_id = $1`, registrationID)
	var data []byte
	var ct string
	if err := row.Scan(&data, &ct); err != nil {
		return nil, "", mapNoRows(err)
	}
	return data, ct, nil
}

func (p *PostgresStore) RegistrationHasPhoto(ctx context.Context, registrationID string) (bool, error) {
	var exists bool
	err := p.pool.QueryRow(ctx, `
SELECT EXISTS (SELECT 1 FROM registration_photos WHERE registration_id = $1)`, registrationID).Scan(&exists)
	return exists, err
}
