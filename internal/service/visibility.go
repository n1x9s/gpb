package service

import "encoding/json"

// Novelty is compared against the whole registry. Ordinary users must not
// receive identities or explanations about initiatives outside their scope.
func redactNovelty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return raw
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return json.RawMessage("null")
	}
	obj["matches"] = []any{}
	delete(obj, "decisions")
	delete(obj, "comparisons")
	delete(obj, "compared")
	obj["matches_redacted"] = true
	out, err := json.Marshal(obj)
	if err != nil {
		return json.RawMessage("null")
	}
	return out
}

func redactLogDetails(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return raw
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return json.RawMessage("null")
	}
	delete(obj, "matches")
	delete(obj, "decisions")
	delete(obj, "comparisons")
	delete(obj, "compared")
	out, err := json.Marshal(obj)
	if err != nil {
		return json.RawMessage("null")
	}
	return out
}
