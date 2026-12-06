"""Read a binary Excel workbook while retaining BIFF8 formula evidence."""
import io
import json
import struct
import sys
import xlrd
from xlrd.formula import decompile_formula, FMLA_TYPE_CELL

def formulas(book, sheet_index):
    result = {}
    if book.biff_version < 50:
        return result
    cursor = book._sh_abs_posn[sheet_index]
    while cursor + 4 <= len(book.mem):
        code, size = struct.unpack_from("<HH", book.mem, cursor)
        cursor += 4
        if code == 0x0A:
            break
        if cursor + size > len(book.mem):
            raise ValueError("Incomplete record")
        if code == 0x06 and size >= 22:
            row, col = struct.unpack_from("<HH", book.mem, cursor)
            length = struct.unpack_from("<H", book.mem, cursor + 20)[0]
            tokens = book.mem[cursor + 22:cursor + 22 + length]
            try:
                expr = decompile_formula(book, tokens, length, FMLA_TYPE_CELL, row, col)
            except (ValueError, KeyError, IndexError, AssertionError, xlrd.XLRDError):
                expr = None
            result[row, col] = expr or ""
        cursor += size
    return result

def main():
    book = xlrd.open_workbook(file_contents=sys.stdin.buffer.read(), on_demand=True,
                              ragged_rows=True, logfile=io.StringIO())
    sheets = book.sheet_names()
    if len(sheets) > 100:
        sys.exit(3)
    cells = []
    text_size = 0
    for i, name in enumerate(sheets):
        sheet = book.sheet_by_index(i)
        exprs = formulas(book, i)
        for row in range(sheet.nrows):
            for col in range(sheet.row_len(row)):
                cell = sheet.cell(row, col)
                expr = exprs.get((row, col))
                if cell.ctype in (xlrd.XL_CELL_EMPTY, xlrd.XL_CELL_BLANK) and expr is None:
                    continue
                value = str(cell.value)
                item = {"sheet": name, "cell": xlrd.cellname(row, col), "value": value}
                if cell.ctype == xlrd.XL_CELL_NUMBER:
                    item["number"] = value
                elif cell.ctype == xlrd.XL_CELL_DATE:
                    item["value"] = xlrd.xldate.xldate_as_datetime(cell.value, book.datemode).isoformat()
                elif cell.ctype == xlrd.XL_CELL_ERROR:
                    item["excel_error"] = xlrd.error_text_from_code.get(cell.value, "#VALUE!")
                if expr is not None:
                    if expr:
                        item["formula"] = expr
                    else:
                        item["formula_unreadable"] = True
                if not item["value"].strip() and expr is None:
                    continue
                text_size += len((item["value"] + (expr or "")).encode())
                cells.append(item)
                if len(cells) > 5000 or text_size > 180000:
                    sys.exit(3)
    if not cells:
        sys.exit(4)
    json.dump({"sheets": sheets, "cells": cells}, sys.stdout, ensure_ascii=False, allow_nan=False)

try:
    main()
except (xlrd.XLRDError, ValueError, IndexError, KeyError, AssertionError, struct.error,
        UnicodeError, OverflowError):
    sys.exit(2)
