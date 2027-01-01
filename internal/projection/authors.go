package projection

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"
)

// fillAuthors derives every artifact's creator (created_author) and last
// changer (modified_author) from the git authors of created_commit and
// modified_commit, the same commits as created_at and modified_at. Rows whose
// commit changed have their author reset to "" by the writer; this fills them,
// and also older projections without the columns, without changing documents.
func (p *DB) fillAuthors(ctx context.Context, tx *sql.Tx) error {
	for _, col := range [...]struct{ author, commit string }{{"created_author", "created_commit"}, {"modified_author", "modified_commit"}} {
		if err := p.fillAuthorColumn(ctx, tx, col.author, col.commit); err != nil {
			return err
		}
	}
	return nil
}

func (p *DB) fillAuthorColumn(ctx context.Context, tx *sql.Tx, author, commit string) error {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT `+commit+` FROM artifacts
		WHERE `+author+` = '' AND `+commit+` IS NOT NULL AND `+commit+` <> ''`)
	if err != nil {
		return unavailable(err)
	}
	var commits []string
	for rows.Next() {
		var sha string
		if err := rows.Scan(&sha); err != nil {
			rows.Close()
			return unavailable(err)
		}
		commits = append(commits, sha)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return unavailable(err)
	}
	const batchSize = 1000
	for start := 0; start < len(commits); start += batchSize {
		batch := commits[start:min(start+batchSize, len(commits))]
		entries, err := p.repo.Commits(ctx, batch)
		if err != nil {
			return err
		}
		if len(entries) != len(batch) {
			return fmt.Errorf("%s: expected %d commits, got %d", author, len(batch), len(entries))
		}
		shas, authors := make([]string, len(entries)), make([]string, len(entries))
		for i, entry := range entries {
			shas[i], authors[i] = entry.SHA, entry.Author
		}
		if _, err := tx.ExecContext(ctx, `UPDATE artifacts a SET `+author+` = c.author
			FROM unnest($1::text[], $2::text[]) AS c(sha, author)
			WHERE a.`+commit+` = c.sha AND a.`+author+` = ''`,
			pq.Array(shas), pq.Array(authors)); err != nil {
			return unavailable(err)
		}
	}
	return nil
}
