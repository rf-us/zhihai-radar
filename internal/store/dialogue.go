package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type DialogueRecord struct {
	ID, Owner, Title string
	UpdatedAt        time.Time
	Snapshot         []byte
}

type DialogueSummary struct {
	ID        string    `json:"session_id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Store) GetDialogue(ctx context.Context, owner, id string) (DialogueRecord, error) {
	return scanDialogue(s.db.QueryRowContext(ctx, `SELECT id, owner, title, updated_at, snapshot
		FROM dialogue_session WHERE owner = ? AND id = ?`, owner, id))
}

func (s *Store) EmptyDialogue(ctx context.Context, owner string) (DialogueRecord, error) {
	return scanDialogue(s.db.QueryRowContext(ctx, `SELECT id, owner, title, updated_at, snapshot
		FROM dialogue_session WHERE owner = ? AND title = ''`, owner))
}

func (s *Store) ListDialogues(ctx context.Context, owner string) ([]DialogueSummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, title, json_extract(CAST(snapshot AS TEXT), '$.status'), updated_at FROM dialogue_session
		WHERE owner = ? AND title <> '' ORDER BY updated_at DESC, id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []DialogueSummary{}
	for rows.Next() {
		var record DialogueSummary
		var updated string
		if err := rows.Scan(&record.ID, &record.Title, &record.Status, &updated); err != nil {
			return nil, err
		}
		if record.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func scanDialogue(row scanner) (DialogueRecord, error) {
	var record DialogueRecord
	var updated string
	err := row.Scan(&record.ID, &record.Owner, &record.Title, &updated, &record.Snapshot)
	if errors.Is(err, sql.ErrNoRows) {
		return record, ErrNotFound
	}
	if err == nil {
		record.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	}
	return record, err
}

func (s *Store) SaveDialogue(ctx context.Context, record DialogueRecord) error {
	return saveDialogue(ctx, s.db, record)
}

func saveDialogue(ctx context.Context, exec opportunityExecer, record DialogueRecord) error {
	_, err := exec.ExecContext(ctx, `INSERT INTO dialogue_session (id, owner, title, updated_at, snapshot)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET title = excluded.title,
		updated_at = excluded.updated_at, snapshot = excluded.snapshot WHERE owner = excluded.owner`,
		record.ID, record.Owner, record.Title, record.UpdatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z"), record.Snapshot)
	return err
}

func (s *Store) ResetDialogue(ctx context.Context, record DialogueRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM dialogue_session WHERE owner = ? AND title = '' AND id <> ?`,
		record.Owner, record.ID); err != nil {
		return err
	}
	if err := saveDialogue(ctx, tx, record); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DialogueForOpportunity(ctx context.Context, owner string, id int64) (DialogueRecord, error) {
	return scanDialogue(s.db.QueryRowContext(ctx, `SELECT d.id, d.owner, d.title, d.updated_at, d.snapshot
		FROM dialogue_opportunity AS link JOIN dialogue_session AS d ON d.id = link.session_id
		WHERE link.opportunity_id = ? AND d.owner = ?`, id, owner))
}

func (s *Store) IsDialogueOpportunity(ctx context.Context, id int64) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM dialogue_opportunity
		WHERE opportunity_id = ? AND original = 1)`, id).Scan(&found)
	return found, err
}

func (s *Store) ContinueLegacyDialogue(ctx context.Context, record DialogueRecord, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := saveDialogue(ctx, tx, record); err != nil {
		return err
	}
	if err := linkDialogue(ctx, tx, id, record.ID, false); err != nil {
		return err
	}
	return tx.Commit()
}

func linkDialogue(ctx context.Context, exec opportunityExecer, id int64, sessionID string, original bool) error {
	_, err := exec.ExecContext(ctx, `INSERT INTO dialogue_opportunity (opportunity_id, session_id, original)
		VALUES (?, ?, ?)`, id, sessionID, original)
	return err
}
