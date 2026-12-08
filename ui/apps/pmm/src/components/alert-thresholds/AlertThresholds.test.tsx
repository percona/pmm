import { act, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { vi } from 'vitest';
import type {
  ListThresholdsResponse,
  ThresholdScope,
} from 'types/alerting.types';
import { TestWrapper } from 'utils/testWrapper';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import AlertThresholds from './AlertThresholds';
import { Messages } from './AlertThresholds.messages';
import type { AlertThresholdsTarget } from './AlertThresholds.types';

const mocks = vi.hoisted(() => ({
  useThresholds: vi.fn(),
  usePrometheusAlertRules: vi.fn(),
  applyThresholds: vi.fn(),
}));

vi.mock('hooks/api/useThresholds', () => ({
  useThresholds: mocks.useThresholds,
  useBatchUpdateThresholds: () => ({ mutateAsync: mocks.applyThresholds }),
  thresholdsQueryKey: (scope: string, target: string) => [
    'alerting:thresholds',
    scope,
    target,
  ],
}));

vi.mock('hooks/api/usePrometheusAlertRules', () => ({
  usePrometheusAlertRules: mocks.usePrometheusAlertRules,
  PROMETHEUS_ALERT_RULES_QUERY_KEY: ['alerting:prometheusRules'],
}));

// Held as stable module-level objects on purpose: TanStack Query's structural sharing
// keeps `data` referentially stable across refetches that change nothing, and the fix
// under test relies on that identity to decide when to re-seed the form.
const THRESHOLDS: Record<string, ListThresholdsResponse> = {
  'node-1': {
    thresholds: [
      {
        ruleId: 'rule-1',
        paramName: 'threshold',
        defaultValue: 80,
        effectiveValue: 90,
        isOverridden: true,
        unit: 'PARAM_UNIT_PERCENTAGE',
      },
    ],
  } as ListThresholdsResponse,
  'node-2': {
    thresholds: [
      {
        ruleId: 'rule-1',
        paramName: 'threshold',
        defaultValue: 80,
        effectiveValue: 70,
        isOverridden: true,
        unit: 'PARAM_UNIT_PERCENTAGE',
      },
    ],
  } as ListThresholdsResponse,
  'service-1': {
    thresholds: [
      {
        ruleId: 'rule-1',
        paramName: 'threshold',
        defaultValue: 80,
        effectiveValue: 80,
        isOverridden: false,
        unit: 'PARAM_UNIT_PERCENTAGE',
      },
    ],
  } as ListThresholdsResponse,
};

// A fresh object each call, as a real Grafana response is: the payload carries
// evaluation timestamps that change on nearly every poll.
const rulesResponse = () => ({
  data: {
    groups: [
      { rules: [{ name: 'CPU load', labels: { pmm_rule_id: 'rule-1' } }] },
    ],
  },
});

let rulesData: ReturnType<typeof rulesResponse> | undefined;
let rulesLoading: boolean;

// A fresh element tree per call: re-rendering the identical element object lets React
// bail out, and these tests need the hooks re-read after a mock changes.
let openTarget: (target: AlertThresholdsTarget) => void;

// Holds the opened target the way the Nodes and Services pages do
const Harness = () => {
  const [target, setTarget] = useState<AlertThresholdsTarget | null>(null);
  openTarget = setTarget;

  return <AlertThresholds target={target} onClose={() => setTarget(null)} />;
};

const buildTree = () => (
  <TestWrapper>
    {wrapWithQueryProvider(wrapWithSnackbarProvider(<Harness />))}
  </TestWrapper>
);

const renderModal = () => {
  const result = render(buildTree());

  return { ...result, refresh: () => result.rerender(buildTree()) };
};

const NODE: ThresholdScope = 'THRESHOLD_SCOPE_NODE';
const SERVICE: ThresholdScope = 'THRESHOLD_SCOPE_SERVICE';

const openFor = (id: string, scope: ThresholdScope = NODE) =>
  act(() => openTarget({ scope, id, name: id }));

const overrideInput = () =>
  screen.getAllByRole('spinbutton')[0] as HTMLInputElement;

const type = (value: string) =>
  fireEvent.change(overrideInput(), { target: { value } });

beforeEach(() => {
  rulesData = rulesResponse();
  rulesLoading = false;
  mocks.applyThresholds.mockReset();
  mocks.applyThresholds.mockResolvedValue({});
  mocks.useThresholds.mockImplementation(
    (_scope: ThresholdScope, target: string) => ({
      data: THRESHOLDS[target],
      isLoading: false,
    })
  );
  mocks.usePrometheusAlertRules.mockImplementation(() => ({
    data: rulesData,
    isLoading: rulesLoading,
  }));
});

describe('AlertThresholds', () => {
  it('seeds each field with the effective value once thresholds arrive', () => {
    renderModal();
    openFor('node-1');

    expect(overrideInput().value).toBe('90');
  });

  it('waits for the rule titles before showing the table', () => {
    rulesData = undefined;
    rulesLoading = true;
    const { refresh } = renderModal();
    openFor('node-1');

    expect(screen.getByText(Messages.loading)).toBeInTheDocument();

    rulesData = rulesResponse();
    rulesLoading = false;
    act(refresh);

    expect(screen.getByText('CPU load')).toBeInTheDocument();
    expect(overrideInput().value).toBe('90');
  });

  it('hides rows whose rule is not in Grafana', () => {
    const withDeletedRule: ListThresholdsResponse = {
      thresholds: [
        ...THRESHOLDS['node-1'].thresholds!,
        { ...THRESHOLDS['node-1'].thresholds![0], ruleId: 'deleted-rule' },
      ],
    };
    mocks.useThresholds.mockImplementation(() => ({
      data: withDeletedRule,
      isLoading: false,
    }));

    renderModal();
    openFor('node-1');

    expect(screen.getAllByRole('spinbutton')).toHaveLength(1);
  });

  it('shows an error instead of the empty state when the thresholds fail to load', () => {
    mocks.useThresholds.mockImplementation(() => ({
      data: undefined,
      isLoading: false,
      isError: true,
    }));

    renderModal();
    openFor('node-1');

    expect(screen.getByText(Messages.error(NODE))).toBeInTheDocument();
    expect(screen.queryByText(Messages.empty(NODE))).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: Messages.actions.submit })
    ).toBeDisabled();
  });

  // A failed refetch keeps the last successful data, so rows are not empty here.
  it('disables Submit when a refetch fails after a successful load', () => {
    mocks.useThresholds.mockImplementation(
      (_scope: ThresholdScope, target: string) => ({
        data: THRESHOLDS[target],
        isLoading: false,
        isError: true,
      })
    );

    renderModal();
    openFor('node-1');

    expect(screen.getByText(Messages.error(NODE))).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: Messages.actions.submit })
    ).toBeDisabled();
  });

  // A reopened node shows cached rows and refetches in the background; the refetch must
  // not throw away what the operator has typed in the meantime.
  it('keeps a typed value when the thresholds are refetched', () => {
    const { refresh } = renderModal();
    openFor('node-1');

    type('42');

    const refetched = structuredClone(THRESHOLDS['node-1']);
    refetched.thresholds![0].effectiveValue = 91;
    mocks.useThresholds.mockImplementation(() => ({
      data: refetched,
      isLoading: false,
    }));
    act(refresh);

    expect(overrideInput().value).toBe('42');
  });

  // The rules query key is shared with the alerts page, which polls it every 5s, so a
  // fresh-but-equivalent payload arrives repeatedly whenever that page is mounted.
  it('keeps a typed value when an equivalent rules payload arrives again', () => {
    rulesData = rulesResponse();
    const { refresh } = renderModal();
    openFor('node-1');

    type('42');

    rulesData = rulesResponse();
    act(refresh);

    expect(overrideInput().value).toBe('42');
  });

  it('shows the new node values after reopening for a different node', () => {
    renderModal();
    openFor('node-1');
    type('42');

    fireEvent.click(
      screen.getByRole('button', { name: Messages.actions.cancel })
    );
    openFor('node-2');

    expect(overrideInput().value).toBe('70');
  });

  it('discards abandoned edits when the same node is reopened', () => {
    renderModal();
    openFor('node-1');
    type('42');

    fireEvent.click(
      screen.getByRole('button', { name: Messages.actions.cancel })
    );
    openFor('node-1');

    expect(overrideInput().value).toBe('90');
  });

  it('blocks a second submit while the batch is in flight', async () => {
    mocks.applyThresholds.mockReturnValue(new Promise(() => {}));

    renderModal();
    openFor('node-1');
    type('95');

    const submit = screen.getByRole('button', {
      name: Messages.actions.submit,
    });
    await act(async () => {
      fireEvent.click(submit);
    });

    expect(mocks.applyThresholds).toHaveBeenCalledTimes(1);
    expect(submit).toBeDisabled();
  });

  it('edits a service with service wording and scope', async () => {
    renderModal();
    openFor('service-1', SERVICE);

    expect(mocks.useThresholds).toHaveBeenLastCalledWith(
      SERVICE,
      'service-1',
      expect.objectContaining({ enabled: true })
    );
    expect(screen.getByText(Messages.title('service-1'))).toBeInTheDocument();

    type('95');
    await act(async () => {
      fireEvent.click(
        screen.getByRole('button', { name: Messages.actions.submit })
      );
    });

    expect(mocks.applyThresholds).toHaveBeenCalledWith([
      {
        scope: SERVICE,
        target: 'service-1',
        ruleId: 'rule-1',
        paramName: 'threshold',
        value: 95,
      },
    ]);
  });

  it('tells a service with no overridable rules apart from a node', () => {
    const empty: ListThresholdsResponse = { thresholds: [] };
    mocks.useThresholds.mockImplementation(() => ({
      data: empty,
      isLoading: false,
    }));

    renderModal();
    openFor('service-1', SERVICE);

    expect(
      screen.getByText(
        'No alert rules support threshold overrides for this service.'
      )
    ).toBeInTheDocument();
  });
});
