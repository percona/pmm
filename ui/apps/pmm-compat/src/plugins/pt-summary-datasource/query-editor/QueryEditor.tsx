import type { QueryEditorProps, SelectableValue } from '@grafana/data';
import { getTemplateSrv } from '@grafana/runtime';
import { Field, FieldSet, Select } from '@grafana/ui';
import React, { useEffect, useState } from 'react';
import type { DatasourceType } from '../PTSummary.types';
import { getQueryType, withQueryType } from '../PTSummary.utils';
import type { PTSummaryDataSource } from '../PTSummaryDataSource';
import { DATASOURCES } from './QueryEditor.constants';
import { Messages } from './QueryEditor.messages';

export const QueryEditor = ({
  query,
  onChange,
}: QueryEditorProps<PTSummaryDataSource>) => {
  const queryType = getQueryType(query);

  const variablesOptions: Array<SelectableValue<string>> = getTemplateSrv()
    .getVariables()
    .map((variable) => ({
      value: variable.name,
      label: variable.label || variable.name,
    }));

  const selectedOption = variablesOptions.find(
    (variable) => variable.value === queryType.variableName
  );
  const selectedTypeOption = DATASOURCES.find(
    (datasource) => datasource.value === queryType.type
  );

  const [selectedVariable, selectVariable] = useState<
    SelectableValue<string> | undefined
  >(selectedOption);
  const [type, setType] = useState<SelectableValue<DatasourceType>>(
    selectedTypeOption || DATASOURCES[0]
  );

  useEffect(() => {
    const newQueryType = { ...queryType };

    if (selectedVariable?.value) {
      newQueryType.variableName = selectedVariable.value;
    }

    if (type?.value) {
      newQueryType.type = type.value;
    }

    onChange(withQueryType(query, newQueryType));
    // Runs only when a selection changes, as the query and onChange props change on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedVariable, type]);

  return (
    <div className="gf-form">
      <FieldSet>
        <Field label={Messages.labels.field.datasourceType}>
          <Select
            options={DATASOURCES}
            value={selectedTypeOption}
            onChange={setType}
          />
        </Field>
        <Field label={Messages.labels.field.variableName}>
          <Select
            options={variablesOptions}
            value={selectedOption}
            onChange={selectVariable}
          />
        </Field>
      </FieldSet>
    </div>
  );
};
