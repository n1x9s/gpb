package registry

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/n1x9s/gpb/internal/checks"
)

func (w Worker) compareRegistry(ctx context.Context, j job) (checks.Novelty, error) {
	var card checks.Card
	var candidates []checks.Card
	if err := w.DB.QueryRow(ctx, "SELECT card,candidates FROM runs WHERE id=$1", j.ID).Scan(&card, &candidates); err != nil {
		return checks.Novelty{}, err
	}
	result := checks.Novelty{Source: "registry", Status: "new", Matches: []checks.Match{}}
	for start := 0; start < len(candidates); start += checks.ComparisonBatch {
		name := fmt.Sprintf("novelty/batch-%04d", start/checks.ComparisonBatch+1)
		var batch checks.Novelty
		err := w.DB.QueryRow(ctx, "SELECT data FROM checkpoints WHERE run_id=$1 AND step=$2", j.ID, name).Scan(&batch)
		if errors.Is(err, pgx.ErrNoRows) {
			batch, err = w.Model.Novelty(ctx, card, candidates[start:min(start+checks.ComparisonBatch, len(candidates))])
			if err != nil {
				return checks.Novelty{}, err
			}
			err = pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
				var owned bool
				if e := tx.QueryRow(ctx, "SELECT coalesce(lease_token=$2 AND lease_until>clock_timestamp() AND status='running',false) FROM runs WHERE id=$1 FOR UPDATE", j.ID, j.Token).Scan(&owned); e != nil {
					return e
				}
				if !owned {
					return errLease
				}
				if e := checkpoint(ctx, tx, j.ID, name, batch); e != nil {
					return e
				}
				return event(ctx, tx, j.Initiative, j.Version, j.ID, "worker", "", "candidates_compared", "Сохранено сравнение группы инициатив.", map[string]any{"batch": name, "compared": batch.Compared, "decisions": batch.Comparisons, "model": w.Model.Model})
			})
		}
		if err != nil {
			return checks.Novelty{}, err
		}
		result.Compared += batch.Compared
		result.Source = batch.Source
		result.Matches = append(result.Matches, batch.Matches...)
		result.Comparisons = append(result.Comparisons, batch.Comparisons...)
	}
	if len(result.Matches) > 0 {
		result.Status = "similar"
	}
	return result, nil
}
