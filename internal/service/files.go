package service

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"github.com/n1x9s/gpb/internal/storage"
)

type Files struct {
	Repo    postgres.Files
	Archive storage.Archive
}

type Upload struct {
	Name    string
	Content []byte
	Base    *string
}

type Download struct {
	File    domain.File
	Content []byte
}

func (s Files) Upload(ctx context.Context, r domain.Request, id string, in Upload) (domain.Accepted, error) {
	var empty domain.Accepted
	owner, err := s.Repo.Owner(ctx, id)
	if err != nil {
		return empty, err
	}
	if !r.User.CanWrite(owner) {
		return empty, domain.ErrForbidden
	}
	name := filepath.Base(strings.ReplaceAll(in.Name, "\\", "/"))
	if len(name) > 240 {
		return empty, domain.NewError(domain.Unprocessable, "invalid_filename", "Имя файла слишком длинное.")
	}
	base := ""
	if in.Base != nil {
		base = *in.Base
		if base == "null" {
			base = ""
		}
		if base != "" && !domain.ValidID(base) {
			return empty, domain.NewError(domain.Unprocessable, "invalid_version", "Проверьте base_version_id.")
		}
	}
	book, err := checks.ParseWorkbook(name, in.Content)
	if err != nil {
		slog.Info("Excel отклонён", "request_id", r.RequestID, "initiative_id", id, "reason", err.Error())
		return empty, err
	}
	hash := domain.Digest(in.Content)
	book.SHA256 = hash
	return command(ctx, s.Repo, r, []any{name, hash, in.Base != nil, base}, func(tx postgres.Tx) (domain.Accepted, error) {
		c, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		if !r.User.CanWrite(c.Owner) {
			return empty, domain.ErrForbidden
		}
		if in.Base == nil {
			base = c.Version
		} else if base != "" && base != c.Version {
			ok, e := tx.VersionBelongs(ctx, base, id)
			if e != nil {
				return empty, e
			}
			if !ok {
				return empty, domain.NewError(domain.Conflict, "base_version_conflict", "Базовая версия не принадлежит инициативе.")
			}
		}
		version := domain.NewID()
		f := domain.File{ID: version, Initiative: id, Filename: name, Key: "initiatives/" + id + "/versions/" + version + strings.ToLower(filepath.Ext(name)), Hash: hash, Owner: r.User.ID, Size: len(in.Content)}
		if err = tx.InsertVersion(ctx, f, base, book, in.Content); err != nil {
			return empty, err
		}
		run, err := tx.NewRun(ctx, c.Card, version, r.User.ID, "publish")
		if err != nil {
			return empty, err
		}
		summary := map[string]any{"filename": name, "size_bytes": f.Size, "sha256": hash, "sheets": book.Sheets, "cells": len(book.Cells)}
		if err = tx.Checkpoint(ctx, run, "intake", summary); err != nil {
			return empty, err
		}
		result := domain.Accepted{Task: run, Version: version, Initiative: id, Status: "queued", Publication: "pending", URL: "/api/v1/tasks/" + run}
		return result, audit(ctx, tx, r, id, version, run, "file_accepted", "Excel принят и прочитан. Файл и задача сохранены.", summary)
	})
}

func (s Files) Version(ctx context.Context, u domain.User, id string) (*domain.FileVersion, error) {
	v, err := s.Repo.Version(ctx, id)
	if err != nil {
		return nil, err
	}
	a, err := s.Repo.Access(ctx, v.Data.InitiativeID, u)
	if err != nil {
		return nil, err
	}
	if !a.Sensitive(u) && !(u.Role == domain.Manager && !v.Draft) {
		return nil, domain.ErrForbidden
	}
	return v.Data, nil
}

func (s Files) Download(ctx context.Context, u domain.User, id string) (Download, error) {
	var out Download
	f, err := s.Repo.File(ctx, id)
	if err != nil {
		return out, err
	}
	a, err := s.Repo.Access(ctx, f.Initiative, u)
	if err != nil {
		return out, err
	}
	if !a.Sensitive(u) {
		return out, domain.ErrForbidden
	}
	data, err := s.Archive.Read(f.Key, f.Hash)
	if err != nil || len(data) != f.Size {
		data, err = s.Repo.Payload(ctx, id)
		if err != nil {
			return out, err
		}
		if domain.Digest(data) != f.Hash {
			return out, domain.NewError(domain.Unavailable, "integrity_error", "Не удалось подтвердить целостность исходного файла.")
		}
	}
	return Download{File: f, Content: data}, nil
}
