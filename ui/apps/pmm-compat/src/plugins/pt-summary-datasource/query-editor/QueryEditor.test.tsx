import type { QueryEditorProps } from '@grafana/data';
import { render, screen } from '@testing-library/react';
import React from 'react';
import type { PTSummaryDataSource } from '../PTSummaryDataSource';
import { QueryEditor } from './QueryEditor';

jest.mock('@grafana/runtime', () => ({
  getTemplateSrv: () => ({
    getVariables: () => [
      { name: 'service_id', label: 'Service ID' },
      { name: 'version' },
    ],
  }),
}));

const renderEditor = (variableName: string) =>
  render(
    <QueryEditor
      {...({
        query: { refId: 'A', queryType: { type: 'mysql', variableName } },
        onChange: jest.fn(),
      } as unknown as QueryEditorProps<PTSummaryDataSource>)}
    />
  );

describe('QueryEditor', () => {
  it('shows a variable by its label', () => {
    renderEditor('service_id');

    expect(screen.getByText('Service ID')).toBeInTheDocument();
  });

  it('shows a variable without a label by its name', () => {
    renderEditor('version');

    expect(screen.getByText('version')).toBeInTheDocument();
  });
});
