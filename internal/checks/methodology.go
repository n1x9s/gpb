package checks

// These are team methodology v0.2 identifiers. Rule remains stable for old clients.
func methodCode(rule string) string {
	switch rule {
	case "sources", "formula_trace":
		return "F01"
	case "period_units":
		return "F02"
	case "baseline", "attribution", "uncertainty":
		return "F03"
	case "realization":
		return "F04"
	case "net_costs":
		return "F05"
	case "arithmetic", "excel_error", "net_reconciliation":
		return "F06"
	case "double_count":
		return "F07"
	case "presentation":
		return "F08"
	case "monitoring":
		return "F09"
	}
	return ""
}

// Only locally derived findings may set the return flag. The model can
// suggest a concern but cannot choose severity, method code or provenance.
func mergeChecks(report *Finance, local []Finding) {
	// A local finding overrides a blanket pass on the same rule.
	// Avoid repeating a model warning that cites the same inputs.
	problems := map[string]map[Ref]string{}
	for _, extra := range local {
		if extra.Outcome == "ok" {
			continue
		}
		if problems[extra.Rule] == nil {
			problems[extra.Rule] = map[Ref]string{}
		}
		for _, ref := range extra.Evidence {
			problems[extra.Rule][ref] = extra.Outcome
		}
	}
	kept := report.Checks[:0]
	for _, f := range report.Checks {
		omit := false
		if refs, found := problems[f.Rule]; found && f.VerifiedBy == "model" {
			omit = f.Outcome == "ok" || f.Outcome == "na"
			if f.Outcome == "error" && len(f.Evidence) > 0 {
				omit = true
				for _, r := range f.Evidence {
					if refs[r] != "error" {
						omit = false
						break
					}
				}
			}
		}
		if !omit {
			kept = append(kept, f)
		}
	}
	report.Checks = kept
	for _, f := range local {
		f.VerifiedBy = "server"
		if f.MethodRule == "" {
			f.MethodRule = methodCode(f.Rule)
		}
		if f.Outcome == "error" {
			report.Status = "verification_error"
			report.Label = "Ошибка верификации"
			if f.Severity == "blocker" {
				report.AutoReturned = true
			}
		} else if f.Outcome == "missing" && f.Severity != "recommendation" && report.Status == "verified" {
			report.Status = "insufficient_data"
			report.Label = "Не хватает данных"
		}
		report.Checks = append(report.Checks, f)
	}
}

func mandatoryRule(id string) bool {
	return id == "sources" || id == "period_units" || id == "arithmetic" || id == "presentation"
}

// Only normalise an objection that cites exactly the unmeasured claim.
// A contradiction involving other evidence must remain available for review.
func classifyMeasurementGaps(findings []Finding, gaps []Finding) {
	for i, f := range findings {
		if f.Outcome != "error" || len(f.Evidence) == 0 || (f.Rule != "presentation" && f.Rule != "attribution" && f.Rule != "monitoring") {
			continue
		}
		for _, gap := range gaps {
			matches, hasNote := true, false
			for _, ref := range f.Evidence {
				if ref == gap.Evidence[2] {
					hasNote = true
				} else if ref != gap.Evidence[0] && ref != gap.Evidence[1] {
					matches = false
				}
			}
			if matches && hasNote {
				findings[i].Outcome = "missing"
				break
			}
		}
	}
}
