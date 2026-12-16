package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ErrLastActiveSuperuser is returned when an update or delete would leave zero active superusers.
var ErrLastActiveSuperuser = errors.New("至少需保留一名启用的管理员")

// User represents a local YoMuse / migrated MoviePilot user account.
type User struct {
	ID              int64
	Name            string
	Email           string
	HashedPassword  string
	IsActive        bool
	IsSuperuser     bool
	Avatar          string
	IsOTP           bool
	PermissionsJSON string
	SettingsJSON    string
}

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var active, super, otp int
	if err := row.Scan(
		&u.ID, &u.Name, &u.Email, &u.HashedPassword,
		&active, &super, &u.Avatar, &otp,
		&u.PermissionsJSON, &u.SettingsJSON,
	); err != nil {
		return User{}, err
	}
	u.IsActive = active != 0
	u.IsSuperuser = super != 0
	u.IsOTP = otp != 0
	return u, nil
}

// CountUsers returns the total number of rows in users.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// ListUsers returns all persisted users ordered by ID.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, email, hashed_password, is_active, is_superuser, avatar, is_otp, permissions_json, settings_json
		FROM users ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// GetUserByName fetches a user by exact username.
func (s *Store) GetUserByName(ctx context.Context, name string) (User, bool, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, email, hashed_password, is_active, is_superuser, avatar, is_otp, permissions_json, settings_json
		FROM users WHERE name = ?
	`, strings.TrimSpace(name))
	u, err := scanUser(row)
	if err == sql.ErrNoRows {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	return u, true, nil
}

// GetUserByID fetches a user by numeric ID.
func (s *Store) GetUserByID(ctx context.Context, id int64) (User, bool, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, email, hashed_password, is_active, is_superuser, avatar, is_otp, permissions_json, settings_json
		FROM users WHERE id = ?
	`, id)
	u, err := scanUser(row)
	if err == sql.ErrNoRows {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	return u, true, nil
}

// UpsertUser inserts or updates a user keyed by unique name.
// When u.HashedPassword is empty on conflict, the existing password hash is preserved.
func (s *Store) UpsertUser(ctx context.Context, u User) (User, error) {
	name := strings.TrimSpace(u.Name)
	perms := strings.TrimSpace(u.PermissionsJSON)
	if perms == "" {
		perms = "{}"
	}
	settings := strings.TrimSpace(u.SettingsJSON)
	if settings == "" {
		settings = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users(name, email, hashed_password, is_active, is_superuser, avatar, is_otp, permissions_json, settings_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(name) DO UPDATE SET
			email = excluded.email,
			hashed_password = CASE WHEN excluded.hashed_password != '' THEN excluded.hashed_password ELSE users.hashed_password END,
			is_active = excluded.is_active,
			is_superuser = excluded.is_superuser,
			avatar = excluded.avatar,
			is_otp = excluded.is_otp,
			permissions_json = excluded.permissions_json,
			settings_json = excluded.settings_json,
			updated_at = CURRENT_TIMESTAMP
	`, name, strings.TrimSpace(u.Email), u.HashedPassword, boolInt(u.IsActive), boolInt(u.IsSuperuser), u.Avatar, boolInt(u.IsOTP), perms, settings)
	if err != nil {
		return User{}, err
	}
	saved, _, err := s.GetUserByName(ctx, name)
	return saved, err
}

// UpdateUserProfile updates only self-service profile fields (email, avatar, password, settings)
// without touching name, is_active, is_superuser, or permissions_json.
func (s *Store) UpdateUserProfile(ctx context.Context, id int64, email, avatar, hashedPassword, settingsJSON string) (User, error) {
	settings := strings.TrimSpace(settingsJSON)
	if settings == "" {
		settings = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE users SET
			email = ?,
			hashed_password = CASE WHEN ? != '' THEN ? ELSE hashed_password END,
			avatar = ?,
			settings_json = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, strings.TrimSpace(email), hashedPassword, hashedPassword, avatar, settings, id)
	if err != nil {
		return User{}, err
	}
	saved, _, err := s.GetUserByID(ctx, id)
	return saved, err
}

// UpdateUserByID updates an existing user record by ID inside a transaction,
// enforcing that at least one active superuser always remains.
func (s *Store) UpdateUserByID(ctx context.Context, u User) (User, error) {
	perms := strings.TrimSpace(u.PermissionsJSON)
	if perms == "" {
		perms = "{}"
	}
	settings := strings.TrimSpace(u.SettingsJSON)
	if settings == "" {
		settings = "{}"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if !u.IsActive || !u.IsSuperuser {
		var otherSupers int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_active = 1 AND is_superuser = 1 AND id != ?`, u.ID).Scan(&otherSupers); err != nil {
			return User{}, err
		}
		if otherSupers == 0 {
			return User{}, ErrLastActiveSuperuser
		}
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE users SET
			name = ?,
			email = ?,
			hashed_password = CASE WHEN ? != '' THEN ? ELSE hashed_password END,
			is_active = ?,
			is_superuser = ?,
			avatar = ?,
			is_otp = ?,
			permissions_json = ?,
			settings_json = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, strings.TrimSpace(u.Name), strings.TrimSpace(u.Email), u.HashedPassword, u.HashedPassword,
		boolInt(u.IsActive), boolInt(u.IsSuperuser), u.Avatar, boolInt(u.IsOTP), perms, settings, u.ID)
	if err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	saved, _, err := s.GetUserByID(ctx, u.ID)
	return saved, err
}

// DeleteUserByID removes a user by ID while ensuring at least one active superuser remains.
func (s *Store) DeleteUserByID(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var otherSupers int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_active = 1 AND is_superuser = 1 AND id != ?`, id).Scan(&otherSupers); err != nil {
		return err
	}
	if otherSupers == 0 {
		return ErrLastActiveSuperuser
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteUserByName removes a user by username while ensuring at least one active superuser remains.
func (s *Store) DeleteUserByName(ctx context.Context, name string) error {
	trimmed := strings.TrimSpace(name)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var otherSupers int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_active = 1 AND is_superuser = 1 AND name != ?`, trimmed).Scan(&otherSupers); err != nil {
		return err
	}
	if otherSupers == 0 {
		return ErrLastActiveSuperuser
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE name = ?`, trimmed); err != nil {
		return err
	}
	return tx.Commit()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
