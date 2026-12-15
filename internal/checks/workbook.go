package checks

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/richardlehane/mscfb"
	"github.com/xuri/excelize/v2"
)

const MaxBytes = 12 << 20
const maxExpanded = 96 << 20
const maxCells = 5000
const maxText = 180000

var oleHeader = []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}
var arithmetic = regexp.MustCompile(`^[\p{L}0-9_.$!'+*/():, %^-]+$`)
var formulaFunction = regexp.MustCompile(`(?i)([a-z_][a-z._0-9]*)\s*\(`)
var supportedFunctions = map[string]bool{"SUM": true, "ROUND": true, "ROUNDUP": true, "IFERROR": true, "MIN": true, "MAX": true, "ABS": true, "AVERAGE": true}
var excelFault = regexp.MustCompile(`^#(DIV/0!|REF!|VALUE!|N/A|NAME\?|NUM!|NULL!|SPILL!|CALC!)$`)

func ParseWorkbook(name string, data []byte) (Book, error) {
	var book Book
	if len(data) == 0 {
		return book, Invalid("empty_file", "Файл пуст. Загрузите Excel с расчётом.")
	}
	if len(data) > MaxBytes {
		return book, Invalid("file_too_large", "Размер файла превышает 12 МиБ.")
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".xlsx" && ext != ".xlsm" && ext != ".xls" {
		return book, Invalid("not_excel", "Ожидается книга Excel (.xlsx, .xlsm или .xls).")
	}
	if bytes.HasPrefix(data, oleHeader) {
		return parseOLE(ext, data)
	}
	if ext == ".xls" {
		return book, Invalid("damaged_file", "Файл не является читаемой книгой Excel формата .xls.")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		if !bytes.HasPrefix(data, []byte("PK")) {
			return book, Invalid("not_excel", "Содержимое файла не соответствует формату Excel.")
		}
		return book, Invalid("damaged_file", "Не удаётся открыть книгу Excel. Проверьте файл и загрузите его заново.")
	}
	if len(zr.File) > 8000 {
		return book, limitError()
	}
	var total uint64
	manifest, workbook := false, false
	for _, f := range zr.File {
		if f.Flags&1 != 0 {
			return book, Invalid("encrypted_file", "Снимите пароль на открытие книги и загрузите её заново.")
		}
		if f.UncompressedSize64 > maxExpanded || total > maxExpanded-f.UncompressedSize64 {
			return book, limitError()
		}
		total += f.UncompressedSize64
		manifest = manifest || f.Name == "[Content_Types].xml"
		workbook = workbook || f.Name == "xl/workbook.xml"
	}
	if !manifest || !workbook {
		return book, Invalid("not_excel", "В файле нет структуры книги Excel. Проверьте формат исходного файла.")
	}
	for _, part := range zr.File {
		if err := validatePart(part); err != nil {
			return book, damaged()
		}
	}
	opts := excelize.Options{UnzipSizeLimit: maxExpanded, UnzipXMLSizeLimit: 8 << 20}
	f, err := excelize.OpenReader(bytes.NewReader(data), opts)
	if err != nil {
		return book, damaged()
	}
	defer f.Close()
	book.Sheets = f.GetSheetList()
	if len(book.Sheets) > 100 {
		return Book{}, limitError()
	}
	textBytes := 0
	for _, sheet := range book.Sheets {
		rows, e := f.Rows(sheet)
		if e != nil {
			return Book{}, damaged()
		}
		e = readSheet(f, rows, sheet, &book, &textBytes)
		closeErr := rows.Close()
		if e != nil {
			return Book{}, e
		}
		if closeErr != nil {
			return Book{}, damaged()
		}
	}
	if len(book.Cells) == 0 {
		return Book{}, emptyBook()
	}
	if !refreshRanges(f, book.Cells) {
		return Book{}, damaged()
	}
	return book, nil
}
func validatePart(part *zip.File) error {
	r, err := part.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	if strings.HasSuffix(part.Name, ".xml") || strings.HasSuffix(part.Name, ".rels") {
		decoder := xml.NewDecoder(r)
		for {
			_, err := decoder.Token()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
	_, err = io.Copy(io.Discard, r)
	return err
}
func canRecalculate(formula string) bool {
	if len(formula) > 1000 || !arithmetic.MatchString(formula) {
		return false
	}
	for _, m := range formulaFunction.FindAllStringSubmatch(formula, -1) {
		if !supportedFunctions[strings.ToUpper(m[1])] {
			return false
		}
	}
	return true
}

func readSheet(f *excelize.File, rows *excelize.Rows, sheet string, book *Book, textBytes *int) error {
	rawOpts := excelize.Options{RawCellValue: true}
	position := 0
	for row := 1; rows.Next(); row++ {
		cols, err := rows.Columns(rawOpts)
		if err != nil {
			return damaged()
		}
		position += len(cols)
		if row > 250000 || position > 800000 {
			return limitError()
		}
		for col, raw := range cols {
			axis, _ := excelize.CoordinatesToCellName(col+1, row)
			formula, err := f.GetCellFormula(sheet, axis)
			if err != nil {
				return damaged()
			}
			if strings.TrimSpace(raw) == "" && formula == "" {
				continue
			}
			typ, err := f.GetCellType(sheet, axis)
			if err != nil {
				return damaged()
			}
			display, err := f.GetCellValue(sheet, axis)
			if err != nil {
				return damaged()
			}
			c := Cell{Ref: Ref{sheet, axis}, Value: display, Formula: formula}
			if typ == excelize.CellTypeError {
				c.Fault = raw
			}
			if formula != "" && canRecalculate(formula) {
				// Keep an Excel cached value when the formula engine does not support a function.
				calculated, calcErr := f.CalcCellValue(sheet, axis, rawOpts)
				if excelFault.MatchString(calculated) && (calculated == "#DIV/0!" || calculated == "#REF!" || calcErr == nil) {
					c.Fault = calculated
				}
				if calcErr == nil && calculated != "" {
					raw = calculated
					if c.Value == "" {
						c.Value = calculated
					}
				}
			}
			if typ == excelize.CellTypeNumber || typ == excelize.CellTypeUnset || formula != "" {
				if _, err := strconv.ParseFloat(raw, 64); err == nil {
					c.Number = raw
				}
			}
			*textBytes += len(c.Value) + len(c.Formula) + len(c.Number)
			if len(book.Cells) >= maxCells || *textBytes > maxText {
				return limitError()
			}
			book.Cells = append(book.Cells, c)
		}
	}
	if rows.Error() != nil {
		return damaged()
	}
	return nil
}
func damaged() *Problem {
	return Invalid("damaged_file", "Книга повреждена или её листы не читаются. Пересохраните исходный Excel.")
}
func emptyBook() *Problem {
	return Invalid("empty_file", "В книге нет заполненных ячеек или формул.")
}
func limitError() *Problem {
	return Invalid("workbook_limit", "Книга превышает лимит обработки. Допускаются до 100 листов, 5000 заполненных ячеек и 180 КБ текста и формул.")
}
func parseOLE(ext string, data []byte) (Book, error) {
	compound, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return Book{}, damaged()
	}
	var biff []byte
	for {
		entry, e := compound.Next()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return Book{}, damaged()
		}
		switch strings.ToLower(entry.Name) {
		case "encryptioninfo", "encryptedpackage":
			return Book{}, Invalid("encrypted_file", "Книга защищена паролем. Сохраните копию без пароля.")
		case "workbook", "book":
			biff, e = io.ReadAll(io.LimitReader(compound, MaxBytes+1))
			if e != nil {
				return Book{}, damaged()
			}
		}
	}
	if len(biff) == 0 || ext != ".xls" {
		return Book{}, damaged()
	}
	return parseBIFF(biff, data)
}

func (b Book) Index() map[Ref]Cell {
	idx := make(map[Ref]Cell, len(b.Cells))
	for _, c := range b.Cells {
		idx[c.Ref] = c
	}
	return idx
}
func (r Ref) String() string { return fmt.Sprintf("%s!%s", r.Sheet, r.Cell) }
