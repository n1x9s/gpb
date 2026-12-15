package checks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Adapter runs the pinned local Python precheck adapter as a bounded
// subprocess. It never logs or returns book contents, context or adapter
// stderr; only a validated precheck result can leave this package.
type Adapter struct {
	Dir     string
	Python  string
	Timeout time.Duration
}

func (a Adapter) Run(ctx context.Context, in PrecheckInput) (PrecheckResult, error) {
	if len(in.Content) == 0 || len(in.Content) > MaxBytes {
		return FailurePrecheck(in, "input_too_large", "Размер XLSX превышает допустимый предел."), nil
	}
	if strings.TrimSpace(a.Dir) == "" {
		return FailurePrecheck(in, "precheck_unavailable", "Предварительная проверка недоступна: адаптер не настроен."), nil
	}
	python := a.Python
	if strings.TrimSpace(python) == "" {
		python = "python3"
	}
	contextObject, err := adapterContext(in.Context, in)
	if err != nil {
		return FailurePrecheck(in, "invalid_context", "Некорректный контекст предварительной проверки."), nil
	}
	envelope := map[string]any{
		"task_id":                in.TaskID,
		"version_id":             in.VersionID,
		"context_version":        in.ContextVersion,
		"expected_initiative_id": in.InitiativeID,
		"expected_sha256":        in.SourceSHA256,
		"context":                contextObject,
	}
	request, err := json.Marshal(envelope)
	if err != nil {
		return FailurePrecheck(in, "invalid_context", "Некорректный контекст предварительной проверки."), nil
	}
	if len(request) > MaxPrecheckRequest {
		return FailurePrecheck(in, "request_too_large", "Размер контекста превышает допустимый предел."), nil
	}
	dir, err := os.MkdirTemp("", "gpb-precheck-")
	if err != nil {
		return FailurePrecheck(in, "temporary_storage_failure", "Не удалось подготовить файл для обработки."), nil
	}
	defer os.RemoveAll(dir)
	inputPath := filepath.Join(dir, "source.xlsx")
	requestPath := filepath.Join(dir, "request.json")
	outputPath := filepath.Join(dir, "result.json")
	if err = os.WriteFile(inputPath, in.Content, 0o600); err != nil {
		return FailurePrecheck(in, "temporary_storage_failure", "Не удалось подготовить файл для обработки."), nil
	}
	if err = os.WriteFile(requestPath, request, 0o600); err != nil {
		return FailurePrecheck(in, "temporary_storage_failure", "Не удалось подготовить файл для обработки."), nil
	}
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, python, "-m", "gpb_precheck_adapter", inputPath, requestPath, outputPath)
	cmd.Dir = a.Dir
	env := os.Environ()
	env = append(env,
		"PYTHONPATH="+prependPath(a.Dir, os.Getenv("PYTHONPATH")),
		"PYTHONDONTWRITEBYTECODE=1",
		"TMPDIR="+dir,
	)
	cmd.Env = env
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	runErr := cmd.Run()
	if runCtx.Err() == context.DeadlineExceeded {
		return FailurePrecheck(in, "precheck_timeout", "Превышено время предварительной проверки."), nil
	}
	if ctx.Err() != nil {
		return FailurePrecheck(in, "precheck_canceled", "Предварительная проверка отменена."), nil
	}
	exitCode := 0
	if runErr != nil {
		var exit *exec.ExitError
		if !errors.As(runErr, &exit) {
			return FailurePrecheck(in, "precheck_unavailable", "Предварительная проверка недоступна."), nil
		}
		exitCode = exit.ExitCode()
		if exitCode != 1 {
			return FailurePrecheck(in, "precheck_adapter_failed", "Технический сбой адаптера предварительной проверки."), nil
		}
	}
	info, err := os.Lstat(outputPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > MaxPrecheckOutput {
		return FailurePrecheck(in, "precheck_adapter_failed", "Адаптер не создал корректный результат предварительной проверки."), nil
	}
	output, err := os.Open(outputPath)
	if err != nil {
		return FailurePrecheck(in, "precheck_adapter_failed", "Адаптер не создал корректный результат предварительной проверки."), nil
	}
	data, readErr := io.ReadAll(io.LimitReader(output, MaxPrecheckOutput+1))
	output.Close()
	if readErr != nil || len(data) == 0 || len(data) > MaxPrecheckOutput {
		return FailurePrecheck(in, "precheck_adapter_failed", "Адаптер не создал корректный результат предварительной проверки."), nil
	}
	result, err := ValidatePrecheckOutput(data, in)
	if err != nil {
		return FailurePrecheck(in, "invalid_precheck_result", "Некорректный результат предварительной проверки."), nil
	}
	if (exitCode == 0 && result.Status == "processing_failed") || (exitCode == 1 && result.Status != "processing_failed") {
		return FailurePrecheck(in, "invalid_precheck_result", "Некорректный результат предварительной проверки."), nil
	}
	return result, nil
}

func adapterContext(raw json.RawMessage, in PrecheckInput) (map[string]any, error) {
	obj := map[string]any{}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&obj); err != nil {
			return nil, err
		}
		if obj == nil {
			return nil, fmt.Errorf("context must be an object")
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			return nil, fmt.Errorf("context must be one object")
		}
	}
	if sources, ok := obj["context_sources"].(map[string]any); ok {
		for _, value := range sources {
			items, ok := value.([]any)
			if !ok {
				continue
			}
			for _, rawItem := range items {
				item, ok := rawItem.(map[string]any)
				if !ok {
					continue
				}
				item["context_version"] = in.ContextVersion
				if binding, ok := item["resolves"].(map[string]any); ok {
					binding["version_id"] = in.VersionID
					binding["source_sha256"] = in.SourceSHA256
				}
			}
		}
	}
	if selections, ok := obj["selection"].(map[string]any); ok {
		for _, rawChoice := range selections {
			choice, ok := rawChoice.(map[string]any)
			if !ok {
				continue
			}
			choice["version_id"] = in.VersionID
			choice["context_version"] = in.ContextVersion
			choice["source_sha256"] = in.SourceSHA256
		}
	}
	return obj, nil
}

func prependPath(first, rest string) string {
	if strings.TrimSpace(rest) == "" {
		return first
	}
	return first + string(os.PathListSeparator) + rest
}
