package checks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/n1x9s/gpb/internal/domain"
)

// TestMatrixAcceptance exercises real workbook extraction and projection.
// Only use the synthetic §12 books. GPB_QWEN_URL opts into sending scoped
// workbook data to the configured endpoint. Without it this runs offline.
// GPB_MATRIX_DIR and GPB_MATRIX_RESULTS should be absolute paths.
// Use -run '^TestMatrixAcceptance$/^T01$' for one case and -timeout 60m for all.
// T12/T13 are process tests; see TestLiveRegistryPipeline and
// TestRecoveryAndTechnicalFailure in internal/integration.
// A successful harness run means execution succeeded, not that every
// methodology criterion passed. Compare the artifacts to the external oracle.
func TestMatrixAcceptance(t *testing.T) {
	dir := os.Getenv("GPB_MATRIX_DIR")
	if dir == "" {
		t.Skip("Set GPB_MATRIX_DIR to the directory of T01.xlsx through T22.xlsx")
	}
	results := os.Getenv("GPB_MATRIX_RESULTS")
	if results != "" {
		if err := os.MkdirAll(results, 0700); err != nil {
			t.Fatal(err)
		}
	}
	model := Model{Model: "qwen3.8:27b", BaseURL: os.Getenv("GPB_QWEN_URL")}
	for n := 1; n <= 22; n++ {
		id := fmt.Sprintf("T%02d", n)
		t.Run(id, func(t *testing.T) {
			start := time.Now()
			stage := "idea"
			switch n {
			case 7, 8, 9, 16, 17, 19, 20, 22:
				stage = "implemented"
			case 21:
				stage = "pilot"
			}
			record := map[string]any{"case": id, "stage": stage, "method": MethodVersion, "finance": nil, "model_called": false}
			defer func() {
				record["elapsed_ms"] = time.Since(start).Milliseconds()
				if results != "" {
					data, err := json.MarshalIndent(record, "", "  ")
					if err != nil {
						t.Error(err)
						return
					}
					if err = os.WriteFile(filepath.Join(results, id+".json"), data, 0600); err != nil {
						t.Error(err)
					}
				}
			}()
			check := func(step string, err error) {
				t.Helper()
				if err != nil {
					record["failed_step"] = step
					record["error"] = err.Error()
					if p, ok := err.(*Problem); ok {
						record["error_code"] = p.Code
					}
					t.Fatal(step, err)
				}
			}
			name := id + ".xlsx"
			data, err := os.ReadFile(filepath.Join(dir, name))
			check("read", err)
			book, err := ParseWorkbook(name, data)
			check("parse", err)
			book.SHA256 = domain.Digest(data)
			record["sha256"] = book.SHA256
			record["sheets"] = book.Sheets
			title := "Оценка инициативы"
			for _, cell := range book.Cells {
				if cell.Value != "" && cell.Number == "" && cell.Formula == "" {
					title = cell.Value
					break
				}
			}
			in := PrecheckInput{TaskID: "task", VersionID: "v", ContextVersion: "ctx", InitiativeID: "i", SourceSHA256: book.SHA256, Content: data}
			in.Context, err = json.Marshal(map[string]any{"initiative": map[string]any{
				"initiative_id": in.InitiativeID, "name": title, "confirmed": true, "provenance": "Тестовый автор",
				"scope": map[string]any{"mode": "whole_workbook", "confirmed": true, "provenance": "Одна инициатива в книге"},
			}})
			check("context", err)
			pre, err := (Adapter{Dir: "../../python-adapter"}).Run(t.Context(), in)
			check("adapter", err)
			record["precheck"] = pre.Status
			record["gate_policy"] = pre.RulesVersion
			var pub struct {
				Questions json.RawMessage `json:"questions"`
			}
			check("precheck_result", json.Unmarshal(pre.Public, &pub))
			record["questions"] = pub.Questions
			if pre.Status != "ready_for_ai" {
				if pre.Error != nil {
					record["precheck_error"] = pre.Error
				}
				check("precheck", fmt.Errorf("%s: %s", pre.Status, pub.Questions))
			}
			scoped, err := FinanceBook(book, in, pre.Public, pre.AIInput)
			check("scope", err)
			if len(scoped.Cells) == 0 {
				check("scope", fmt.Errorf("empty selection"))
			}
			record["cells"] = len(scoped.Cells)
			findings := matrixMath(scoped)
			record["math"] = append([]Finding{}, findings...)
			t.Logf("cells=%d math=%+v", len(scoped.Cells), findings)
			if n == 12 || n == 13 {
				record["process_test"] = map[int]string{12: "TestLiveRegistryPipeline", 13: "TestRecoveryAndTechnicalFailure"}[n]
				return
			}
			if model.BaseURL == "" {
				return
			}
			record["model_called"] = true
			record["model"] = model.Model
			report, err := model.Finance(t.Context(), domain.Card{Title: title, Stage: stage, Department: "Аналитика", Description: "Проверка расчёта по приложенному файлу."}, scoped)
			check("finance", err)
			record["finance"] = report
			t.Logf("finance=%s returned=%t", report.Status, report.AutoReturned)
		})
	}
}
