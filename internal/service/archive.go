package service

import (
	"context"
	"log/slog"
)

func (p *Pipeline) ReconcilePage(ctx context.Context, cursor string, limit int) (string, error) {
	files, err := p.Repo.PublishedFiles(ctx, cursor, limit)
	if err != nil {
		return cursor, err
	}
	for _, f := range files {
		cursor = f.ID
		present, e := p.Archive.Exists(f.Key)
		if e == nil && !present {
			var data []byte
			data, e = p.Repo.Payload(ctx, f.ID)
			if e == nil {
				e = p.Archive.Publish(f.Key, f.Hash, data)
			}
			if e == nil {
				slog.Info("Копия Excel восстановлена", "version_id", f.ID)
			}
		}
		if e != nil {
			slog.Warn("Восстановление копии Excel", "version_id", f.ID, "error", e)
		}
	}
	if len(files) < limit {
		return "", nil
	}
	return cursor, nil
}
