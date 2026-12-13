// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package models

import (
	"gopkg.in/reform.v1"
)

// AIMaskingRule replaces what a regular expression matches in stored prompt and response content.
type AIMaskingRule struct {
	Name        string `json:"name"`
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`
	Enabled     bool   `json:"enabled"`
}

// AIContentPolicy says whether the OTEL collector keeps GenAI prompt and response content, and how it masks it.
type AIContentPolicy struct {
	StoreContent bool            `json:"store_content"`
	MaskingRules []AIMaskingRule `json:"masking_rules"`
}

// AIContentPolicySetting is the ai_agent_settings key of the content policy.
const AIContentPolicySetting = "content"

// DefaultAIMaskingRules are the masking rules of a fresh install; patterns use RE2 syntax, as the collector does.
func DefaultAIMaskingRules() []AIMaskingRule {
	return []AIMaskingRule{
		{Name: "email", Pattern: `[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`, Replacement: "<email>", Enabled: true},
		{Name: "card number", Pattern: `\b(?:\d[ -]?){12,18}\d\b`, Replacement: "<card>", Enabled: true},
		{Name: "IBAN", Pattern: `\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,4})?\b`, Replacement: "<iban>", Enabled: true},
		{Name: "phone", Pattern: `\+?\d{1,3}[ .-]?\(?\d{2,4}\)?[ .-]?\d{3,4}[ .-]?\d{3,4}`, Replacement: "<phone>", Enabled: true},
	}
}

// GetAIContentPolicy returns the stored content policy, or the default one: content off, default masking rules.
func GetAIContentPolicy(q reform.DBTX) (AIContentPolicy, error) {
	p := AIContentPolicy{MaskingRules: DefaultAIMaskingRules()}
	_, err := GetAIAgentSetting(q, AIContentPolicySetting, &p)
	if p.MaskingRules == nil {
		p.MaskingRules = []AIMaskingRule{}
	}
	return p, err
}
