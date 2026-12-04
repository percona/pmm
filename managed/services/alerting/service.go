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

// Package alerting contains PMM alerting functionality.
package alerting

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	alerting "github.com/percona/pmm/api/alerting/v1"
	managementv1 "github.com/percona/pmm/api/management/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/pi/alert"
	"github.com/percona/pmm/managed/pi/common"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/managed/utils/dir"
)

const (
	builtinTemplatesDir       = "/usr/local/percona/alerting-templates"
	userTemplatesDir          = "/srv/alerting/templates"
	defaultEvaluationInterval = time.Minute

	dirPerm = os.FileMode(0o775)
)

// errDryRun rolls back the transaction of a dry run.
var errDryRun = errors.New("dry run")

// Service is responsible alerting templates and rules creation from them.
type Service struct {
	alerting.UnimplementedAlertingServiceServer

	db                *reform.DB
	l                 *logrus.Entry
	grafanaClient     grafanaClient
	userTemplatesPath string

	rw        sync.RWMutex
	templates map[string]models.Template
	// convertedTemplates holds the fully converted API form of each collected
	// template, keyed by name, built once at collect time so the hot ListTemplates
	// path need not parse/convert per request. These protos are shared across
	// concurrent responses and MUST be treated as immutable by consumers.
	convertedTemplates map[string]*alerting.Template

	// sweepMu guards lastSweep, the reconciler's throttle. Separate from rw, which guards
	// unrelated template state.
	sweepMu   sync.Mutex
	lastSweep time.Time
}

// NewService creates a new Service.
func NewService(db *reform.DB, grafanaClient grafanaClient) (*Service, error) {
	l := logrus.WithField("component", "management/alerting")

	err := dir.CreateDataDir(userTemplatesDir, dirPerm)
	if err != nil {
		l.Error(err)
		return nil, err
	}

	s := &Service{
		db:                 db,
		l:                  l,
		grafanaClient:      grafanaClient,
		userTemplatesPath:  userTemplatesDir,
		templates:          make(map[string]models.Template),
		convertedTemplates: make(map[string]*alerting.Template),
	}

	return s, nil
}

// Enabled returns if service is enabled and can be used.
func (s *Service) Enabled() bool {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		s.l.WithError(err).Error("can't get settings")
		return false
	}
	return settings.IsAlertingEnabled()
}

// GetTemplates return collected templates.
func (s *Service) GetTemplates() map[string]models.Template {
	s.rw.RLock()
	defer s.rw.RUnlock()

	res := make(map[string]models.Template, len(s.templates))
	maps.Copy(res, s.templates)
	return res
}

// convertedSnapshot returns the cache of converted templates. Unlike GetTemplates,
// the returned map is not copied: callers may read it after releasing the lock
// because CollectTemplates always replaces the map wholesale under the write lock
// and never mutates a published map in place, so a reader keeps a stable snapshot.
// Callers must not mutate the returned map or the protos it holds.
func (s *Service) convertedSnapshot() map[string]*alerting.Template {
	s.rw.RLock()
	defer s.rw.RUnlock()
	return s.convertedTemplates
}

// CollectTemplates collects Percona Alerting rule templates from various sources like:
// builtin templates: read from the generated variable of type embed.FS
// User file templates: read from yaml files created by the user in `/srv/alerting/templates`.
// User API templates: in the DB created using the API.
func (s *Service) CollectTemplates(ctx context.Context) {
	var templates []*models.Template
	builtInTemplates, err := s.loadBuiltinTemplates()
	if err != nil {
		s.l.Errorf("Failed to load built-in rule templates: %s.", err)
		return
	}
	templates = append(templates, builtInTemplates...)

	userDefinedTemplates, err := s.loadTemplatesFromUserFiles(ctx)
	if err != nil {
		s.l.Errorf("Failed to load user-defined rule templates: %s.", err)
		return
	}
	templates = append(templates, userDefinedTemplates...)

	dbTemplates, err := s.loadTemplatesFromDB()
	if err != nil {
		s.l.Errorf("Failed to load rule templates from DB: %s.", err)
		return
	}
	templates = append(templates, dbTemplates...)

	// Parse and convert each template once here so the hot ListTemplates path can
	// serve ready-made protos without parsing/converting per request.
	converted := make(map[string]*alerting.Template, len(templates))
	for _, t := range templates {
		at, err := parseAlertTemplate(t.Yaml)
		if err != nil {
			// A template stored by an older PMM can fail stricter validation. Still list it, so it
			// can be found and replaced, without its multi-expression fields; CreateRule rejects it.
			s.l.Errorf("template %q produced YAML that failed to re-parse; listed without multi-expression fields: %s", t.Name, err)
			at = nil
		}
		proto, err := convertTemplate(s.l, *t, at)
		if err != nil {
			// convertTemplate only errors on malformed labels/annotations/created_at, which
			// are machine-generated and thus effectively unreachable. Log and skip the one
			// template rather than dropping the whole collected set.
			s.l.Errorf("template %q failed to convert; dropped from list: %s", t.Name, err)
			continue
		}
		converted[t.Name] = proto
	}

	// replace previously stored templates with newly collected ones.
	s.rw.Lock()
	defer s.rw.Unlock()
	s.templates = make(map[string]models.Template, len(templates))
	for _, t := range templates {
		s.templates[t.Name] = *t
	}
	s.convertedTemplates = converted
}

// loadBuiltinTemplates loads built-in alerting rule templates.
func (s *Service) loadBuiltinTemplates() ([]*models.Template, error) {
	s.l.Infof("Loading alerting templates from dir=%s", builtinTemplatesDir)
	return loadBuiltinTemplatesFromDir(builtinTemplatesDir)
}

// loadBuiltinTemplatesFromDir loads built-in alerting rule templates from the given directory.
// Kept separate from the method so that the rule provisioner and the tests can read the shipped
// templates without depending on the image layout.
func loadBuiltinTemplatesFromDir(builtinTemplatesDir string) ([]*models.Template, error) {
	templateFiles, err := filepath.Glob(filepath.Join(builtinTemplatesDir, "*.yml"))
	if err != nil {
		return nil, fmt.Errorf("failed to list rule template assets: %w", err)
	}

	res := make([]*models.Template, 0, len(templateFiles))
	for _, file := range templateFiles {
		b, err := os.ReadFile(file) //nolint:gosec
		if err != nil {
			return nil, fmt.Errorf("failed to read rule template asset: %s: %w", file, err)
		}
		// be strict about built-in templates
		params := &alert.ParseParams{
			DisallowUnknownFields:    true,
			DisallowInvalidTemplates: true,
		}
		templates, err := alert.Parse(bytes.NewReader(b), params)
		if err != nil {
			return nil, fmt.Errorf("failed to parse rule template asset: %s: %w", file, err)
		}

		if l := len(templates); l != 1 {
			return nil, fmt.Errorf("%q should contain exactly one template, got %d", file, l)
		}

		t := templates[0]

		err = validateBuiltinTemplate(file, &t)
		if err != nil {
			return nil, err
		}

		tm, err := models.ConvertTemplate(&t, models.BuiltInSource)
		if err != nil {
			return nil, fmt.Errorf("failed to convert alert rule template: %w", err)
		}
		res = append(res, tm)
	}

	return res, nil
}

// validateBuiltinTemplate applies the extra rules that only built-in templates must
// follow. It is kept separate from loadBuiltinTemplates so tests can run it against
// the shipped templates in managed/data/alerting-templates: builtinTemplatesDir is an
// absolute path that does not exist in a dev checkout, so loadBuiltinTemplates finds
// no files there and would pass vacuously.
func validateBuiltinTemplate(file string, t *alert.Template) error {
	filename := filepath.Base(file)
	if strings.HasPrefix(filename, "pmm_") {
		return fmt.Errorf("%s file name should not start with 'pmm_' prefix", file)
	}
	if !strings.HasPrefix(t.Name, "pmm_") {
		return fmt.Errorf("%s %s: template name should start with 'pmm_' prefix", file, t.Name)
	}
	if expected := strings.TrimPrefix(t.Name, "pmm_") + ".yml"; filename != expected {
		return fmt.Errorf("template file name %s should be %s", filename, expected)
	}
	if len(t.Annotations) != 2 || t.Annotations["summary"] == "" || t.Annotations["description"] == "" {
		return fmt.Errorf("%s %s: template should contain exactly two annotations: summary and description", file, t.Name)
	}
	// Unlike user templates, a built-in must state its category explicitly: silently
	// defaulting to unknown would drop it out of the UI's category filter unnoticed.
	if t.Category == "" {
		return fmt.Errorf("%s %s: built-in template should declare a category", file, t.Name)
	}

	return nil
}

// loadTemplatesFromUserFiles loads user's alerting rule templates from /srv/alerting/templates.
func (s *Service) loadTemplatesFromUserFiles(ctx context.Context) ([]*models.Template, error) {
	paths, err := dir.FindFilesWithExtensions(s.userTemplatesPath, "yml", "yaml")
	if err != nil {
		return nil, fmt.Errorf("failed to get paths: %w", err)
	}

	res := make([]*models.Template, 0, len(paths))
	for _, path := range paths {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		data, err := os.ReadFile(path) //nolint:gosec
		if err != nil {
			s.l.Warnf("Failed to load rule template file %s.", path)
			continue
		}

		// be strict about user files
		params := &alert.ParseParams{
			DisallowUnknownFields:    true,
			DisallowInvalidTemplates: true,
		}
		templates, err := alert.Parse(bytes.NewReader(data), params)
		if err != nil {
			s.l.Warnf("Failed to parse rule template file %s.", path)
			continue
		}

		for _, t := range templates {
			err = validateUserTemplate(&t)
			if err != nil {
				s.l.Warnf("%s %s", path, err)
				continue
			}

			tm, err := models.ConvertTemplate(&t, models.UserFileSource)
			if err != nil {
				return nil, fmt.Errorf("failed to convert alert rule template: %w", err)
			}

			res = append(res, tm)
		}
	}
	return res, nil
}

func (s *Service) loadTemplatesFromDB() ([]*models.Template, error) {
	var templates []*models.Template
	errTx := s.db.InTransaction(func(tx *reform.TX) error {
		var err error
		templates, err = models.FindTemplates(tx.Querier)
		return err
	})
	if errTx != nil {
		return nil, fmt.Errorf("failed to load rule templates from DB: %w", errTx)
	}

	return templates, nil
}

// validateUserTemplate validates user-provided template (API or file).
func validateUserTemplate(t *alert.Template) error {
	// TODO move to some better place

	if strings.HasPrefix(t.Name, "pmm_") || strings.HasPrefix(t.Name, "saas_") {
		return fmt.Errorf("%s: template name should not start with 'pmm_' or 'saas_' prefix", t.Name)
	}

	// TODO more validations

	// validate expression template with fake parameters values
	params := make(map[string]string, len(t.Params))
	for _, p := range t.Params {
		var value string
		switch p.Type {
		case alert.Float:
			value = "0"
		case alert.Bool:
			value = "false"
		case alert.String:
			value = "param_text"
		default:
			return fmt.Errorf("invalid parameter type %s", p.Type)
		}

		params[p.Name] = value
	}

	if t.UsesMultipleExpressions() {
		for _, query := range t.Queries {
			_, err := fillExprWithParams(query.Expr, params)
			if err != nil {
				return err
			}
		}

		for _, expression := range t.Expressions {
			_, err := fillExprWithParams(expression.Expression, params)
			if err != nil {
				return err
			}
		}

		return nil
	}

	_, err := fillExprWithParams(t.Expr, params)
	return err
}

func convertSource(source models.Source) alerting.TemplateSource {
	switch source {
	case models.BuiltInSource:
		return alerting.TemplateSource_TEMPLATE_SOURCE_BUILT_IN
	case models.SAASSource:
		return alerting.TemplateSource_TEMPLATE_SOURCE_SAAS
	case models.UserFileSource:
		return alerting.TemplateSource_TEMPLATE_SOURCE_USER_FILE
	case models.UserAPISource:
		return alerting.TemplateSource_TEMPLATE_SOURCE_USER_API
	default:
		return alerting.TemplateSource_TEMPLATE_SOURCE_UNSPECIFIED
	}
}

func convertCategory(c models.TemplateCategory) alerting.TemplateCategory {
	switch c {
	case models.UnknownCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_UNSPECIFIED
	case models.PMMCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_PMM
	case models.MongoDBCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_MONGODB
	case models.MySQLCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_MYSQL
	case models.NodeCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_NODE
	case models.PostgreSQLCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_POSTGRESQL
	case models.ProxySQLCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_PROXYSQL
	case models.ValkeyCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_VALKEY
	case models.HAProxyCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_HAPROXY
	case models.QANCategory:
		return alerting.TemplateCategory_TEMPLATE_CATEGORY_QAN
	}

	// do not add `default:` to make exhaustive linter do its job

	return alerting.TemplateCategory_TEMPLATE_CATEGORY_UNSPECIFIED
}

func convertParamType(t models.ParamType) alerting.ParamType {
	switch t {
	case models.Float:
		return alerting.ParamType_PARAM_TYPE_FLOAT
	case models.Bool:
		return alerting.ParamType_PARAM_TYPE_BOOL
	case models.String:
		return alerting.ParamType_PARAM_TYPE_STRING
	}

	// do not add `default:` to make exhaustive linter do its job

	return alerting.ParamType_PARAM_TYPE_UNSPECIFIED
}

// ListTemplates returns a list of all collected Alert Rule Templates.
func (s *Service) ListTemplates(ctx context.Context, req *alerting.ListTemplatesRequest) (*alerting.ListTemplatesResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	var pageIndex int
	var pageSize int
	if req.PageIndex != nil {
		pageIndex = int(*req.PageIndex)
	}
	if req.PageSize != nil {
		pageSize = int(*req.PageSize)
	}

	if req.Reload {
		s.CollectTemplates(ctx)
	}

	templates := s.convertedSnapshot()
	res := &alerting.ListTemplatesResponse{
		Templates:  make([]*alerting.Template, 0, len(templates)),
		TotalItems: int32(len(templates)),
		TotalPages: 1,
	}

	if pageSize > 0 {
		res.TotalPages = int32(len(templates) / pageSize)
		if len(templates)%pageSize > 0 {
			res.TotalPages++
		}
	}

	names := make([]string, 0, len(templates))
	for name := range templates {
		names = append(names, name)
	}
	sort.Strings(names)

	from, to := pageIndex*pageSize, (pageIndex+1)*pageSize
	if to > len(names) || to == 0 {
		to = len(names)
	}

	if from > len(names) {
		from = len(names)
	}

	for _, name := range names[from:to] {
		res.Templates = append(res.Templates, templates[name])
	}

	return res, nil
}

// CreateTemplate creates a new template.
func (s *Service) CreateTemplate(ctx context.Context, req *alerting.CreateTemplateRequest) (*alerting.CreateTemplateResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	pParams := &alert.ParseParams{
		DisallowUnknownFields:    true,
		DisallowInvalidTemplates: true,
	}

	templates, err := alert.Parse(strings.NewReader(req.Yaml), pParams)
	if err != nil {
		s.l.WithError(err).Debug("Failed to parse rule template from request.")
		return nil, status.Errorf(codes.InvalidArgument, "Failed to parse rule template: %v.", err)
	}

	uniqueNames := make(map[string]struct{}, len(templates))
	for _, t := range templates {
		if _, ok := uniqueNames[t.Name]; ok {
			return nil, status.Errorf(codes.InvalidArgument, "Template with name '%s' declared more than once.", t.Name)
		}
		uniqueNames[t.Name] = struct{}{}
		err = validateUserTemplate(&t)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "%s.", err)
		}
	}

	res := &alerting.CreateTemplateResponse{Templates: make([]*alerting.Template, 0, len(templates))}
	errTx := s.db.InTransaction(func(tx *reform.TX) error {
		for _, t := range templates {
			row, err := models.CreateTemplate(tx.Querier, &models.CreateTemplateParams{
				Template: &t,
				Source:   models.UserAPISource,
			})
			if err != nil {
				return err
			}
			template, err := convertTemplate(s.l, *row, &t)
			if err != nil {
				return err
			}
			res.Templates = append(res.Templates, template)
		}
		if req.DryRun {
			return errDryRun
		}
		return nil
	})
	if errTx != nil && !errors.Is(errTx, errDryRun) {
		return nil, errTx
	}

	if !req.DryRun {
		s.CollectTemplates(ctx)
	}

	return res, nil
}

// UpdateTemplate updates existing template, previously created via API.
func (s *Service) UpdateTemplate(ctx context.Context, req *alerting.UpdateTemplateRequest) (*alerting.UpdateTemplateResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	parseParams := &alert.ParseParams{
		DisallowUnknownFields:    true,
		DisallowInvalidTemplates: true,
	}

	templates, err := alert.Parse(strings.NewReader(req.Yaml), parseParams)
	if err != nil {
		s.l.WithError(err).Debug("Failed to parse rule template from request.")
		return nil, status.Errorf(codes.InvalidArgument, "Failed to parse rule template: %v.", err)
	}

	if len(templates) != 1 {
		return nil, status.Error(codes.InvalidArgument, "Request should contain exactly one rule template.")
	}

	tmpl := templates[0]

	err = validateUserTemplate(&tmpl)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%s.", err)
	}

	changeParams := &models.ChangeTemplateParams{
		Template: &tmpl,
		Name:     req.Name,
	}

	res := &alerting.UpdateTemplateResponse{}
	e := s.db.InTransaction(func(tx *reform.TX) error {
		row, err := models.ChangeTemplate(tx.Querier, changeParams)
		if err != nil {
			return err
		}
		res.Template, err = convertTemplate(s.l, *row, &tmpl)
		if err != nil {
			return err
		}
		if req.DryRun {
			return errDryRun
		}
		return nil
	})
	if e != nil && !errors.Is(e, errDryRun) {
		return nil, e
	}

	if !req.DryRun {
		s.CollectTemplates(ctx)
	}

	return res, nil
}

// DeleteTemplate deletes existing, previously created via API.
func (s *Service) DeleteTemplate(ctx context.Context, req *alerting.DeleteTemplateRequest) (*alerting.DeleteTemplateResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.RemoveTemplate(tx.Querier, req.Name)
	})
	if e != nil {
		return nil, e
	}

	s.CollectTemplates(ctx)

	return &alerting.DeleteTemplateResponse{}, nil
}

func convertTemplate(l *logrus.Entry, template models.Template, at *alert.Template) (*alerting.Template, error) {
	labels, err := template.GetLabels()
	if err != nil {
		return nil, err
	}
	annotations, err := template.GetAnnotations()
	if err != nil {
		return nil, err
	}

	t := &alerting.Template{
		Name:        template.Name,
		Summary:     template.Summary,
		Expr:        template.Expr,
		Params:      convertParamDefinitions(l, template.Params),
		For:         durationpb.New(template.For),
		Severity:    managementv1.Severity(template.Severity),
		Labels:      labels,
		Annotations: annotations,
		Source:      convertSource(template.Source),
		Category:    convertCategory(template.Category),
		Yaml:        template.Yaml,
	}

	t.CreatedAt = timestamppb.New(template.CreatedAt)
	err = t.CreatedAt.CheckValid()
	if err != nil {
		return nil, err
	}

	applyMultiExpressionFields(t, at)

	return t, nil
}

// applyMultiExpressionFields fills the multi-query fields (queries/expressions/condition)
// from a template that was parsed at collect time. A nil or single-expression at has
// nothing to fill.
func applyMultiExpressionFields(t *alerting.Template, at *alert.Template) {
	if at == nil || !at.UsesMultipleExpressions() {
		return
	}

	queries := make([]*alerting.TemplateQuery, 0, len(at.Queries))
	for _, q := range at.Queries {
		queries = append(queries, &alerting.TemplateQuery{RefId: q.RefID, Expr: q.Expr, Datasource: convertDatasource(q.Datasource)})
	}

	expressions := make([]*alerting.TemplateExpression, 0, len(at.Expressions))
	for _, e := range at.Expressions {
		expressions = append(expressions, &alerting.TemplateExpression{
			RefId:      e.RefID,
			Type:       e.Type,
			Expression: e.Expression,
			Reducer:    e.Reducer,
		})
	}

	t.Queries = queries
	t.Expressions = expressions
	t.Condition = at.Condition
}

func convertParamDefinitions(l *logrus.Entry, params models.AlertExprParamsDefinitions) []*alerting.ParamDefinition {
	res := make([]*alerting.ParamDefinition, 0, len(params))
	for _, p := range params {
		pd := &alerting.ParamDefinition{
			Name:        p.Name,
			Summary:     p.Summary,
			Unit:        convertParamUnit(p.Unit),
			Type:        convertParamType(p.Type),
			Overridable: p.Overridable,
		}

		switch p.Type {
		case models.Float:
			var fp alerting.FloatParamDefinition
			if p.FloatParam != nil {
				if p.FloatParam.Default != nil {
					fp.Default = p.FloatParam.Default
				}

				if p.FloatParam.Min != nil {
					fp.Min = p.FloatParam.Min
				}

				if p.FloatParam.Max != nil {
					fp.Max = p.FloatParam.Max
				}
			}

			pd.Value = &alerting.ParamDefinition_Float{Float: &fp}
			res = append(res, pd)

		case models.Bool, models.String:
			l.Warnf("Skipping unsupported parameter type %q.", p.Type)
		}

		// do not add `default:` to make exhaustive linter do its job
	}

	return res
}

// CreateRule creates alert rule from the given template.
func (s *Service) CreateRule(ctx context.Context, req *alerting.CreateRuleRequest) (*alerting.CreateRuleResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	if req.TemplateName == "" {
		return nil, status.Error(codes.InvalidArgument, "Template name should be specified.")
	}

	if req.FolderUid == "" {
		return nil, status.Error(codes.InvalidArgument, "Folder UID should be specified.")
	}

	if req.Group == "" {
		return nil, status.Error(codes.InvalidArgument, "Rule group name should be specified.")
	}

	err = validateFilters(req.Filters)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "Invalid filter: %v.", err)
	}

	sourceTemplate, ok := s.GetTemplates()[req.TemplateName]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "Unknown template %s.", req.TemplateName)
	}

	paramsValues, err := convertParamsValuesToModel(req.Params)
	if err != nil {
		return nil, err
	}

	err = validateParameters(sourceTemplate.Params, paramsValues)
	if err != nil {
		return nil, err
	}

	forDuration := sourceTemplate.For
	if req.For != nil {
		forDuration = req.For.AsDuration()
	}

	alertTemplate, err := parseAlertTemplate(sourceTemplate.Yaml)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "Invalid template %s: %v.", req.TemplateName, err)
	}

	// A rule only carries threshold steps once it has a PMM-minted ID to key its
	// overrides on. The ID is minted first because it is the idempotency key for every
	// step that follows; a rule with no overridable parameters never gets one, and is
	// generated exactly as it was before this feature.
	var (
		ruleID     string
		ruleParams models.AlertRuleParams
	)

	if len(alertTemplate.OverridableParams()) != 0 {
		ruleID = uuid.New().String()

		ruleParams, err = collectOverridableParams(alertTemplate, paramsValues)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "Invalid overridable parameters: %v.", err)
		}
	}

	// Metrics is always needed for threshold steps; ClickHouse only when a query runs on it.
	metricsUID, err := s.grafanaClient.GetDatasourceUIDByName(ctx, metricsDatasourceName)
	if err != nil {
		return nil, err
	}

	datasourceUIDs := map[alert.Datasource]string{alert.Metrics: metricsUID}
	if alertTemplate.UsesDatasource(alert.ClickHouse) {
		clickhouseUID, err := s.grafanaClient.GetDatasourceUIDByName(ctx, clickhouseDatasourceName)
		if err != nil {
			return nil, err
		}

		datasourceUIDs[alert.ClickHouse] = clickhouseUID
	}

	built, err := buildGrafanaRuleData(alertTemplate, datasourceUIDs, ruleID, paramsValues.AsStringMap(), req.Filters)
	if err != nil {
		return nil, fmt.Errorf("failed to build alert rule data: %w", err)
	}

	ta, err := sourceTemplate.GetAnnotations()
	if err != nil {
		return nil, fmt.Errorf("failed to get template annotations: %w", err)
	}

	rewriteOverridableAnnotations(ta, built.thresholdRefs)

	// Copy annotations form template
	annotations := make(map[string]string)
	err = transformMaps(ta, annotations, paramsValues.AsStringMap())
	if err != nil {
		return nil, fmt.Errorf("failed to fill template annotations placeholders: %w", err)
	}

	labels := make(map[string]string)
	// Copy labels form template
	err = transformMaps(req.CustomLabels, labels, paramsValues.AsStringMap())
	if err != nil {
		return nil, fmt.Errorf("failed to fill rule labels placeholders: %w", err)
	}

	tl, err := sourceTemplate.GetLabels()
	if err != nil {
		return nil, fmt.Errorf("failed to get template labels: %w", err)
	}

	// Add rule labels
	err = transformMaps(tl, labels, paramsValues.AsStringMap())
	if err != nil {
		return nil, fmt.Errorf("failed to fill template labels placeholders: %w", err)
	}

	// Do not add volatile values like `{{ $value }}` to labels as it will break alerts identity.
	labels["percona_alerting"] = "1" // TODO: do we actually need it?
	labels["severity"] = common.Severity(req.Severity).String()
	labels["template_name"] = req.TemplateName

	// The rule's identity for threshold purposes travels on the rule itself, so a rule
	// can still be matched back to its registry row after being copied or renamed in
	// Grafana. The stored Grafana UID is only a cache of where it currently lives.
	if ruleID != "" {
		labels[services.PMMRuleIDLabel] = ruleID
	}

	labelSourceRefID := queryRefForRuleLabels(alertTemplate)
	ensureRuleLabel(labels, "node_name", buildRuleLabelTemplate("node_name", labelSourceRefID))
	ensureRuleLabel(labels, "service_name", buildRuleLabelTemplate("service_name", labelSourceRefID))

	rule := services.Rule{
		GrafanaAlert: services.GrafanaAlert{
			Title:        req.Name,
			Condition:    built.condition,
			NoDataState:  "OK",
			ExecErrState: "Alerting",
			Data:         built.data,
		},
		For:         forDuration.String(),
		Annotations: annotations,
		Labels:      labels,
	}

	// TODO: align it with grafanas default value: https://grafana.com/docs/grafana/v9.0/setup-grafana/configure-grafana/#min_interval
	interval := defaultEvaluationInterval.String()
	if req.Interval != nil {
		interval = req.Interval.AsDuration().String()
	}

	// Registered first and kept on failure: a lost response may hide a rule that exists.
	if ruleID != "" {
		err = s.db.InTransaction(func(tx *reform.TX) error {
			_, err := models.CreateAlertRule(tx.Querier, &models.CreateAlertRuleParams{
				RuleID: ruleID,
				Params: ruleParams,
			})

			return err
		})
		if err != nil {
			return nil, fmt.Errorf("failed to register alert rule: %w", err)
		}
	}

	err = s.grafanaClient.CreateAlertRule(ctx, req.FolderUid, req.Group, interval, &rule)
	if err != nil {
		return nil, err
	}

	return &alerting.CreateRuleResponse{RuleId: ruleID}, nil
}

// collectOverridableParams snapshots what an overridable parameter needs in order to be
// resolved later. The template it came from can be edited or deleted afterwards, so this
// is the only durable record of the default the rule actually evaluates against, and of
// the range an override is validated within.
func collectOverridableParams(template *alert.Template, values AlertExprParamsValues) (models.AlertRuleParams, error) {
	overridable := template.OverridableParams()
	if len(overridable) == 0 {
		// A nil AlertRuleParams map is the valid "nothing to snapshot" result: the rule
		// is registered without params rather than being an error.
		return nil, nil //nolint:nilnil
	}

	byName := make(map[string]AlertExprParamValue, len(values))
	for _, value := range values {
		byName[value.Name] = value
	}

	params := make(models.AlertRuleParams, len(overridable))

	for _, param := range overridable {
		supplied, ok := byName[param.Name]
		if !ok {
			return nil, fmt.Errorf("no value supplied for overridable parameter '%s'", param.Name)
		}

		snapshot := models.AlertRuleParam{
			Default: supplied.FloatValue,
			Scopes:  param.GetOverrideScopes(),
			Unit:    string(param.Unit),
			Summary: param.Summary,
		}

		if len(param.Range) != 0 {
			pMin, pMax, err := param.GetRangeForFloat()
			if err != nil {
				return nil, fmt.Errorf("parameter '%s': failed to parse range: %w", param.Name, err)
			}

			snapshot.Min, snapshot.Max = new(pMin), new(pMax)
		}

		params[param.Name] = snapshot
	}

	return params, nil
}

func convertParamsValuesToModel(params []*alerting.ParamValue) (AlertExprParamsValues, error) {
	ruleParams := make(AlertExprParamsValues, len(params))
	for i, param := range params {
		p := AlertExprParamValue{Name: param.Name}

		switch param.Type {
		case alerting.ParamType_PARAM_TYPE_UNSPECIFIED:
			return nil, errors.New("invalid model rule param value type")
		case alerting.ParamType_PARAM_TYPE_BOOL:
			p.Type = models.Bool
			p.BoolValue = param.GetBool()
		case alerting.ParamType_PARAM_TYPE_FLOAT:
			p.Type = models.Float
			p.FloatValue = param.GetFloat()
		case alerting.ParamType_PARAM_TYPE_STRING:
			p.Type = models.Float
			p.StringValue = param.GetString_()
		default:
			return nil, errors.New("invalid model rule param value type")
		}

		ruleParams[i] = p
	}
	return ruleParams, nil
}

// fills templates found in labels and annotaitons with values.
func transformMaps(src map[string]string, dest map[string]string, data map[string]string) error {
	var buf bytes.Buffer
	for k, v := range src {
		buf.Reset()
		t, err := newParamTemplate().Parse(v)
		if err != nil {
			return err
		}
		err = t.Execute(&buf, data)
		if err != nil {
			return err
		}
		dest[k] = buf.String()
	}
	return nil
}

func ensureRuleLabel(labels map[string]string, key, value string) {
	if _, ok := labels[key]; ok {
		return
	}

	labels[key] = value
}

func queryRefForRuleLabels(t *alert.Template) string {
	// $values holds a ClickHouse time series only once reduced, while the condition always
	// carries the alert instance's own labels.
	if t.UsesDatasource(alert.ClickHouse) {
		return t.Condition
	}

	if len(t.Queries) > 0 && t.Queries[0].RefID != "" {
		return t.Queries[0].RefID
	}

	return "A"
}

func buildRuleLabelTemplate(labelName, refID string) string {
	return fmt.Sprintf(
		"{{ if $labels.%s }}{{ $labels.%s }}{{ else }}{{ $values.%s.Labels.%s }}{{ end }}",
		labelName,
		labelName,
		refID,
		labelName,
	)
}

func convertDatasource(d alert.Datasource) alerting.DatasourceType {
	switch d {
	case "", alert.Metrics:
		return alerting.DatasourceType_DATASOURCE_TYPE_METRICS
	case alert.ClickHouse:
		return alerting.DatasourceType_DATASOURCE_TYPE_CLICKHOUSE
	}

	// do not add `default:` to make exhaustive linter do its job

	return alerting.DatasourceType_DATASOURCE_TYPE_UNSPECIFIED
}

func convertParamUnit(u models.ParamUnit) alerting.ParamUnit {
	switch u {
	case models.Percent:
		return alerting.ParamUnit_PARAM_UNIT_PERCENTAGE
	case models.Seconds:
		return alerting.ParamUnit_PARAM_UNIT_SECONDS
	}

	// do not add `default:` to make exhaustive linter do its job

	return alerting.ParamUnit_PARAM_UNIT_UNSPECIFIED
}

func newParamTemplate() *template.Template {
	return template.New("").Option("missingkey=error").Delims("[[", "]]")
}

func fillExprWithParams(expr string, values map[string]string) (string, error) {
	var buf bytes.Buffer
	t, err := newParamTemplate().Parse(expr)
	if err != nil {
		return "", fmt.Errorf("failed to parse expression: %w", err)
	}
	err = t.Execute(&buf, values)
	if err != nil {
		return "", fmt.Errorf("failed to fill expression placeholders: %w", err)
	}
	return buf.String(), nil
}

func validateParameters(definitions models.AlertExprParamsDefinitions, values AlertExprParamsValues) error {
	if len(definitions) != len(values) {
		return status.Errorf(codes.InvalidArgument, "Expression requires %d parameters, but got %d.",
			len(definitions), len(values))
	}

	valuesM := make(map[string]AlertExprParamValue)
	for _, v := range values {
		valuesM[v.Name] = v
	}

	for _, d := range definitions {
		value, ok := valuesM[d.Name]
		if !ok {
			return status.Errorf(codes.InvalidArgument, "Parameter %s is missing.", d.Name)
		}

		if string(d.Type) != string(value.Type) {
			return status.Errorf(codes.InvalidArgument, "Parameter %s has type %s instead of %s.", d.Name, value.Type, d.Type)
		}

		switch d.Type {
		case models.Float:
			v := d.FloatParam
			fv := value.FloatValue
			if v.Min != nil && pointer.GetFloat64(v.Min) > fv {
				return status.Errorf(codes.InvalidArgument, "Parameter %s value is less than required minimum.", d.Name)
			}

			if v.Max != nil && pointer.GetFloat64(v.Max) < fv {
				return status.Errorf(codes.InvalidArgument, "Parameter %s value is greater than required maximum.", d.Name)
			}
		default:
			// nothing
		}
	}

	return nil
}

// Check interfaces.
var (
	_ alerting.AlertingServiceServer = (*Service)(nil)
)

// AlertExprParamValue represents rule parameter value.
type AlertExprParamValue struct {
	Name        string           `json:"name"`
	Type        models.ParamType `json:"type"`
	BoolValue   bool             `json:"bool"`
	FloatValue  float64          `json:"float"`
	StringValue string           `json:"string"`
}

// AlertExprParamsValues represents rule parameters values slice.
type AlertExprParamsValues []AlertExprParamValue

// AsStringMap convert param values to string map, where parameter name is a map key and parameter value is a map value.
func (p AlertExprParamsValues) AsStringMap() map[string]string {
	m := make(map[string]string, len(p))
	for _, rp := range p {
		var value string
		switch rp.Type {
		case models.Float:
			value = fmt.Sprint(rp.FloatValue)
		case models.Bool:
			value = strconv.FormatBool(rp.BoolValue)
		case models.String:
			value = rp.StringValue
		}
		// do not add `default:` to make exhaustive linter do its job

		m[rp.Name] = value
	}

	return m
}
