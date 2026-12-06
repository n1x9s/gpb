package registry

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/n1x9s/gpb/internal/checks"
)

func (s *Server) upload(w http.ResponseWriter, r *http.Request, u User) error {
	ctx := r.Context()
	id := r.PathValue("id")
	var owner string
	if err := s.DB.QueryRow(ctx, "SELECT created_by FROM initiatives WHERE id=$1", id).Scan(&owner); err != nil {
		return err
	}
	if !u.canWrite(owner) {
		return denied()
	}
	r.Body = http.MaxBytesReader(w, r.Body, checks.MaxBytes+(256<<10))
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			return fail(413, "file_too_large", "Размер файла превышает 12 МиБ.")
		}
		return fail(400, "invalid_multipart", "Загрузите Excel в поле file формы multipart/form-data.")
	}
	defer r.MultipartForm.RemoveAll()
	if len(r.MultipartForm.File["file"]) != 1 {
		return fail(400, "missing_file", "Передайте один Excel в поле file.")
	}
	f, header, err := r.FormFile("file")
	if err != nil {
		return fail(400, "missing_file", "Выберите файл Excel.")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, checks.MaxBytes+1))
	if err != nil {
		return fail(400, "upload_interrupted", "Загрузка прервалась. Отправьте файл ещё раз.")
	}
	name := filepath.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	if len(name) > 240 {
		return fail(422, "invalid_filename", "Имя файла слишком длинное.")
	}
	book, err := checks.ParseWorkbook(name, data)
	if err != nil {
		var p *checks.Problem
		if errors.As(err, &p) {
			status := 422
			if p.Code == "file_too_large" || p.Code == "workbook_limit" {
				status = 413
			}
			if p.Code == "not_excel" {
				status = 415
			}
			if p.Code == "reader_unavailable" {
				status = 503
			}
			return fail(status, p.Code, p.Message)
		}
		return err
	}
	baseProvided := r.MultipartForm.Value["base_version_id"] != nil
	base := r.FormValue("base_version_id")
	if base == "null" {
		base = ""
	}
	if base != "" && !uuidPattern.MatchString(base) {
		return fail(422, "invalid_version", "Проверьте base_version_id.")
	}
	hash := digest(data)
	book.SHA256 = hash
	return s.mutate(w, r, u, []any{name, hash, baseProvided, base}, func(tx pgx.Tx) (int, any, error) {
		c, err := lockCard(ctx, tx, id)
		if err != nil {
			return 0, nil, err
		}
		if !u.canWrite(c.Owner) {
			return 0, nil, denied()
		}
		if !baseProvided {
			base = c.Version
		} else if base != "" && base != c.Version {
			var belongs bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM file_versions WHERE id=$1 AND initiative_id=$2)", base, id).Scan(&belongs); err != nil {
				return 0, nil, err
			}
			if !belongs {
				return 0, nil, fail(409, "base_version_conflict", "Базовая версия не принадлежит инициативе.")
			}
		}
		version := uuid()
		key := "initiatives/" + id + "/versions/" + version + strings.ToLower(filepath.Ext(name))
		_, err = tx.Exec(ctx, `INSERT INTO file_versions(id,initiative_id,base_version_id,filename,size_bytes,sha256,uploaded_by,storage_key,workbook) VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9)`, version, id, base, name, len(data), hash, u.ID, key, book)
		if err != nil {
			return 0, nil, err
		}
		if _, err = tx.Exec(ctx, "INSERT INTO file_payloads(version_id,content) VALUES($1,$2)", version, data); err != nil {
			return 0, nil, err
		}
		run, err := newRun(ctx, tx, c.Card, version, u.ID, "publish")
		if err != nil {
			return 0, nil, err
		}
		summary := map[string]any{"filename": name, "size_bytes": len(data), "sha256": hash, "sheets": book.Sheets, "cells": len(book.Cells)}
		if err = checkpoint(ctx, tx, run, "intake", summary); err != nil {
			return 0, nil, err
		}
		err = event(ctx, tx, id, version, run, u.ID, r.Header.Get("X-Request-ID"), "file_accepted", "Excel принят и прочитан. Файл и задача сохранены.", summary)
		return 202, map[string]any{"initiative_id": id, "version_id": version, "task_id": run, "publication_status": "pending", "processing_status": "queued", "status_url": "/api/v1/tasks/" + run}, err
	})
}

func (s *Server) version(w http.ResponseWriter, r *http.Request, u User) error {
	var out json.RawMessage
	var owner string
	var draft bool
	err := s.DB.QueryRow(r.Context(), `SELECT to_jsonb(v)-'workbook'-'storage_key',i.created_by,v.version_no IS NULL FROM file_versions v JOIN initiatives i ON i.id=v.initiative_id WHERE v.id=$1`, r.PathValue("id")).Scan(&out, &owner, &draft)
	if err != nil {
		return err
	}
	if draft && !u.canReadFile(owner) {
		return denied()
	}
	respond(w, 200, out)
	return nil
}
func (s *Server) download(w http.ResponseWriter, r *http.Request, u User) error {
	var name, key, hash, owner string
	var n int
	ctx := r.Context()
	id := r.PathValue("id")
	err := s.DB.QueryRow(ctx, `SELECT filename,storage_key,sha256,size_bytes,i.created_by FROM file_versions v JOIN initiatives i ON i.id=v.initiative_id WHERE v.id=$1`, id).Scan(&name, &key, &hash, &n, &owner)
	if err != nil {
		return err
	}
	if !u.canReadFile(owner) {
		return denied()
	}
	data, err := os.ReadFile(filepath.Join(s.Files, key))
	if err != nil || len(data) != n || digest(data) != hash {
		if err = s.DB.QueryRow(ctx, "SELECT content FROM file_payloads WHERE version_id=$1", id).Scan(&data); err != nil {
			return err
		}
		if digest(data) != hash {
			return fail(503, "integrity_error", "Не удалось подтвердить целостность исходного файла.")
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("ETag", `"`+hash+`"`)
	_, err = w.Write(data)
	return err
}
