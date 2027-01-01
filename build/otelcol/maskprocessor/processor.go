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

package maskprocessor

import (
	"context"
	"regexp"
	"strings"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.uber.org/zap"

	"github.com/percona/pmm/build/otelcol/maskprocessor/mask"
)

// maxDepth is how deep maps and lists are read. A value below is masked as a whole.
const maxDepth = 32

// ownFields are the forms of the values that PMM sets or has checked, by name. A value of its form is stored as it is, because
// PMM finds the logs by it. It can't hold a secret of a sender.
type ownFields map[string]*regexp.Regexp

var (
	uuidForm      = regexp.MustCompile(`^(?i:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})\z`)
	ownOfResource = ownFields{
		"pmm.node_id":           regexp.MustCompile(uuidForm.String() + `|^pmm-server\z`),
		"pmm.sent_node_id":      regexp.MustCompile(uuidForm.String() + `|^pmm-server\z`),
		"pmm.service_id":        uuidForm,
		"pmm.log_source_id":     uuidForm,
		"pmm.identity_verified": regexp.MustCompile(`^(true|false)\z`),
	}
	ownOfRecord = ownFields{
		"log.file.record_number": regexp.MustCompile(`^[0-9]{1,12}\z`),
		"pmm.original_timestamp": regexp.MustCompile(`^[0-9]{19,20}\z`),
	}
)

func (o ownFields) has(name, text string) bool {
	form, ok := o[name]
	return ok && form.MatchString(text)
}

type masker interface {
	Text(s string) string
	SecretFields(names, texts []string) []bool
	Arguments(names []string, words func(i int) []string) map[int][]string
	List(items []string) []string
}

type maskProcessor struct {
	masker masker
	logger *zap.Logger
}

func (p *maskProcessor) processLogs(_ context.Context, ld plog.Logs) (plog.Logs, error) {
	for _, rl := range ld.ResourceLogs().All() {
		p.orDrop("resource", func() {
			p.fields(rl.Resource().Attributes(), 0, ownOfResource)
			rl.SetSchemaUrl(p.masker.Text(rl.SchemaUrl()))
		}, func() {
			rl.Resource().Attributes().Clear()
			rl.SetSchemaUrl("")
		})
		for _, sl := range rl.ScopeLogs().All() {
			p.orDrop("scope", func() {
				p.fields(sl.Scope().Attributes(), 0, nil)
				sl.Scope().SetName(p.masker.Text(sl.Scope().Name()))
				sl.Scope().SetVersion(p.masker.Text(sl.Scope().Version()))
				sl.SetSchemaUrl(p.masker.Text(sl.SchemaUrl()))
			}, func() {
				pcommon.NewInstrumentationScope().CopyTo(sl.Scope())
				sl.SetSchemaUrl("")
			})
			for _, lr := range sl.LogRecords().All() {
				p.orDrop("record", func() {
					p.value(lr.Body(), 0)
					p.fields(lr.Attributes(), 0, ownOfRecord)
					lr.SetSeverityText(p.masker.Text(lr.SeverityText()))
					lr.SetEventName(p.masker.Text(lr.EventName()))
				}, func() {
					lr.Body().SetStr(mask.Mark)
					lr.Attributes().Clear()
					lr.SetSeverityText("")
					lr.SetEventName("")
				})
			}
		}
	}
	return ld, nil
}

// orDrop masks a part of the logs. It drops the content of the part when that fails.
func (p *maskProcessor) orDrop(part string, maskPart, dropPart func()) {
	defer func() {
		cause := recover()
		if cause != nil {
			dropPart()
			p.logger.Error("Failed to mask, so the content is not stored", zap.String("part", part), zap.Any("cause", cause), zap.Stack("stack"))
		}
	}()
	maskPart()
}

func (p *maskProcessor) value(v pcommon.Value, depth int) {
	switch v.Type() {
	case pcommon.ValueTypeEmpty:
	case pcommon.ValueTypeMap:
		if depth >= maxDepth {
			v.SetStr(mask.Mark)
			return
		}
		p.fields(v.Map(), depth+1, nil)
	case pcommon.ValueTypeSlice:
		if depth >= maxDepth {
			v.SetStr(mask.Mark)
			return
		}
		p.list(v.Slice(), nil, depth+1)
	default:
		text := textOf(v)
		setText(v, text, p.masker.Text(text))
	}
}

func (p *maskProcessor) fields(m pcommon.Map, depth int, own ownFields) {
	names, texts := make([]string, 0, m.Len()), make([]string, 0, m.Len())
	// A name can be there twice, so Get isn't enough.
	values := make([]pcommon.Value, 0, m.Len())
	for name, v := range m.All() {
		names = append(names, name)
		values = append(values, v)
		texts = append(texts, textOf(v))
	}
	secrets := p.masker.SecretFields(names, texts)
	arguments := p.masker.Arguments(names, func(i int) []string { return wordsOf(values[i]) })
	for i, v := range values {
		switch {
		case own.has(names[i], texts[i]):
		case !secrets[i] && arguments[i] != nil:
			p.arguments(v, arguments[i], depth)
		case !secrets[i]:
			p.value(v, depth)
		case v.Type() != pcommon.ValueTypeEmpty && (v.Type() != pcommon.ValueTypeStr || v.Str() != ""):
			v.SetStr(mask.Mark)
		}
	}
}

// arguments masks a value whose new words are known.
func (p *maskProcessor) arguments(v pcommon.Value, words []string, depth int) {
	switch {
	case v.Type() != pcommon.ValueTypeSlice:
		setText(v, textOf(v), p.masker.Text(words[0]))
	case depth >= maxDepth:
		v.SetStr(mask.Mark)
	default:
		p.list(v.Slice(), words, depth+1)
	}
}

// list masks a list. Its new words are nil when it isn't the arguments of a command in another field.
func (p *maskProcessor) list(items pcommon.Slice, words []string, depth int) {
	texts := textsOf(items)
	if words == nil {
		words = texts
	}
	masked := p.masker.List(words)
	for i, text := range masked {
		v := items.At(i)
		if text == texts[i] && (v.Type() == pcommon.ValueTypeMap || v.Type() == pcommon.ValueTypeSlice) {
			p.value(v, depth)
			continue
		}
		setText(v, texts[i], text)
	}
	var i int
	items.RemoveIf(func(pcommon.Value) bool {
		i++
		return i > len(masked)
	})
}

// textOf returns the text of a value, and an empty one for a map or a list.
func textOf(v pcommon.Value) string {
	switch v.Type() {
	case pcommon.ValueTypeMap, pcommon.ValueTypeSlice:
		return ""
	case pcommon.ValueTypeBytes:
		// AsString would encode it.
		return string(v.Bytes().AsRaw())
	default:
		return v.AsString()
	}
}

func textsOf(items pcommon.Slice) []string {
	texts := make([]string, 0, items.Len())
	for _, v := range items.All() {
		texts = append(texts, textOf(v))
	}
	return texts
}

// wordsOf returns the words of a command in a value: one for a text, and none for a value that is neither a text nor a list.
func wordsOf(v pcommon.Value) []string {
	switch v.Type() {
	case pcommon.ValueTypeStr, pcommon.ValueTypeBytes:
		return []string{textOf(v)}
	case pcommon.ValueTypeSlice:
		return textsOf(v.Slice())
	default:
		return nil
	}
}

func setText(v pcommon.Value, text, masked string) {
	if masked != text {
		v.SetStr(strings.ToValidUTF8(masked, "\uFFFD"))
	}
}
