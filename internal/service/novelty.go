package service

import (
	"context"
	"fmt"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
)

func (p *Pipeline) compareRegistry(ctx context.Context, j domain.Job) (checks.Novelty, error) {
	card, candidates, err := p.Repo.Candidates(ctx, j.ID)
	if err != nil {
		return checks.Novelty{}, err
	}
	result := checks.Novelty{Source: "registry", Status: "new", Matches: []checks.Match{}}
	for start := 0; start < len(candidates); start += checks.ComparisonBatch {
		name := fmt.Sprintf("novelty/batch-%04d", start/checks.ComparisonBatch+1)
		batch, saved, err := p.Repo.Batch(ctx, j.ID, name)
		if err != nil {
			return checks.Novelty{}, err
		}
		if !saved {
			batch, err = p.Analyzer.Novelty(ctx, card, candidates[start:min(start+checks.ComparisonBatch, len(candidates))])
			if err != nil {
				return checks.Novelty{}, err
			}
			err = p.Repo.WithinTx(ctx, func(tx postgres.Tx) error {
				owned, e := tx.OwnsLease(ctx, j)
				if e != nil {
					return e
				}
				if !owned {
					return domain.ErrLease
				}
				if e = tx.Checkpoint(ctx, j.ID, name, batch); e != nil {
					return e
				}
				return tx.Audit(ctx, jobEvent(j, "candidates_compared", "Сохранено сравнение группы инициатив.", map[string]any{"batch": name, "compared": batch.Compared, "decisions": batch.Comparisons, "model": p.ModelName, "source": batch.Source}))
			})
			if err != nil {
				return checks.Novelty{}, err
			}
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
