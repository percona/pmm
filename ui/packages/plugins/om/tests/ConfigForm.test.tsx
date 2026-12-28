/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ConfigForm } from '../src/components/ConfigForm';
import { asReadOnlyReader } from './auth';
import type { OmInventorySetting } from '../src/types';

const {
  useOmInventoryConfig,
  useUpdateOmInventoryConfig,
  useResetOmInventoryConfig,
  enqueueSnackbar,
} = vi.hoisted(() => ({
  enqueueSnackbar: vi.fn(),
  useOmInventoryConfig: vi.fn(),
  useUpdateOmInventoryConfig: vi.fn(),
  useResetOmInventoryConfig: vi.fn(),
}));

vi.mock('notistack', () => ({ enqueueSnackbar }));
vi.mock('../src/inventoryHooks', () => ({
  useOmInventoryConfig,
  useUpdateOmInventoryConfig,
  useResetOmInventoryConfig,
}));

const setting = (
  overrides: Partial<OmInventorySetting> & Pick<OmInventorySetting, 'key'>
): OmInventorySetting => ({
  value: 4,
  default_value: 4,
  type: 'int',
  reload: 'SETTING_RELOAD_HOT',
  has_override: false,
  is_advanced: false,
  ...overrides,
});

const SETTINGS = [
  setting({ key: 'SCHEDULE__every', value: 30 }),
  setting({ key: 'MAX_CONCURRENT_PROBES', has_override: true }),
];

const idle = { mutate: vi.fn(), isPending: false, isError: false };

describe('ConfigForm', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useOmInventoryConfig.mockReturnValue({
      data: SETTINGS,
      isPending: false,
      isError: false,
    });
    useUpdateOmInventoryConfig.mockReturnValue(idle);
    useResetOmInventoryConfig.mockReturnValue(idle);
  });

  it('says a save landed', () => {
    const mutate = vi.fn(
      (_values: unknown, options?: { onSuccess?: () => void }) =>
        options?.onSuccess?.()
    );
    useUpdateOmInventoryConfig.mockReturnValue({ ...idle, mutate });
    render(<ConfigForm group="advanced" />);

    fireEvent.change(screen.getByLabelText(/^Concurrent scans/), {
      target: { value: '8' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));

    expect(enqueueSnackbar).toHaveBeenCalledWith('Saved', {
      variant: 'success',
    });
  });

  it.each([
    'CONNECT_TIMEOUT: must be positive',
    '[{"error":"TASK_TIMEOUT too small"}]',
  ])('reports a failed save that is not a detail list as it is: %s', (text) => {
    useUpdateOmInventoryConfig.mockReturnValue({
      ...idle,
      isError: true,
      error: new Error(text),
    });
    render(<ConfigForm group="general" />);

    expect(screen.getByRole('alert')).toHaveTextContent(text);
  });

  it('names each field a refused save broke by its label', () => {
    const rule =
      'REPO_TIMEOUT, CONNECT_TIMEOUT, TASK_TIMEOUT: REPO_TIMEOUT + CONNECT_TIMEOUT must not exceed half of TASK_TIMEOUT';
    useUpdateOmInventoryConfig.mockReturnValue({
      ...idle,
      isError: true,
      error: new Error(
        JSON.stringify([
          {
            loc: ['body', 'SCHEDULE__every'],
            msg: 'Value error, SCHEDULE must be from 10 minutes to 1 day',
            type: 'value_error',
          },
          {
            loc: ['body', 'POLL_INTERVAL'],
            msg: 'Input should be less than or equal to 30',
            type: 'less_than_equal',
          },
          {
            loc: ['body', 'CONNECT_TIMEOUT'],
            msg: 'Input should be less than or equal to 30',
            type: 'less_than_equal',
          },
          { loc: ['body', 'REPO_TIMEOUT'], msg: rule, type: 'cross_field' },
          { loc: ['body', 'TASK_TIMEOUT'], msg: rule, type: 'cross_field' },
        ])
      ),
    });
    render(<ConfigForm group="general" />);

    const items = within(screen.getByRole('alert')).getAllByRole('listitem');
    expect(items.map((item) => item.textContent)).toEqual([
      'Scan every: Scan schedule must be from 10 minutes to 1 day',
      'Job poll interval (Advanced tab), MongoDB connect timeout (Scanning tab): Input should be less than or equal to 30',
      'Repository timeout, MongoDB connect timeout, Scan job timeout: Repository timeout + MongoDB connect timeout must not exceed half of Scan job timeout',
    ]);
  });

  it('names both schedule fields on one line when the schedule is refused', () => {
    const msg = 'Value error, SCHEDULE must be from 10 minutes to 1 day';
    useUpdateOmInventoryConfig.mockReturnValue({
      ...idle,
      isError: true,
      error: new Error(
        JSON.stringify([
          { loc: ['body', 'SCHEDULE__every'], msg, type: 'value_error' },
          { loc: ['body', 'SCHEDULE__period'], msg, type: 'value_error' },
        ])
      ),
    });
    render(<ConfigForm group="general" />);

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not save: Scan every, Period: Scan schedule must be from 10 minutes to 1 day'
    );
  });

  it('states the range the app reports and refuses a value outside it', () => {
    useOmInventoryConfig.mockReturnValue({
      data: [
        setting({
          key: 'MAX_CONCURRENT_PROBES',
          constraints: { ge: 1, le: 8 },
        }),
        setting({
          key: 'STALE_RUN_AFTER',
          value: 14400,
          constraints: { gt: 0, le: 86400 },
        }),
        setting({
          key: 'TASK_TIMEOUT',
          value: 180,
          constraints: { gt: 59, lt: 301 },
        }),
        setting({ key: 'POLL_INTERVAL', value: 3, constraints: { le: 30 } }),
        setting({ key: 'RUN_RETENTION', value: 50, constraints: { ge: 10 } }),
      ],
      isPending: false,
      isError: false,
    });
    render(<ConfigForm group="advanced" />);

    expect(screen.getByText('A whole number from 1 to 8.')).toBeInTheDocument();
    expect(
      screen.getByText('A whole number greater than zero, at most 86400.')
    ).toBeInTheDocument();
    expect(
      screen.getByText('A whole number from 60 to 300.')
    ).toBeInTheDocument();
    expect(
      screen.getByText('A whole number greater than zero, at most 30.')
    ).toBeInTheDocument();
    expect(
      screen.getByText('A whole number of at least 10.')
    ).toBeInTheDocument();

    const concurrent = screen.getByLabelText(/^Concurrent scans/);
    fireEvent.change(concurrent, { target: { value: '9' } });
    expect(concurrent).toHaveAttribute('aria-invalid', 'true');
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();

    fireEvent.change(concurrent, { target: { value: '8' } });
    expect(concurrent).toHaveAttribute('aria-invalid', 'false');
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();

    const kept = screen.getByLabelText(/^Scans kept/);
    fireEvent.change(kept, { target: { value: '9' } });
    expect(kept).toHaveAttribute('aria-invalid', 'true');
  });

  it('refuses an empty box even where the app accepts zero', () => {
    useOmInventoryConfig.mockReturnValue({
      data: [setting({ key: 'MAX_CONCURRENT_PROBES', constraints: { ge: 0 } })],
      isPending: false,
      isError: false,
    });
    render(<ConfigForm group="advanced" />);

    const concurrent = screen.getByLabelText(/^Concurrent scans/);
    fireEvent.change(concurrent, { target: { value: ' ' } });

    expect(concurrent).toHaveAttribute('aria-invalid', 'true');
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  });

  it('offers only the periods a scan schedule accepts', () => {
    useOmInventoryConfig.mockReturnValue({
      data: [
        ...SETTINGS,
        setting({ key: 'SCHEDULE__period', type: 'str', value: 'minutes' }),
      ],
      isPending: false,
      isError: false,
    });
    render(<ConfigForm group="general" />);

    fireEvent.mouseDown(screen.getByRole('combobox'));

    expect(
      screen.getAllByRole('option').map((option) => option.textContent)
    ).toEqual(['minutes', 'hours', 'days']);
  });

  it('reports a failed reset', () => {
    useResetOmInventoryConfig.mockReturnValue({
      ...idle,
      isError: true,
      error: new Error('reset refused'),
    });
    render(<ConfigForm group="advanced" />);

    expect(screen.getByText('reset refused')).toBeInTheDocument();
  });

  it('names the field a refused reset would break by its label', () => {
    useResetOmInventoryConfig.mockReturnValue({
      ...idle,
      isError: true,
      error: new Error(
        JSON.stringify([
          {
            loc: ['body', 'SCHEDULE__period'],
            msg: 'Value error, SCHEDULE must be from 10 minutes to 1 day',
            type: 'value_error',
          },
        ])
      ),
    });
    render(<ConfigForm group="general" />);

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not reset: Period: Scan schedule must be from 10 minutes to 1 day'
    );
  });

  it('names the setting for a refusal of a value inside it', () => {
    useResetOmInventoryConfig.mockReturnValue({
      ...idle,
      isError: true,
      error: new Error(
        JSON.stringify([
          {
            loc: ['body', 'SCHEDULE__period', 'period'],
            msg: 'Field required',
            type: 'missing',
          },
        ])
      ),
    });
    render(<ConfigForm group="general" />);

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not reset: Period: Field required'
    );
  });

  it('names no field for a refusal that is not about the body', () => {
    useResetOmInventoryConfig.mockReturnValue({
      ...idle,
      isError: true,
      error: new Error(
        JSON.stringify([
          {
            loc: ['path', 'key'],
            msg: 'Setting cannot be overridden from the API.',
            type: 'value_error',
          },
        ])
      ),
    });
    render(<ConfigForm group="general" />);

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not reset: Setting cannot be overridden from the API.'
    );
  });

  it('names an invalid field on another tab by its label and tab', () => {
    const { rerender } = render(<ConfigForm group="advanced" />);
    fireEvent.change(screen.getByLabelText(/^Concurrent scans/), {
      target: { value: 'abc' },
    });
    rerender(<ConfigForm group="general" />);

    expect(
      screen.getByText('Concurrent scans (Advanced tab)')
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  });

  it("offers the schedule's switch and leaves PMM's own switch out", () => {
    useOmInventoryConfig.mockReturnValue({
      data: [
        setting({
          key: 'ENABLED',
          type: 'bool',
          value: true,
          reload: 'SETTING_RELOAD_NOT_OVERRIDABLE',
        }),
        setting({ key: 'AUTO_SCAN', type: 'bool', value: true }),
      ],
      isPending: false,
      isError: false,
    });

    render(<ConfigForm group="general" />);

    expect(screen.getAllByRole('switch')).toHaveLength(1);
    expect(screen.getByLabelText(/^Automatic node scans/)).toBeInTheDocument();
    expect(screen.queryByText('ENABLED')).toBeNull();
  });

  it('lists a pending change by its label', () => {
    render(<ConfigForm group="general" />);
    fireEvent.change(screen.getByLabelText(/^Scan every/), {
      target: { value: '60' },
    });

    const saveRow = screen.getByRole('button', { name: 'Save' })
      .parentElement as HTMLElement;
    expect(within(saveRow).getByText('Scan every')).toBeInTheDocument();
    expect(screen.queryByText('SCHEDULE__every')).toBeNull();
  });

  it('never sends ENABLED on Save', () => {
    const mutate = vi.fn();
    useUpdateOmInventoryConfig.mockReturnValue({ ...idle, mutate });
    useOmInventoryConfig.mockReturnValue({
      data: [
        ...SETTINGS,
        setting({
          key: 'ENABLED',
          type: 'bool',
          value: true,
          reload: 'SETTING_RELOAD_NOT_OVERRIDABLE',
        }),
      ],
      isPending: false,
      isError: false,
    });
    render(<ConfigForm group="general" />);

    fireEvent.change(screen.getByLabelText(/^Scan every/), {
      target: { value: '60' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));

    expect(mutate.mock.calls[0][0]).toEqual({ SCHEDULE__every: 60 });
  });

  it.each(['general', 'scanning', 'advanced'] as const)(
    'does not offer ENABLED, which PMM owns, on the %s tab',
    (group) => {
      useOmInventoryConfig.mockReturnValue({
        data: [
          ...SETTINGS,
          setting({
            key: 'ENABLED',
            type: 'bool',
            value: true,
            reload: 'SETTING_RELOAD_NOT_OVERRIDABLE',
          }),
        ],
        isPending: false,
        isError: false,
      });
      render(<ConfigForm group={group} />);

      expect(screen.queryByText('ENABLED')).toBeNull();
    }
  );

  it('shows a reader who may not act every value, and nothing to change one with', () => {
    asReadOnlyReader();
    useOmInventoryConfig.mockReturnValue({
      data: [
        ...SETTINGS,
        setting({ key: 'PROBE_DATABASE', type: 'bool', value: true }),
        setting({ key: 'SCHEDULE__period', type: 'str', value: 'minutes' }),
      ],
      isPending: false,
      isError: false,
    });

    const { rerender } = render(<ConfigForm group="advanced" />);

    const concurrent = screen.getByLabelText(/Concurrent scans/);
    expect(concurrent).toHaveAttribute('readonly');
    expect(concurrent).toHaveValue('4');
    expect(screen.queryByText('A whole number greater than zero.')).toBeNull();
    expect(screen.getByText('overridden')).toBeInTheDocument();
    expect(screen.queryByText('Reset')).toBeNull();
    expect(screen.queryByRole('button', { name: /Save/ })).toBeNull();
    expect(screen.getByTestId('om-config-read-only')).toHaveTextContent(
      "You don't have permission to change the configuration."
    );

    rerender(<ConfigForm group="general" />);

    expect(screen.getByRole('switch')).toBeDisabled();
    expect(screen.getByRole('combobox')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
  });

  it('shows a reader an invalid stored value without an error they cannot act on', () => {
    asReadOnlyReader();
    useOmInventoryConfig.mockReturnValue({
      data: [setting({ key: 'MAX_CONCURRENT_PROBES', value: 0 })],
      isPending: false,
      isError: false,
    });

    render(<ConfigForm group="advanced" />);

    expect(screen.getByLabelText(/Concurrent scans/)).toHaveAttribute(
      'aria-invalid',
      'false'
    );
  });
});
