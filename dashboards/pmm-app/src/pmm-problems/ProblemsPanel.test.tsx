import React from 'react';
import { render, screen, fireEvent } from '@testing-library/react';
import { createTheme } from '@grafana/data';
import { locationService } from '@grafana/runtime';
import { ProblemsPanel } from './ProblemsPanel';
import { getProblems } from './problems.service';

jest.mock('./problems.service');
jest.mock('@grafana/runtime', () => ({
  locationService: { push: jest.fn() },
}));

const getProblemsMock = getProblems as jest.MockedFunction<typeof getProblems>;

const twoProblems = {
  problems: [
    {
      severity: 'critical' as const,
      service: 'mysql-1',
      what: 'Replication stopped',
      source: 'alert' as const,
      url: '/graph/alerting/list',
    },
    {
      severity: 'warning' as const,
      node: 'node-1',
      what: 'Slow query',
      source: 'qan' as const,
      url: '/pmm-ui/advisors/insights',
    },
  ],
};

describe('ProblemsPanel', () => {
  beforeEach(() => {
    jest.clearAllMocks();
  });

  it('renders the problems in the order received with source labels', async () => {
    getProblemsMock.mockResolvedValue(twoProblems);
    render(<ProblemsPanel />);

    expect(await screen.findByText('Replication stopped')).toBeTruthy();
    const rows = screen.getAllByRole('row').slice(1);

    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('mysql-1');
    expect(rows[0].textContent).toContain('Alert');
    expect(rows[1].textContent).toContain('node-1');
    expect(rows[1].textContent).toContain('QAN');
    expect(rows[1].textContent).toContain('—');
  });

  it('colors each severity dot from the theme palette', async () => {
    const { palette } = createTheme().v1;
    const severities = ['critical', 'error', 'warning', 'notice'] as const;

    getProblemsMock.mockResolvedValue({
      problems: severities.map((severity) => ({
        severity,
        node: 'node-1',
        what: `${severity} problem`,
        source: 'health' as const,
      })),
    });
    render(<ProblemsPanel />);

    expect(await screen.findByText('critical problem')).toBeTruthy();
    const expected = {
      critical: palette.redBase,
      error: palette.orange,
      warning: palette.yellow,
      notice: palette.blue80,
    };

    severities.forEach((severity) => {
      expect(screen.getByRole('img', { name: severity })).toHaveStyle({ background: expected[severity] });
    });
  });

  it('shows the empty state', async () => {
    getProblemsMock.mockResolvedValue({ problems: [] });
    render(<ProblemsPanel />);

    expect(await screen.findByText('Nothing needs attention')).toBeTruthy();
  });

  it('shows what was not checked', async () => {
    getProblemsMock.mockResolvedValue({ problems: [], skipped: ['advisors'] });
    render(<ProblemsPanel />);

    expect(await screen.findByText('Not checked: advisors')).toBeTruthy();
  });

  it('shows an error when loading fails', async () => {
    getProblemsMock.mockRejectedValue(new Error('boom'));
    render(<ProblemsPanel />);

    expect(await screen.findByText('Couldn\'t load problems')).toBeTruthy();
  });

  it('navigates inside Grafana for same-origin /graph/ urls', async () => {
    getProblemsMock.mockResolvedValue({
      problems: [
        { ...twoProblems.problems[0], url: `${window.location.origin}/graph/d/abc?var=1` },
      ],
    });
    const open = jest.spyOn(window, 'open').mockImplementation(() => null);

    render(<ProblemsPanel />);

    fireEvent.click(await screen.findByText('Replication stopped'));

    expect(locationService.push).toHaveBeenCalledWith('/d/abc?var=1');
    expect(open).not.toHaveBeenCalled();
    open.mockRestore();
  });

  it('opens other urls in the top window', async () => {
    getProblemsMock.mockResolvedValue({ problems: [twoProblems.problems[1]] });
    const open = jest.spyOn(window, 'open').mockImplementation(() => null);

    render(<ProblemsPanel />);

    fireEvent.click(await screen.findByText('Slow query'));

    expect(open).toHaveBeenCalledWith('/pmm-ui/advisors/insights', '_top');
    expect(locationService.push).not.toHaveBeenCalled();
    open.mockRestore();
  });

  it('opens another host in the top window', async () => {
    getProblemsMock.mockResolvedValue({
      problems: [{ ...twoProblems.problems[0], url: 'https://other.example/graph/d/abc' }],
    });
    const open = jest.spyOn(window, 'open').mockImplementation(() => null);

    render(<ProblemsPanel />);

    fireEvent.click(await screen.findByText('Replication stopped'));

    expect(open).toHaveBeenCalledWith('https://other.example/graph/d/abc', '_top');
    expect(locationService.push).not.toHaveBeenCalled();
    open.mockRestore();
  });
});
