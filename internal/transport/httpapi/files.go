package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/service"
)

func (s *Server) upload(w http.ResponseWriter, r *http.Request, u domain.User) error {
	r.Body = http.MaxBytesReader(w, r.Body, checks.MaxBytes+(256<<10))
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return domain.NewError(domain.TooLarge, "file_too_large", "Размер файла превышает 12 МиБ.")
		}
		return domain.NewError(domain.Invalid, "invalid_multipart", "Загрузите Excel в поле file формы multipart/form-data.")
	}
	defer r.MultipartForm.RemoveAll()
	if len(r.MultipartForm.File["file"]) != 1 {
		return domain.NewError(domain.Invalid, "missing_file", "Передайте один Excel в поле file.")
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		return domain.NewError(domain.Invalid, "missing_file", "Выберите файл Excel.")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, checks.MaxBytes+1))
	if err != nil {
		return domain.NewError(domain.Invalid, "upload_interrupted", "Загрузка прервалась. Отправьте файл ещё раз.")
	}
	in := service.Upload{Name: header.Filename, Content: data}
	if _, present := r.MultipartForm.Value["base_version_id"]; present {
		base := r.FormValue("base_version_id")
		in.Base = &base
	}
	result, err := s.files.Upload(r.Context(), request(r, u, http.StatusAccepted), r.PathValue("id"), in)
	return reply(w, http.StatusAccepted, result, err)
}

func (s *Server) version(w http.ResponseWriter, r *http.Request, u domain.User) error {
	result, err := s.files.Version(r.Context(), u, r.PathValue("id"))
	return reply(w, http.StatusOK, result, err)
}

func (s *Server) download(w http.ResponseWriter, r *http.Request, u domain.User) error {
	result, err := s.files.Download(r.Context(), u, r.PathValue("id"))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": result.File.Filename}))
	w.Header().Set("ETag", strconv.Quote(result.File.Hash))
	_, err = w.Write(result.Content)
	return err
}
