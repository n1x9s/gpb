package checks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	MaxPrecheckRequest = 256 << 10
	MaxPrecheckOutput  = 4 << 20
)

type PrecheckError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PrecheckInput struct {
	TaskID         string
	InitiativeID   string
	VersionID      string
	ContextVersion string
	SourceSHA256   string
	Context        json.RawMessage
	Content        []byte
}

type PrecheckResult struct {
	Status       string
	RulesVersion string
	Public       json.RawMessage
	AIInput      json.RawMessage
	Error        *PrecheckError
}

type PrecheckRunner interface {
	Run(context.Context, PrecheckInput) (PrecheckResult, error)
}

// FailurePrecheck builds a contract-safe processing_failed view without any
// private packet or adapter details.
func FailurePrecheck(in PrecheckInput, code, message string) PrecheckResult {
	if strings.TrimSpace(code) == "" {
		code = "precheck_failed"
	}
	if strings.TrimSpace(message) == "" {
		message = "Не удалось выполнить предварительную проверку."
	}
	body := map[string]any{
		"schema_version":         "precheck-1.0",
		"adapter_schema_version": "adapter-1.0",
		"status":                 "processing_failed",
		"task_id":                in.TaskID,
		"version_id":             in.VersionID,
		"context_version":        in.ContextVersion,
		"initiative_id":          in.InitiativeID,
		"source_sha256":          in.SourceSHA256,
		"rules_version":          nil,
		"questions":              []any{},
		"draft_selection":        map[string]any{},
		"error":                  &PrecheckError{Code: code, Message: message},
	}
	raw, _ := json.Marshal(body)
	return PrecheckResult{
		Status: "processing_failed",
		Public: raw,
		Error:  &PrecheckError{Code: code, Message: message},
	}
}

// ValidatePrecheckOutput verifies the versioned contract produced by the
// adapter. Any mismatch, missing field or mixed schema fails closed.
func ValidatePrecheckOutput(data []byte, in PrecheckInput) (PrecheckResult, error) {
	if len(data) == 0 || len(data) > MaxPrecheckOutput {
		return PrecheckResult{}, fmt.Errorf("precheck output size is invalid")
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		return PrecheckResult{}, fmt.Errorf("precheck output is not an object")
	}
	for _, key := range []string{"schema_version", "adapter_schema_version", "status", "task_id", "version_id", "context_version", "initiative_id", "source_sha256", "rules_version", "questions", "draft_selection", "error", "ai_input"} {
		if _, ok := top[key]; !ok {
			return PrecheckResult{}, fmt.Errorf("missing field %s", key)
		}
	}
	var schema, adapterSchema, status string
	if !decodeString(top["schema_version"], &schema) || schema != "precheck-1.0" {
		return PrecheckResult{}, fmt.Errorf("unsupported precheck schema")
	}
	if !decodeString(top["adapter_schema_version"], &adapterSchema) || adapterSchema != "adapter-1.0" {
		return PrecheckResult{}, fmt.Errorf("unsupported adapter schema")
	}
	if !decodeString(top["status"], &status) {
		return PrecheckResult{}, fmt.Errorf("invalid status")
	}
	for key, want := range map[string]string{
		"task_id":         in.TaskID,
		"version_id":      in.VersionID,
		"context_version": in.ContextVersion,
		"initiative_id":   in.InitiativeID,
	} {
		var got string
		if !decodeString(top[key], &got) || got != want {
			return PrecheckResult{}, fmt.Errorf("identity mismatch in %s", key)
		}
	}
	if !isJSONNull(top["questions"]) && !isJSONArray(top["questions"]) {
		return PrecheckResult{}, fmt.Errorf("questions must be an array")
	}
	if !isJSONObject(top["draft_selection"]) {
		return PrecheckResult{}, fmt.Errorf("draft_selection must be an object")
	}
	var rules *string
	if !isJSONNull(top["rules_version"]) {
		var value string
		if !decodeString(top["rules_version"], &value) || strings.TrimSpace(value) == "" {
			return PrecheckResult{}, fmt.Errorf("invalid rules_version")
		}
		rules = &value
	}
	result := PrecheckResult{Status: status}
	if rules != nil {
		result.RulesVersion = *rules
	}
	public := sanitizePrecheck(top, in, status, rules)
	var err error
	switch status {
	case "processing_failed":
		var problem PrecheckError
		if isJSONNull(top["error"]) || json.Unmarshal(top["error"], &problem) != nil || strings.TrimSpace(problem.Code) == "" || strings.TrimSpace(problem.Message) == "" {
			return PrecheckResult{}, fmt.Errorf("processing_failed requires an error")
		}
		if !isJSONNull(top["ai_input"]) {
			return PrecheckResult{}, fmt.Errorf("processing_failed must not contain ai_input")
		}
		if sha, ok := optionalString(top["source_sha256"]); !ok || (sha != "" && sha != in.SourceSHA256 && !isSHA256(sha)) {
			return PrecheckResult{}, fmt.Errorf("invalid source_sha256")
		}
		result.Public, err = json.Marshal(public)
		if err != nil {
			return PrecheckResult{}, err
		}
		result.Error = &problem
		return result, nil
	case "needs_clarification":
		if !isJSONNull(top["error"]) {
			return PrecheckResult{}, fmt.Errorf("needs_clarification must not have error")
		}
		if !isJSONNull(top["ai_input"]) {
			return PrecheckResult{}, fmt.Errorf("needs_clarification must not contain ai_input")
		}
		if result.RulesVersion == "" {
			return PrecheckResult{}, fmt.Errorf("missing rules_version")
		}
		if sha, ok := optionalString(top["source_sha256"]); !ok || sha != in.SourceSHA256 {
			return PrecheckResult{}, fmt.Errorf("source hash mismatch")
		}
		var questions []json.RawMessage
		if !isJSONArray(top["questions"]) || json.Unmarshal(top["questions"], &questions) != nil || len(questions) == 0 {
			return PrecheckResult{}, fmt.Errorf("needs_clarification requires questions")
		}
		if raw, ok := top["discovery"]; ok && !isJSONNull(raw) {
			discovery, err := validateDiscovery(raw)
			if err != nil {
				return PrecheckResult{}, err
			}
			public["discovery"] = discovery
		}
		result.Public, err = json.Marshal(public)
		if err != nil {
			return PrecheckResult{}, err
		}
		return result, nil
	case "ready_for_ai":
		if !isJSONNull(top["error"]) {
			return PrecheckResult{}, fmt.Errorf("ready_for_ai must not have error")
		}
		if result.RulesVersion == "" {
			return PrecheckResult{}, fmt.Errorf("missing rules_version")
		}
		if sha, ok := optionalString(top["source_sha256"]); !ok || sha != in.SourceSHA256 {
			return PrecheckResult{}, fmt.Errorf("source hash mismatch")
		}
		var questions []json.RawMessage
		if !isJSONArray(top["questions"]) || json.Unmarshal(top["questions"], &questions) != nil || len(questions) != 0 {
			return PrecheckResult{}, fmt.Errorf("ready_for_ai must not contain questions")
		}
		if isJSONNull(top["ai_input"]) || !isJSONObject(top["ai_input"]) {
			return PrecheckResult{}, fmt.Errorf("ready_for_ai requires ai_input")
		}
		if err = validateAIInput(top["ai_input"], in, result.RulesVersion); err != nil {
			return PrecheckResult{}, err
		}
		var packet map[string]json.RawMessage
		if err = json.Unmarshal(top["ai_input"], &packet); err != nil {
			return PrecheckResult{}, err
		}
		for _, field := range []string{"imported", "estimates"} {
			if rows, ok := packet[field]; ok {
				public[field] = rows
			}
		}
		result.AIInput = append(json.RawMessage(nil), top["ai_input"]...)
		result.Public, err = json.Marshal(public)
		if err != nil {
			return PrecheckResult{}, err
		}
		return result, nil
	default:
		return PrecheckResult{}, fmt.Errorf("unknown status")
	}
}

// Copy only the documented discovery fields, never arbitrary adapter data.
// The endpoint further restricts this view to the initiative owner.
func validateDiscovery(raw json.RawMessage) (map[string]any, error) {
	invalid := func() (map[string]any, error) { return nil, fmt.Errorf("invalid discovery") }
	if len(raw) > 256<<10 {
		return invalid()
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil || !isJSONArray(top["sheets"]) || !isJSONArray(top["options"]) {
		return invalid()
	}
	var sheets []map[string]json.RawMessage
	var options []map[string]json.RawMessage
	if json.Unmarshal(top["sheets"], &sheets) != nil || json.Unmarshal(top["options"], &options) != nil || len(sheets) > 100 || len(options) > 100 {
		return invalid()
	}
	copyString := func(src map[string]json.RawMessage, dst map[string]any, key string, required bool) bool {
		raw, ok := src[key]
		if !ok {
			return !required
		}
		var val string
		if !decodeString(raw, &val) || len(val) > 4096 {
			return false
		}
		dst[key] = val
		return true
	}
	cleanSheets := make([]map[string]any, 0, len(sheets))
	for _, src := range sheets {
		dst := map[string]any{}
		if src == nil || !copyString(src, dst, "name", true) || !copyString(src, dst, "role", true) {
			return invalid()
		}
		cleanSheets = append(cleanSheets, dst)
	}
	cleanOptions := make([]map[string]any, 0, len(options))
	for _, src := range options {
		dst := map[string]any{}
		if src == nil || !copyString(src, dst, "title", true) || !copyString(src, dst, "sheet", true) || !copyString(src, dst, "range", true) || !copyString(src, dst, "summary", false) || !isJSONArray(src["values"]) || !isJSONArray(src["notes"]) {
			return invalid()
		}
		var values []map[string]json.RawMessage
		var notes []string
		if json.Unmarshal(src["values"], &values) != nil || json.Unmarshal(src["notes"], &notes) != nil || len(values) > 500 || len(notes) > 100 {
			return invalid()
		}
		cleanValues := make([]map[string]any, 0, len(values))
		for _, v := range values {
			item := map[string]any{}
			for _, key := range []string{"label", "cell", "value", "period", "unit"} {
				if v == nil || !copyString(v, item, key, true) {
					return invalid()
				}
			}
			cleanValues = append(cleanValues, item)
		}
		for _, note := range notes {
			if len(note) > 4096 {
				return invalid()
			}
		}
		dst["values"] = cleanValues
		dst["notes"] = notes
		if raw, ok := src["related"]; ok {
			var related []string
			if !isJSONArray(raw) || json.Unmarshal(raw, &related) != nil || len(related) > 100 {
				return invalid()
			}
			for _, v := range related {
				if strings.TrimSpace(v) == "" || len(v) > 4096 {
					return invalid()
				}
			}
			dst["related"] = related
		}
		cleanOptions = append(cleanOptions, dst)
	}
	return map[string]any{"sheets": cleanSheets, "options": cleanOptions}, nil
}

func sanitizePrecheck(top map[string]json.RawMessage, in PrecheckInput, status string, rules *string) map[string]any {
	public := map[string]any{
		"schema_version":         "precheck-1.0",
		"adapter_schema_version": "adapter-1.0",
		"status":                 status,
		"task_id":                in.TaskID,
		"version_id":             in.VersionID,
		"context_version":        in.ContextVersion,
		"initiative_id":          in.InitiativeID,
		"source_sha256":          in.SourceSHA256,
		"rules_version":          nil,
		"questions":              []any{},
		"draft_selection":        map[string]any{},
		"error":                  nil,
	}
	if rules != nil {
		public["rules_version"] = *rules
	}
	for _, key := range []string{"profile", "gate_policy", "comparison_groups", "composite_tables"} {
		if raw, ok := top[key]; ok && !isJSONNull(raw) {
			var value any
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			if dec.Decode(&value) == nil {
				public[key] = value
			}
		}
	}
	for _, key := range []string{"questions", "draft_selection", "error"} {
		if raw, ok := top[key]; ok {
			if key == "questions" && isJSONNull(raw) {
				public[key] = []any{}
				continue
			}
			var value any
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			if dec.Decode(&value) == nil {
				public[key] = value
			}
		}
	}
	if status == "processing_failed" {
		var sha *string
		if s, ok := optionalString(top["source_sha256"]); ok && s != "" {
			sha = &s
		}
		if sha != nil {
			public["source_sha256"] = *sha
		}
	}
	return public
}

func validateAIInput(raw json.RawMessage, in PrecheckInput, resultRules string) error {
	var input map[string]json.RawMessage
	if err := json.Unmarshal(raw, &input); err != nil || input == nil {
		return fmt.Errorf("ai_input is not an object")
	}
	var schema string
	if !decodeString(input["schema_version"], &schema) {
		return fmt.Errorf("ai_input schema missing")
	}
	for key, want := range map[string]string{
		"task_id":         in.TaskID,
		"version_id":      in.VersionID,
		"context_version": in.ContextVersion,
		"source_sha256":   in.SourceSHA256,
	} {
		var got string
		if !decodeString(input[key], &got) || got != want {
			return fmt.Errorf("ai_input identity mismatch in %s", key)
		}
	}
	if err := validateAIInitiative(input["initiative"], in.InitiativeID); err != nil {
		return err
	}
	if err := validateAIExtraction(input["extraction"], in); err != nil {
		return err
	}
	switch schema {
	case "ai-input-1.0":
		return validateAIInputV1(input, resultRules, in)
	case "ai-input-2.0":
		return validateAIInputV2(input, resultRules, in)
	default:
		return fmt.Errorf("unsupported ai_input schema %q", schema)
	}
}

func validateAIInitiative(raw json.RawMessage, initiativeID string) error {
	var initiative map[string]json.RawMessage
	if err := json.Unmarshal(raw, &initiative); err != nil || initiative == nil {
		return fmt.Errorf("ai_input initiative is invalid")
	}
	var id string
	if !decodeString(initiative["initiative_id"], &id) || id != initiativeID {
		return fmt.Errorf("ai_input initiative identity mismatch")
	}
	return nil
}

func validateAIExtraction(raw json.RawMessage, in PrecheckInput) error {
	var extraction map[string]json.RawMessage
	if err := json.Unmarshal(raw, &extraction); err != nil || extraction == nil {
		return fmt.Errorf("ai_input extraction is invalid")
	}
	var sha string
	if !decodeString(extraction["source_sha256"], &sha) || sha != in.SourceSHA256 {
		return fmt.Errorf("ai_input extraction hash mismatch")
	}
	for key, want := range map[string]string{"task_id": in.TaskID, "version_id": in.VersionID} {
		if raw, ok := extraction[key]; ok && !isJSONNull(raw) {
			var got string
			if !decodeString(raw, &got) || got != want {
				return fmt.Errorf("ai_input extraction identity mismatch")
			}
		}
	}
	var sheets []json.RawMessage
	if !isJSONArray(extraction["sheets"]) || json.Unmarshal(extraction["sheets"], &sheets) != nil || len(sheets) == 0 {
		return fmt.Errorf("ai_input extraction has no sheets")
	}
	if !isJSONArray(extraction["candidates"]) {
		return fmt.Errorf("ai_input extraction has no candidates array")
	}
	return nil
}

var (
	v1Required = []string{"schema_version", "task_id", "version_id", "source_sha256", "profile", "rules_version", "comparison_groups", "applied_requirements", "methodology", "rules_notice", "initiative", "areas", "context_version", "selected_fields", "context_sources", "irrelevant_features", "extraction", "note"}
	v2Required = []string{"schema_version", "task_id", "version_id", "source_sha256", "profile", "rules_version", "methodology_rules_version", "gate_policy", "initiative", "areas", "resolved_areas", "context_version", "methodology", "context_sources", "selection", "composite_tables", "irrelevant_features", "evidence", "extraction", "note"}
)

func requireExactKeys(input map[string]json.RawMessage, required []string) error {
	if len(input) != len(required) {
		return fmt.Errorf("ai_input field set does not match schema")
	}
	for _, key := range required {
		if _, ok := input[key]; !ok {
			return fmt.Errorf("ai_input missing %s", key)
		}
	}
	return nil
}

func validateAIInputV1(input map[string]json.RawMessage, resultRules string, in PrecheckInput) error {
	if err := requireExactKeys(input, v1Required); err != nil {
		return err
	}
	var profile, rules, notice, note string
	if !decodeString(input["profile"], &profile) || strings.TrimSpace(profile) == "" {
		return fmt.Errorf("v1 profile missing")
	}
	if !decodeString(input["rules_version"], &rules) || rules == "" || rules != resultRules {
		return fmt.Errorf("v1 rules mismatch")
	}
	if !decodeString(input["rules_notice"], &notice) {
		return fmt.Errorf("v1 rules_notice invalid")
	}
	if !decodeString(input["note"], &note) || strings.TrimSpace(note) == "" {
		return fmt.Errorf("v1 note missing")
	}
	if !isJSONArray(input["comparison_groups"]) || !isJSONArray(input["areas"]) {
		return fmt.Errorf("v1 arrays invalid")
	}
	if !isJSONObject(input["applied_requirements"]) || !isJSONObject(input["methodology"]) || !isJSONObject(input["context_sources"]) || !isJSONObject(input["irrelevant_features"]) {
		return fmt.Errorf("v1 objects invalid")
	}
	selected, ok := decodeObject(input["selected_fields"])
	if !ok || len(selected) == 0 {
		return fmt.Errorf("v1 selected_fields invalid")
	}
	expected, err := adapterContext(in.Context, in)
	if err != nil {
		return fmt.Errorf("v1 request context invalid")
	}
	expectedMethodology := any(map[string]any{})
	if value, ok := expected["methodology"]; ok && value != nil {
		if _, isObject := value.(map[string]any); isObject {
			expectedMethodology = value
		}
	}
	for field, want := range map[string]any{
		"profile":             expected["profile"],
		"initiative":          expected["initiative"],
		"areas":               expected["areas"],
		"methodology":         expectedMethodology,
		"context_sources":     expected["context_sources"],
		"irrelevant_features": expected["irrelevant_features"],
	} {
		if field == "areas" && want == nil {
			want = []any{}
		}
		if (field == "context_sources" || field == "irrelevant_features") && want == nil {
			want = map[string]any{}
		}
		if !rawEqualJSON(input[field], want) {
			return fmt.Errorf("v1 %s does not match request context", field)
		}
	}
	for key, entry := range selected {
		var item map[string]json.RawMessage
		if json.Unmarshal(entry, &item) != nil || item == nil {
			return fmt.Errorf("v1 selected field %s invalid", key)
		}
		var task, version, sha string
		if !decodeString(item["task_id"], &task) || task != in.TaskID {
			return fmt.Errorf("v1 selected field task mismatch")
		}
		if !decodeString(item["version_id"], &version) || version != in.VersionID {
			return fmt.Errorf("v1 selected field version mismatch")
		}
		if raw, ok := item["source_sha256"]; ok && !isJSONNull(raw) {
			if !decodeString(raw, &sha) || sha != in.SourceSHA256 {
				return fmt.Errorf("v1 selected field hash mismatch")
			}
		}
	}
	return nil
}

func validateAIInputV2(input map[string]json.RawMessage, resultRules string, in PrecheckInput) error {
	required := v2Required
	if raw, ok := input["imported"]; ok {
		required = append(append([]string{}, v2Required...), "imported")
		var rows []struct {
			Period        string `json:"period"`
			Income        *int64 `json:"income"`
			Expense       *int64 `json:"expense"`
			IncomeSource  string `json:"income_source"`
			Savings       *int64 `json:"savings,omitempty"`
			SavingsSource string `json:"savings_source,omitempty"`
			ExpenseSource string `json:"expense_source"`
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&rows) != nil || len(rows) == 0 {
			return fmt.Errorf("invalid money rows")
		}
		seen := map[string]bool{}
		const limit = 1<<53 - 1
		for _, r := range rows {
			if (r.Savings != nil) != (r.SavingsSource != "") || r.Savings != nil && (*r.Savings < 0 || *r.Savings > limit || r.SavingsSource == r.IncomeSource || r.SavingsSource == r.ExpenseSource) {
				return fmt.Errorf("invalid savings or source")
			}
			if r.Period == "" || seen[r.Period] || r.Income == nil || r.Expense == nil || *r.Expense < 0 || *r.Expense > limit || *r.Income > limit || *r.Income < -limit || r.IncomeSource == "" || r.ExpenseSource == "" {
				return fmt.Errorf("invalid money period, amount or source")
			}
			seen[r.Period] = true
		}
	}
	if _, ok := input["estimates"]; ok {
		required = append(append([]string{}, required...), "estimates")
	}
	if err := requireExactKeys(input, required); err != nil {
		return err
	}
	var rules, policy, methodologyRules, note string
	if !decodeString(input["rules_version"], &rules) || rules == "" || rules != resultRules {
		return fmt.Errorf("v2 rules mismatch")
	}
	if !decodeString(input["gate_policy"], &policy) || policy == "" || policy != rules {
		return fmt.Errorf("v2 gate policy mismatch")
	}
	if !decodeString(input["methodology_rules_version"], &methodologyRules) || strings.TrimSpace(methodologyRules) == "" {
		return fmt.Errorf("v2 methodology rules version missing")
	}
	if !decodeString(input["note"], &note) || strings.TrimSpace(note) == "" {
		return fmt.Errorf("v2 note missing")
	}
	if !isJSONNull(input["profile"]) {
		var profile string
		if !decodeString(input["profile"], &profile) {
			return fmt.Errorf("v2 profile invalid")
		}
	}
	if !isJSONNull(input["methodology"]) && !isJSONObject(input["methodology"]) {
		return fmt.Errorf("v2 methodology invalid")
	}
	for _, key := range []string{"context_sources", "selection", "irrelevant_features"} {
		if !isJSONObject(input[key]) {
			return fmt.Errorf("v2 %s invalid", key)
		}
	}
	if err := validateV2ContextSources(input["context_sources"], in); err != nil {
		return err
	}
	if err := validateV2Selection(input["selection"], in); err != nil {
		return err
	}
	for _, key := range []string{"areas", "resolved_areas", "composite_tables", "evidence"} {
		if !isJSONArray(input[key]) {
			return fmt.Errorf("v2 %s invalid", key)
		}
	}
	expected, err := adapterContext(in.Context, in)
	if err != nil {
		return fmt.Errorf("v2 request context invalid")
	}
	for field, want := range map[string]any{
		"profile":             expected["profile"],
		"initiative":          expected["initiative"],
		"methodology":         expected["methodology"],
		"context_sources":     expected["context_sources"],
		"selection":           expected["selection"],
		"irrelevant_features": expected["irrelevant_features"],
	} {
		if field == "context_sources" || field == "selection" || field == "irrelevant_features" {
			if want == nil {
				want = map[string]any{}
			}
		}
		if !rawEqualJSON(input[field], want) {
			return fmt.Errorf("v2 %s does not match request context", field)
		}
	}
	expectedAreas := any([]any{})
	if value, ok := expected["areas"]; ok && value != nil {
		expectedAreas = value
	}
	if !rawEqualJSON(input["areas"], expectedAreas) {
		return fmt.Errorf("v2 areas do not match request context")
	}
	if list, ok := expectedAreas.([]any); ok && len(list) > 0 {
		if !rawEqualJSON(input["resolved_areas"], expectedAreas) {
			return fmt.Errorf("v2 resolved_areas do not match request context")
		}
	}
	var sheets []struct {
		Name string `json:"name"`
	}
	var extraction map[string]json.RawMessage
	if json.Unmarshal(input["extraction"], &extraction) != nil || json.Unmarshal(extraction["sheets"], &sheets) != nil || len(sheets) == 0 {
		return fmt.Errorf("v2 extraction sheets invalid")
	}
	names := map[string]bool{}
	for _, sheet := range sheets {
		if strings.TrimSpace(sheet.Name) != "" {
			names[sheet.Name] = true
		}
	}
	var areas []map[string]json.RawMessage
	if json.Unmarshal(input["areas"], &areas) != nil {
		return fmt.Errorf("v2 areas invalid")
	}
	for _, area := range areas {
		if err := validateArea(area); err != nil {
			return err
		}
	}
	if json.Unmarshal(input["resolved_areas"], &areas) != nil || len(areas) == 0 {
		return fmt.Errorf("v2 resolved_areas invalid")
	}
	for _, area := range areas {
		if err := validateArea(area); err != nil {
			return err
		}
		var sheet string
		if !decodeString(area["sheet"], &sheet) || !names[sheet] {
			return fmt.Errorf("v2 resolved area sheet not present in extraction")
		}
	}
	if raw, ok := input["estimates"]; ok {
		return validateEstimates(raw, input["resolved_areas"])
	}
	return nil
}

func validateV2ContextSources(raw json.RawMessage, in PrecheckInput) error {
	sources, ok := decodeObject(raw)
	if !ok {
		return fmt.Errorf("v2 context_sources invalid")
	}
	for parameter, entriesRaw := range sources {
		var entries []map[string]json.RawMessage
		if !isJSONArray(entriesRaw) || json.Unmarshal(entriesRaw, &entries) != nil {
			return fmt.Errorf("v2 context source %s invalid", parameter)
		}
		for _, entry := range entries {
			if confirmed, ok := entry["confirmed"]; ok && !isJSONNull(confirmed) {
				var value bool
				if json.Unmarshal(confirmed, &value) != nil {
					return fmt.Errorf("v2 context source confirmed invalid")
				}
				if value {
					var version string
					if !decodeString(entry["context_version"], &version) || version != in.ContextVersion {
						return fmt.Errorf("v2 context source version mismatch")
					}
					var provenance string
					if !decodeString(entry["provenance"], &provenance) || strings.TrimSpace(provenance) == "" {
						return fmt.Errorf("v2 context source provenance missing")
					}
				}
			}
			if resolvesRaw, ok := entry["resolves"]; ok && !isJSONNull(resolvesRaw) {
				var binding map[string]json.RawMessage
				if json.Unmarshal(resolvesRaw, &binding) != nil || binding == nil {
					return fmt.Errorf("v2 context resolve binding invalid")
				}
				var version, sha string
				if !decodeString(binding["version_id"], &version) || version != in.VersionID {
					return fmt.Errorf("v2 context resolve version mismatch")
				}
				if !decodeString(binding["source_sha256"], &sha) || sha != in.SourceSHA256 {
					return fmt.Errorf("v2 context resolve hash mismatch")
				}
			}
		}
	}
	return nil
}

func validateV2Selection(raw json.RawMessage, in PrecheckInput) error {
	selection, ok := decodeObject(raw)
	if !ok {
		return fmt.Errorf("v2 selection invalid")
	}
	for parameter, entryRaw := range selection {
		var entry map[string]json.RawMessage
		if json.Unmarshal(entryRaw, &entry) != nil || entry == nil {
			return fmt.Errorf("v2 selection %s invalid", parameter)
		}
		for _, key := range []string{"version_id", "context_version", "source_sha256"} {
			if valueRaw, exists := entry[key]; exists && !isJSONNull(valueRaw) {
				var value, want string
				if !decodeString(valueRaw, &value) {
					return fmt.Errorf("v2 selection binding invalid")
				}
				switch key {
				case "version_id":
					want = in.VersionID
				case "context_version":
					want = in.ContextVersion
				case "source_sha256":
					want = in.SourceSHA256
				}
				if value != want {
					return fmt.Errorf("v2 selection %s binding mismatch", key)
				}
			}
		}
		var mode string
		if rawMode, exists := entry["mode"]; exists && !isJSONNull(rawMode) {
			if !decodeString(rawMode, &mode) || (mode != "single" && mode != "composite") {
				return fmt.Errorf("v2 selection mode invalid")
			}
		}
		if err := validateSelectionAudit(entry); err != nil {
			return err
		}
		if mode == "composite" {
			for _, key := range []string{"version_id", "context_version", "source_sha256"} {
				if _, exists := entry[key]; !exists {
					return fmt.Errorf("v2 composite selection missing %s", key)
				}
			}
			var selected []string
			if !isJSONArray(entry["selected_ids"]) || json.Unmarshal(entry["selected_ids"], &selected) != nil || len(selected) < 2 {
				return fmt.Errorf("v2 composite selection ids invalid")
			}
			seen := map[string]bool{}
			for _, id := range selected {
				if strings.TrimSpace(id) == "" || seen[id] {
					return fmt.Errorf("v2 composite selection ids invalid")
				}
				seen[id] = true
			}
			var rejected []string
			if json.Unmarshal(entry["rejected_ids"], &rejected) == nil {
				for _, id := range rejected {
					if seen[id] {
						return fmt.Errorf("v2 composite selection ids overlap")
					}
				}
			}
		} else {
			var selectedID string
			if !decodeString(entry["selected_id"], &selectedID) || strings.TrimSpace(selectedID) == "" {
				return fmt.Errorf("v2 selection selected_id missing")
			}
		}
	}
	return nil
}

func validateSelectionAudit(entry map[string]json.RawMessage) error {
	var confirmed bool
	if raw, ok := entry["confirmed"]; !ok || json.Unmarshal(raw, &confirmed) != nil || !confirmed {
		return fmt.Errorf("v2 selection must be confirmed")
	}
	var reason, provenance string
	if !decodeString(entry["reason"], &reason) || strings.TrimSpace(reason) == "" {
		return fmt.Errorf("v2 selection reason missing")
	}
	if !decodeString(entry["provenance"], &provenance) || strings.TrimSpace(provenance) == "" {
		return fmt.Errorf("v2 selection provenance missing")
	}
	var rejected []string
	if !isJSONArray(entry["rejected_ids"]) || json.Unmarshal(entry["rejected_ids"], &rejected) != nil {
		return fmt.Errorf("v2 selection rejected_ids invalid")
	}
	seen := map[string]bool{}
	for _, id := range rejected {
		if strings.TrimSpace(id) == "" || seen[id] {
			return fmt.Errorf("v2 selection rejected_ids invalid")
		}
		seen[id] = true
	}
	return nil
}

func validateArea(area map[string]json.RawMessage) error {
	var sheet, cellRange string
	if !decodeString(area["sheet"], &sheet) || strings.TrimSpace(sheet) == "" {
		return fmt.Errorf("area sheet missing")
	}
	if !decodeString(area["range"], &cellRange) || strings.TrimSpace(cellRange) == "" {
		return fmt.Errorf("area range missing")
	}
	return nil
}

func rawEqualJSON(raw json.RawMessage, want any) bool {
	var got any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&got); err != nil {
		return false
	}
	gotBytes, err := json.Marshal(got)
	if err != nil {
		return false
	}
	wantBytes, err := json.Marshal(want)
	if err != nil {
		return false
	}
	return bytes.Equal(gotBytes, wantBytes)
}

func decodeString(raw json.RawMessage, out *string) bool {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}

func optionalString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", true
	}
	var value string
	return value, json.Unmarshal(raw, &value) == nil
}

func isJSONNull(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func isJSONArray(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '['
}

func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func decodeObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, false
	}
	return m, true
}

func isSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

var ErrPrecheckInvalid = errors.New("invalid precheck output")
