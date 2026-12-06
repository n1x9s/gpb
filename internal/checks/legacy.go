package checks

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"os/exec"
	"time"
)

//go:embed legacy.py
var legacyReader string

func parseBIFF(stream, data []byte) (Book, error) {
	// FILEPASS is in the workbook-global stream, before the sheet substreams.
	for pos := 0; pos+4 <= len(stream); {
		kind := binary.LittleEndian.Uint16(stream[pos:])
		size := int(binary.LittleEndian.Uint16(stream[pos+2:]))
		pos += 4
		if pos+size > len(stream) {
			return Book{}, damaged()
		}
		if kind == 0x2f {
			return Book{}, Invalid("encrypted_file", "Снимите пароль на открытие книги .xls.")
		}
		if kind == 0x0a {
			break
		}
		pos += size
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-I", "-c", legacyReader)
	cmd.Stdin = bytes.NewReader(data)
	result, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			switch e.ExitCode() {
			case 2:
				return Book{}, damaged()
			case 3:
				return Book{}, limitError()
			case 4:
				return Book{}, emptyBook()
			}
		}
		return Book{}, Invalid("reader_unavailable", "Не удалось запустить обработчик формата .xls. Можно пересохранить книгу в .xlsx.")
	}
	var b Book
	if err = json.Unmarshal(result, &b); err != nil {
		return Book{}, damaged()
	}
	return b, nil
}
