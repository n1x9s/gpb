package storage

import (
	"os"
	"path/filepath"

	"github.com/n1x9s/gpb/internal/domain"
)

type Archive interface {
	Publish(string, string, []byte) error
	Read(string, string) ([]byte, error)
	Exists(string) (bool, error)
}

type Directory struct{ Root string }

func (a Directory) Read(key, hash string) ([]byte, error) {
	if !filepath.IsLocal(key) {
		return nil, os.ErrInvalid
	}
	b, err := os.ReadFile(filepath.Join(a.Root, key))
	if err != nil {
		return nil, err
	}
	if domain.Digest(b) != hash {
		return nil, domain.NewError(domain.Unavailable, "integrity_error", "Нарушена целостность архивной копии.")
	}
	return b, nil
}

func (a Directory) Exists(key string) (bool, error) {
	if !filepath.IsLocal(key) {
		return false, os.ErrInvalid
	}
	_, e := os.Stat(filepath.Join(a.Root, key))
	if os.IsNotExist(e) {
		return false, nil
	}
	return e == nil, e
}

func (a Directory) Publish(key, hash string, content []byte) error {
	if !filepath.IsLocal(key) || domain.Digest(content) != hash {
		return domain.NewError(domain.Unavailable, "integrity_error", "Контрольная сумма исходного файла не совпала.")
	}
	path := filepath.Join(a.Root, key)
	verify := func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if domain.Digest(data) != hash {
			return domain.NewError(domain.Unavailable, "integrity_error", "Сохранённая копия Excel имеет другую контрольную сумму.")
		}
		return nil
	}
	if err := verify(); !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".publish-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(content); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Link(f.Name(), path); err != nil && !os.IsExist(err) {
		return err
	}
	return verify()
}
