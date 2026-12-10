package authstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// deleteByKey deletes a row from table where keyCol matches value.
// Table and column names are always hardcoded constants at call sites — never user input.
func deleteByKey(ctx context.Context, db *sql.DB, table, keyCol, value, label string) error {
	//nolint:gosec // G202: table and keyCol are always hardcoded constants, not user input
	_, err := db.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+keyCol+` = ?`, value)
	if err != nil {
		return fmt.Errorf("authstore: deleting %s: %w", label, err)
	}
	return nil
}

// pruneExpired deletes all rows from table where expires_at is in the past.
// Table name is always a hardcoded constant at call sites — never user input.
func pruneExpired(ctx context.Context, db *sql.DB, table, label string) error {
	//nolint:gosec // G202: table is always a hardcoded constant, not user input
	_, err := db.ExecContext(ctx, `DELETE FROM `+table+` WHERE expires_at < ?`, time.Now().UTC().Unix())
	if err != nil {
		return fmt.Errorf("authstore: pruning expired %s: %w", label, err)
	}
	return nil
}
