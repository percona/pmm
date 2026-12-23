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

package alerting

import (
	"errors"
	"fmt"
	"os"
	"path"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/grafana/grafana-openapi-client-go/client/folders"
	"github.com/grafana/grafana-openapi-client-go/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/yaml.v3"

	pmmapitests "github.com/percona/pmm/api-tests"
	alertingClient "github.com/percona/pmm/api/alerting/v1/json/client"
	alerting "github.com/percona/pmm/api/alerting/v1/json/client/alerting_service"
	"github.com/percona/pmm/managed/pi/alert"
)

// Note: Even though the Alerting service checks for alerting enabled or disabled before returning results
// we don't enable or disable Alerting explicitly in our tests since it is enabled by default through
// PMM_ENABLE_ALERTING env var.
func TestRulesAPI(t *testing.T) {
	client := alertingClient.Default.AlertingService

	// Create grafana folder for test alert rules
	gClient := pmmapitests.GetGrafanaClient(t)
	createdFolder, err := gClient.Folders.CreateFolder(&models.CreateFolderCommand{Title: pmmapitests.TestString(t, "test-folder")})
	require.NoError(t, err)
	folder := createdFolder.Payload
	t.Cleanup(func() {
		_, _ = gClient.Folders.DeleteFolder(folders.NewDeleteFolderParams().WithFolderUID(folder.UID).WithForceDeleteRules(new(true)))
	})

	dummyFilter := &alerting.CreateRuleParamsBodyFiltersItems0{
		Type:   new("FILTER_TYPE_MATCH"),
		Label:  "threshold",
		Regexp: "12",
	}

	templateName := createTemplate(t)
	t.Cleanup(func() {
		deleteTemplate(t, alertingClient.Default.AlertingService, templateName)
	})

	t.Run("add", func(t *testing.T) {
		t.Run("normal from template", func(t *testing.T) {
			params := createAlertRuleParams(t, templateName, folder.UID, dummyFilter)
			_, err := client.CreateRule(params)
			require.NoError(t, err)
		})

		t.Run("builtin_template", func(t *testing.T) {
			params := createAlertRuleParams(t, "pmm_mongodb_restarted", folder.UID, dummyFilter)
			params.Body.Params = []*alerting.CreateRuleParamsBodyParamsItems0{{
				Name:  "threshold",
				Type:  new("PARAM_TYPE_FLOAT"),
				Float: 3.14,
			}}
			_, err := client.CreateRule(params)
			require.NoError(t, err)
		})

		t.Run("use default value for parameter", func(t *testing.T) {
			params := createAlertRuleParams(t, templateName, folder.UID, dummyFilter)
			_, err := client.CreateRule(params)
			require.NoError(t, err)
		})

		t.Run("invalid filter label", func(t *testing.T) {
			t.Parallel()

			params := createAlertRuleParams(t, templateName, folder.UID, &alerting.CreateRuleParamsBodyFiltersItems0{
				Type:   new("FILTER_TYPE_MATCH"),
				Label:  "service_name` OR 1=1",
				Regexp: "x",
			})
			_, err := client.CreateRule(params)
			pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Invalid filter: filter label 'service_name` OR 1=1' is not a valid label name.")
		})

		t.Run("unknown template", func(t *testing.T) {
			t.Parallel()

			templateName := uuid.New().String()
			params := createAlertRuleParams(t, templateName, folder.UID, dummyFilter)
			_, err := client.CreateRule(params)
			pmmapitests.AssertAPIErrorf(t, err, 404, codes.NotFound, "Unknown template %s.", templateName)
		})

		t.Run("wrong parameter", func(t *testing.T) {
			t.Parallel()

			params := createAlertRuleParams(t, templateName, folder.UID, dummyFilter)
			params.Body.Params = append(
				params.Body.Params,
				&alerting.CreateRuleParamsBodyParamsItems0{
					Name:  "unknown parameter",
					Type:  new("PARAM_TYPE_FLOAT"),
					Float: 12,
				},
			)
			_, err := client.CreateRule(params)
			pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Expression requires 2 parameters, but got 3.")
		})

		t.Run("wrong parameter type", func(t *testing.T) {
			t.Parallel()

			params := createAlertRuleParams(t, templateName, folder.UID, dummyFilter)
			params.Body.Params = []*alerting.CreateRuleParamsBodyParamsItems0{
				{
					Name: "param1",
					Type: new("PARAM_TYPE_BOOL"),
					Bool: true,
				}, {
					Name:  "param2",
					Type:  new("PARAM_TYPE_FLOAT"),
					Float: 12,
				},
			}
			_, err := client.CreateRule(params)
			pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Parameter param1 has type bool instead of float.")
		})
	})
}

func TestModifyTemplatesAPI(t *testing.T) {
	t.Parallel()
	client := alertingClient.Default.AlertingService

	templateData, err := readTemplateContent(t, "../testdata/alerting/template.yaml")
	require.NoError(t, err)

	multipleTemplatesData, err := readTemplateContent(t, "../testdata/alerting/multiple-templates.yaml")
	require.NoError(t, err)

	invalidTemplateData, err := readTemplateContent(t, "../testdata/alerting/invalid-template.yaml")
	require.NoError(t, err)

	t.Run("add", func(t *testing.T) {
		t.Parallel()

		t.Run("normal", func(t *testing.T) {
			t.Parallel()

			name := pmmapitests.TestString(t, "test-template-add-normal")
			expr := pmmapitests.TestString(t, "test-template-add-normal")
			alertTemplates, yml := formatTemplateYaml(t, fmt.Sprintf(string(templateData), name, expr, "%", "s"))
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: yml,
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			t.Cleanup(func() {
				deleteTemplate(t, client, name)
			})

			resp, err := client.ListTemplates(&alerting.ListTemplatesParams{
				Reload:  new(true),
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)

			assertTemplate(t, alertTemplates[0], resp.Payload.Templates)
		})

		t.Run("multiple templates at once", func(t *testing.T) {
			t.Parallel()

			alertTemplates, yml := formatTemplateYaml(t, string(multipleTemplatesData))
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: yml,
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			require.Len(t, alertTemplates, 2)
			t.Cleanup(func() {
				deleteTemplate(t, client, alertTemplates[0].Name)
				deleteTemplate(t, client, alertTemplates[1].Name)
			})

			resp, err := client.ListTemplates(&alerting.ListTemplatesParams{
				Reload:  new(true),
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)

			assertTemplate(t, alertTemplates[0], resp.Payload.Templates)
			assertTemplate(t, alertTemplates[1], resp.Payload.Templates)
		})

		t.Run("duplicate", func(t *testing.T) {
			t.Parallel()

			name := uuid.New().String()
			yaml := fmt.Sprintf(string(templateData), name, uuid.New().String(), "s", "%")
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: yaml,
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			t.Cleanup(func() {
				deleteTemplate(t, client, name)
			})

			_, err = client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: yaml,
				},
				Context: pmmapitests.Context,
			})
			pmmapitests.AssertAPIErrorf(t, err, 409, codes.AlreadyExists, fmt.Sprintf("Template with name \"%s\" already exists.", name))
		})

		t.Run("dry run", func(t *testing.T) {
			t.Parallel()

			name := pmmapitests.TestString(t, "test-template-add-dry-run")
			resp, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml:   fmt.Sprintf(string(templateData), name, uuid.New().String(), "s", "%"),
					DryRun: true,
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			require.Len(t, resp.Payload.Templates, 1)
			assert.Equal(t, name, resp.Payload.Templates[0].Name)

			list, err := client.ListTemplates(&alerting.ListTemplatesParams{
				Reload:  new(true),
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			for _, template := range list.Payload.Templates {
				assert.NotEqual(t, name, template.Name)
			}
		})

		t.Run("invalid yaml", func(t *testing.T) {
			t.Parallel()

			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: "not a yaml",
				},
				Context: pmmapitests.Context,
			})
			pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Failed to parse rule template")
		})

		t.Run("invalid template", func(t *testing.T) {
			t.Parallel()

			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: fmt.Sprintf(string(invalidTemplateData), uuid.New().String(), uuid.New().String()),
				},
				Context: pmmapitests.Context,
			})

			pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Failed to parse rule template")
		})
	})

	t.Run("change", func(t *testing.T) {
		t.Parallel()

		t.Run("normal", func(t *testing.T) {
			t.Parallel()

			name := pmmapitests.TestString(t, "test-template-change-normal")
			expr := pmmapitests.TestString(t, "test-template-change-normal")
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: fmt.Sprintf(string(templateData), name, expr, "s", "%"),
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			t.Cleanup(func() {
				deleteTemplate(t, client, name)
			})

			newExpr := pmmapitests.TestString(t, "test-template-change-normal-new-expr")
			alertTemplates, yml := formatTemplateYaml(t, fmt.Sprintf(string(templateData), name, newExpr, "s", "%"))
			_, err = client.UpdateTemplate(&alerting.UpdateTemplateParams{
				Name: name,
				Body: alerting.UpdateTemplateBody{
					Yaml: yml,
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)

			resp, err := client.ListTemplates(&alerting.ListTemplatesParams{
				Reload:  new(true),
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)

			assertTemplate(t, alertTemplates[0], resp.Payload.Templates)
		})

		t.Run("dry run", func(t *testing.T) {
			t.Parallel()

			name := pmmapitests.TestString(t, "test-template-change-dry-run")
			expr := pmmapitests.TestString(t, "test-template-change-dry-run")
			alertTemplates, yml := formatTemplateYaml(t, fmt.Sprintf(string(templateData), name, expr, "s", "%"))
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body:    alerting.CreateTemplateBody{Yaml: yml},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			t.Cleanup(func() {
				deleteTemplate(t, client, name)
			})

			newExpr := pmmapitests.TestString(t, "test-template-change-dry-run-new-expr")
			resp, err := client.UpdateTemplate(&alerting.UpdateTemplateParams{
				Name: name,
				Body: alerting.UpdateTemplateBody{
					Yaml:   fmt.Sprintf(string(templateData), name, newExpr, "s", "%"),
					DryRun: true,
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			require.NotNil(t, resp.Payload.Template)
			assert.Equal(t, name, resp.Payload.Template.Name)
			assert.Contains(t, resp.Payload.Template.Expr, newExpr)

			list, err := client.ListTemplates(&alerting.ListTemplatesParams{
				Reload:  new(true),
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			assertTemplate(t, alertTemplates[0], list.Payload.Templates)
		})

		t.Run("unknown template", func(t *testing.T) {
			t.Parallel()

			name := pmmapitests.TestString(t, "test-template-change-unknown")
			_, err := client.UpdateTemplate(&alerting.UpdateTemplateParams{
				Name: name,
				Body: alerting.UpdateTemplateBody{
					Yaml: fmt.Sprintf(string(templateData), name, uuid.New().String(), "s", "%"),
				},
				Context: pmmapitests.Context,
			})
			pmmapitests.AssertAPIErrorf(t, err, 404, codes.NotFound, fmt.Sprintf("Template with name \"%s\" not found.", name))
		})

		t.Run("invalid yaml", func(t *testing.T) {
			t.Parallel()

			name := pmmapitests.TestString(t, "test-template-change-invalid")
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: fmt.Sprintf(string(templateData), name, uuid.New().String(), "s", "%"),
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			t.Cleanup(func() {
				deleteTemplate(t, client, name)
			})

			_, err = client.UpdateTemplate(&alerting.UpdateTemplateParams{
				Name: name,
				Body: alerting.UpdateTemplateBody{
					Yaml: "not a yaml",
				},
				Context: pmmapitests.Context,
			})
			pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Failed to parse rule template: ")
		})

		t.Run("invalid template", func(t *testing.T) {
			t.Parallel()

			name := uuid.New().String()
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: fmt.Sprintf(string(templateData), name, uuid.New().String(), "s", "%"),
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			t.Cleanup(func() {
				deleteTemplate(t, client, name)
			})

			_, err = client.UpdateTemplate(&alerting.UpdateTemplateParams{
				Name: name,
				Body: alerting.UpdateTemplateBody{
					Yaml: fmt.Sprintf(string(invalidTemplateData), name, uuid.New().String()),
				},
				Context: pmmapitests.Context,
			})
			pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Failed to parse rule template: ")
		})
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		t.Run("normal", func(t *testing.T) {
			t.Parallel()

			name := pmmapitests.TestString(t, "test-template-delete-normal")
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: fmt.Sprintf(string(templateData), name, uuid.New().String(), "s", "%"),
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)

			_, err = client.DeleteTemplate(&alerting.DeleteTemplateParams{
				Name:    name,
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)

			resp, err := client.ListTemplates(&alerting.ListTemplatesParams{
				Reload:  new(true),
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)

			for _, template := range resp.Payload.Templates {
				assert.NotEqual(t, name, template.Name)
			}
		})

		t.Run("unknown template", func(t *testing.T) {
			t.Parallel()

			name := pmmapitests.TestString(t, "test-template-delete-unknown")
			_, err := client.DeleteTemplate(&alerting.DeleteTemplateParams{
				Name:    name,
				Context: pmmapitests.Context,
			})
			pmmapitests.AssertAPIErrorf(t, err, 404, codes.NotFound, fmt.Sprintf("Template with name \"%s\" not found.", name))
		})
	})
}

// TestListTemplatesAPI tests listing templates with and without pagination.
// We keep it separate from the tests in TestModifyTemplatesAPI to avoid
// race conditions when other tests add or remove templates while we are listing them.
func TestListTemplatesAPI(t *testing.T) {
	// t.Parallel()

	client := alertingClient.Default.AlertingService

	templateData, err := readTemplateContent(t, "../testdata/alerting/template.yaml")
	require.NoError(t, err)
	t.Run("list", func(t *testing.T) {
		// t.Parallel()

		t.Run("without pagination", func(t *testing.T) {
			name := pmmapitests.TestString(t, "test-template-list-wo-pagination")
			expr := pmmapitests.TestString(t, "test-template-list-wo-pagination")
			alertTemplates, yml := formatTemplateYaml(t, fmt.Sprintf(string(templateData), name, expr, "%", "s"))
			_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
				Body: alerting.CreateTemplateBody{
					Yaml: yml,
				},
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			t.Cleanup(func() {
				deleteTemplate(t, client, name)
			})

			resp, err := client.ListTemplates(&alerting.ListTemplatesParams{
				Reload:  new(true),
				Context: pmmapitests.Context,
			})
			require.NoError(t, err)

			assertTemplate(t, alertTemplates[0], resp.Payload.Templates)
		})

		t.Run("with pagination", func(t *testing.T) {
			const templatesCount = 5

			templateNames := make(map[string]struct{})

			for range templatesCount {
				name := pmmapitests.TestString(t, "test-template-list-w-pagination")
				expr := pmmapitests.TestString(t, "test-template-list-w-pagination")
				_, yml := formatTemplateYaml(t, fmt.Sprintf(string(templateData), name, expr, "%", "s"))
				_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
					Body: alerting.CreateTemplateBody{
						Yaml: yml,
					},
					Context: pmmapitests.Context,
				})
				require.NoError(t, err)
				t.Cleanup(func() {
					deleteTemplate(t, client, name)
				})

				templateNames[name] = struct{}{}
			}

			// list rules, so they are all on the first page
			listAllTemplates, err := client.ListTemplates(&alerting.ListTemplatesParams{
				PageSize:  new(int32(100)),
				PageIndex: new(int32(0)),
				Context:   pmmapitests.Context,
				Reload:    new(true),
			})
			require.NoError(t, err)

			assert.GreaterOrEqual(t, len(listAllTemplates.Payload.Templates), templatesCount)
			assert.Equal(t, int32(len(listAllTemplates.Payload.Templates)), listAllTemplates.Payload.TotalItems)
			assert.Equal(t, int32(1), listAllTemplates.Payload.TotalPages)

			assertFindTemplate := func(list []*alerting.ListTemplatesOKBodyTemplatesItems0, name string) func() bool {
				return func() bool {
					for _, tmpl := range list {
						if tmpl.Name == name {
							return true
						}
					}
					return false
				}
			}

			for name := range templateNames {
				assert.Conditionf(t, assertFindTemplate(listAllTemplates.Payload.Templates, name), "template %s not found", name)
			}

			// paginate page over page with page size 1 and check the order - it should be the same as in listAllTemplates.
			// last iteration checks that there is no elements for inexistent page.
			for pageIndex := 0; pageIndex <= len(listAllTemplates.Payload.Templates); pageIndex++ {
				listOneTemplate, err := client.ListTemplates(&alerting.ListTemplatesParams{
					PageIndex: new(int32(pageIndex)),
					PageSize:  new(int32(1)),
					Context:   pmmapitests.Context,
				})
				require.NoError(t, err)

				assert.Equal(t, listAllTemplates.Payload.TotalItems, listOneTemplate.Payload.TotalItems)
				assert.GreaterOrEqual(t, listOneTemplate.Payload.TotalPages, int32(templatesCount))

				if pageIndex != len(listAllTemplates.Payload.Templates) {
					require.Len(t, listOneTemplate.Payload.Templates, 1)
					assert.Equal(t, listAllTemplates.Payload.Templates[pageIndex].Name, listOneTemplate.Payload.Templates[0].Name)
				} else {
					assert.Empty(t, listOneTemplate.Payload.Templates)
				}
			}
		})
	})
}

func assertTemplate(t *testing.T, expectedTemplate alert.Template, listTemplates []*alerting.ListTemplatesOKBodyTemplatesItems0) {
	t.Helper()
	convertParamUnit := func(u string) alert.Unit {
		switch u {
		case alerting.ListTemplatesOKBodyTemplatesItems0ParamsItems0UnitPARAMUNITPERCENTAGE:
			return alert.Percentage
		case alerting.ListTemplatesOKBodyTemplatesItems0ParamsItems0UnitPARAMUNITSECONDS:
			return alert.Seconds
		}
		return "INVALID"
	}
	convertParamType := func(u string) alert.Type {
		switch u {
		case alerting.ListTemplatesOKBodyTemplatesItems0ParamsItems0TypePARAMTYPEFLOAT:
			return alert.Float
		case alerting.ListTemplatesOKBodyTemplatesItems0ParamsItems0TypePARAMTYPESTRING:
			return alert.String
		case alerting.ListTemplatesOKBodyTemplatesItems0ParamsItems0TypePARAMTYPEBOOL:
			return alert.Bool
		}
		return "INVALID"
	}
	var tmpl *alerting.ListTemplatesOKBodyTemplatesItems0
	for _, listTmpl := range listTemplates {
		if listTmpl.Name == expectedTemplate.Name {
			tmpl = listTmpl
			break
		}
	}
	require.NotNilf(t, tmpl, "template %s not found", expectedTemplate.Name)
	// IDE doesn't recognize that require stops execution
	if tmpl == nil {
		return
	}
	assert.Equal(t, expectedTemplate.Expr, tmpl.Expr)
	assert.Equal(t, expectedTemplate.Summary, tmpl.Summary)
	assert.Equal(t, "TEMPLATE_SOURCE_USER_API", *tmpl.Source)
	assert.Equal(t, "SEVERITY_WARNING", *tmpl.Severity)

	forDuration := fmt.Sprintf("%.0fs", time.Duration(expectedTemplate.For).Seconds())
	assert.Equal(t, forDuration, tmpl.For)

	require.Len(t, tmpl.Params, len(expectedTemplate.Params))
	for i, expectedParam := range expectedTemplate.Params {
		param := tmpl.Params[i]
		assert.Equal(t, expectedParam.Name, param.Name)
		assert.Equal(t, expectedParam.Summary, param.Summary)
		assert.Equal(t, expectedParam.Type, convertParamType(*param.Type))
		assert.Equal(t, expectedParam.Unit, convertParamUnit(*param.Unit))
		switch expectedParam.Type {
		case alert.Float:
			if expectedParam.Value != nil {
				require.NotNil(t, param.Float)
				value, err := expectedParam.GetValueForFloat()
				require.NoError(t, err)
				assert.InDelta(t, value, *param.Float.Default, 0.0001)
			}

			if len(expectedParam.Range) != 0 {
				minR, maxR, err := expectedParam.GetRangeForFloat()
				require.NoError(t, err)
				assert.InDelta(t, minR, *param.Float.Min, 0.0001)
				assert.InDelta(t, maxR, *param.Float.Max, 0.0001)
			}

			assert.Nil(t, param.Bool)
			assert.Nil(t, param.String)
		default:
		}
	}

	assert.Equal(t, expectedTemplate.Labels, tmpl.Labels)
	assert.Equal(t, expectedTemplate.Annotations, tmpl.Annotations)

	expectedYAML, err := alert.ToYAML([]alert.Template{expectedTemplate})
	require.NoError(t, err)
	assert.YAMLEq(t, expectedYAML, tmpl.Yaml)

	assert.NotEmpty(t, tmpl.CreatedAt)
}

func TestMultiQueryTemplateAPI(t *testing.T) {
	t.Parallel()
	client := alertingClient.Default.AlertingService

	name := pmmapitests.TestString(t, "test-multi-query-template")
	yml := fmt.Sprintf(`templates:
  - name: %s
    version: 1
    summary: Multi-query CPU load
    queries:
      - ref_id: A
        expr: |-
          (1 - avg by(node_name) (rate(node_cpu_seconds_total{mode="idle"}[5m]))) * 100
      - ref_id: B
        expr: |-
          label_replace(vector(10), "node_name", "pmm-server", "", "") or (group by(node_name) (node_cpu_seconds_total) * 0 + [[ .threshold ]])
    expressions:
      - ref_id: C
        type: math
        expression: "$A > $B"
    condition: C
    params:
      - name: threshold
        summary: A percentage from configured maximum
        unit: "%%"
        type: float
        range: [0, 100]
        value: 80
    for: 5m
    severity: warning
    annotations:
      summary: Node high CPU load ({{ $labels.node_name }})
      description: '{{ $labels.node_name }} CPU load is more than [[ .threshold ]]%%.'
`, name)

	_, err := client.CreateTemplate(&alerting.CreateTemplateParams{
		Body:    alerting.CreateTemplateBody{Yaml: yml},
		Context: pmmapitests.Context,
	})
	require.NoError(t, err)
	t.Cleanup(func() { deleteTemplate(t, client, name) })

	resp, err := client.ListTemplates(&alerting.ListTemplatesParams{
		Reload:  new(true),
		Context: pmmapitests.Context,
	})
	require.NoError(t, err)

	var tmpl *alerting.ListTemplatesOKBodyTemplatesItems0
	for _, item := range resp.Payload.Templates {
		if item.Name == name {
			tmpl = item
			break
		}
	}
	require.NotNilf(t, tmpl, "template %s not found", name)

	// Structured multi-query steps are exposed to API consumers, not just flattened into expr.
	require.Len(t, tmpl.Queries, 2)
	assert.Equal(t, "A", tmpl.Queries[0].RefID)
	assert.Equal(t, "B", tmpl.Queries[1].RefID)
	assert.Contains(t, tmpl.Queries[1].Expr, "[[ .threshold ]]") // placeholders kept intact

	require.Len(t, tmpl.Expressions, 1)
	assert.Equal(t, "C", tmpl.Expressions[0].RefID)
	assert.Equal(t, "math", tmpl.Expressions[0].Type)
	assert.Equal(t, "$A > $B", tmpl.Expressions[0].Expression)

	assert.Equal(t, "C", tmpl.Condition)

	// expr keeps the first query (ref A) for backward compatibility.
	assert.Contains(t, tmpl.Expr, "node_cpu_seconds_total")
}

func deleteTemplate(t *testing.T, client alerting.ClientService, name string) {
	t.Helper()

	_, _ = client.DeleteTemplate(&alerting.DeleteTemplateParams{
		Name:    name,
		Context: pmmapitests.Context,
	})
}

func formatTemplateYaml(t *testing.T, yml string) ([]alert.Template, string) {
	t.Helper()
	params := &alert.ParseParams{
		DisallowUnknownFields:    true,
		DisallowInvalidTemplates: true,
	}
	r, err := alert.Parse(strings.NewReader(yml), params)
	require.NoError(t, err)
	type yamlTemplates struct {
		Templates []alert.Template `yaml:"templates"`
	}
	s, err := yaml.Marshal(&yamlTemplates{Templates: r})
	require.NoError(t, err)

	return r, string(s)
}

func createAlertRuleParams(t *testing.T, templateName, folderUID string, filter *alerting.CreateRuleParamsBodyFiltersItems0) *alerting.CreateRuleParams {
	t.Helper()

	rule := &alerting.CreateRuleParams{
		Body: alerting.CreateRuleBody{
			TemplateName: templateName,
			Name:         pmmapitests.TestString(t, "test-rule"),
			FolderUID:    folderUID,
			Group:        "test",
			Params: []*alerting.CreateRuleParamsBodyParamsItems0{
				{
					Name:  "param1",
					Type:  new("PARAM_TYPE_FLOAT"),
					Float: 4,
				},
				{
					Name:  "param2",
					Type:  new("PARAM_TYPE_FLOAT"),
					Float: 12,
				},
			},
			For:          "90s",
			Severity:     new("SEVERITY_WARNING"),
			CustomLabels: map[string]string{"foo": "bar"},
		},
		Context: pmmapitests.Context,
	}

	if filter != nil {
		rule.Body.Filters = []*alerting.CreateRuleParamsBodyFiltersItems0{filter}
	}

	return rule
}

func createTemplate(t *testing.T) string {
	t.Helper()

	b, err := readTemplateContent(t, "../testdata/alerting/template.yaml")
	require.NoError(t, err)

	templateName := pmmapitests.TestString(t, "test-template")
	expression := "'[[ .param1 ]] > 2 and 2 < [[ .param2 ]]'"
	_, err = alertingClient.Default.AlertingService.CreateTemplate(&alerting.CreateTemplateParams{
		Body: alerting.CreateTemplateBody{
			Yaml: fmt.Sprintf(string(b), templateName, expression, "%", "s"),
		},
		Context: pmmapitests.Context,
	})
	require.NoError(t, err)

	return templateName
}

func readTemplateContent(t *testing.T, filePath string) ([]byte, error) {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return nil, errors.New("failed to get current file path")
	}
	return os.ReadFile(path.Join(path.Dir(file), filePath))
}
