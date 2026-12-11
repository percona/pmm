import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import { Page } from 'components/page';
import { useDataActions, useInventory } from 'hooks/api/useAiControlPlane';
import { PMM_AI_DATA_PATH } from 'lib/constants';
import type { FC } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import type { DataActionKind } from 'types/aiControlPlane.types';
import { ApprovalsTab } from '../components/ApprovalsTab';
import { EvalsTab } from '../components/EvalsTab';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { RcaTab } from '../components/RcaTab';
import {
  isRange,
  PageIntro,
  PageTabs,
  RANGES,
  RangeToggle,
} from '../shared/components';
import { formatCount } from '../shared/format';
import { KpiGrid, KpiTile } from '../shared/Tiles';
import { ActionsTable } from './ActionsTable';
import { Messages } from './data.messages';
import { DbRolesTab } from './DbRolesTab';

const TABS = ['actions', 'approvals', 'roles', 'quality', 'rca'] as const;

type DataTab = (typeof TABS)[number];

const isTab = (t?: string): t is DataTab => TABS.includes(t as DataTab);

const KINDS: DataActionKind[] = ['read', 'write', 'ddl'];

const ActionsView: FC = () => {
  const [params, setParams] = useSearchParams();
  const rangeParam = params.get('range');
  const range = isRange(rangeParam) ? rangeParam : '24h';
  const agent = params.get('agent') ?? '';
  const kindParam = params.get('kind') ?? '';
  const kind = KINDS.includes(kindParam as DataActionKind) ? kindParam : '';
  const { data, isLoading, error } = useDataActions(RANGES[range], agent, kind);
  const inventory = useInventory();
  const agents = [
    ...new Set([
      ...(inventory.data ?? []).map((a) => a.name),
      ...(data?.actions ?? []).map((a) => a.agent),
    ]),
  ].sort();
  const set = (key: string, value: string, fallback = '') => {
    const next = new URLSearchParams(params);
    if (value && value !== fallback) {
      next.set(key, value);
    } else {
      next.delete(key);
    }
    setParams(next, { replace: true });
  };
  const t = data?.totals;

  return (
    <Stack sx={{ gap: 2 }}>
      <Stack
        direction="row"
        sx={{ gap: 1.5, flexWrap: 'wrap', alignItems: 'center' }}
      >
        <RangeToggle value={range} onChange={(v) => set('range', v, '24h')} />
        <TextField
          select
          size="small"
          label={Messages.filters.agent}
          value={agents.includes(agent) ? agent : ''}
          onChange={(e) => set('agent', e.target.value)}
          sx={{ width: 220 }}
          slotProps={{
            select: { displayEmpty: true },
            inputLabel: { shrink: true },
          }}
          data-testid="ai-actions-agent"
        >
          <MenuItem value="">{Messages.filters.allAgents}</MenuItem>
          {agents.map((a) => (
            <MenuItem key={a} value={a}>
              {a}
            </MenuItem>
          ))}
        </TextField>
        <TextField
          select
          size="small"
          label={Messages.filters.kind}
          value={kind}
          onChange={(e) => set('kind', e.target.value)}
          sx={{ width: 180 }}
          slotProps={{
            select: { displayEmpty: true },
            inputLabel: { shrink: true },
          }}
          data-testid="ai-actions-kind"
        >
          <MenuItem value="">{Messages.filters.allKinds}</MenuItem>
          {KINDS.map((k) => (
            <MenuItem key={k} value={k}>
              {Messages.kind[k]}
            </MenuItem>
          ))}
        </TextField>
      </Stack>
      {error && <GovernanceErrorAlert error={error} />}
      <KpiGrid min={140}>
        <KpiTile
          label={Messages.totals.reads}
          value={formatCount(t?.reads)}
          loading={isLoading}
          testId="ai-actions-reads"
        />
        <KpiTile
          label={Messages.totals.writes}
          value={formatCount(t?.writes)}
          loading={isLoading}
          testId="ai-actions-writes"
        />
        <KpiTile
          label={Messages.totals.ddl}
          value={formatCount(t?.ddl)}
          loading={isLoading}
        />
        <KpiTile
          label={Messages.totals.pending}
          value={formatCount(t?.pending)}
          tone={t?.pending ? 'warning' : undefined}
          to={`${PMM_AI_DATA_PATH}/approvals`}
          loading={isLoading}
        />
        <KpiTile
          label={Messages.totals.rejected}
          value={formatCount(t?.rejected)}
          tone={t?.rejected ? 'error' : undefined}
          loading={isLoading}
        />
      </KpiGrid>
      <ActionsTable
        tableName="ai-data-actions"
        actions={data?.actions ?? []}
        isLoading={isLoading}
        filtered={!!agent || !!kind}
      />
    </Stack>
  );
};

export const DataAccessPage: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  const active: DataTab = isTab(tab) ? tab : 'actions';
  const navigate = useNavigate();

  return (
    <Page title={Messages.title} maxWidth="full" surface="canvas">
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-data-access">
        <PageIntro>{Messages.intro}</PageIntro>
        <PageTabs<DataTab>
          testId="ai-data-tabs"
          value={active}
          onChange={(v) => navigate(`${PMM_AI_DATA_PATH}/${v}`)}
          tabs={TABS.map((value) => ({ value, label: Messages.tabs[value] }))}
        />
        {active === 'actions' && <ActionsView />}
        {active === 'approvals' && <ApprovalsTab />}
        {active === 'roles' && <DbRolesTab />}
        {active === 'quality' && <EvalsTab />}
        {active === 'rca' && <RcaTab />}
      </Stack>
    </Page>
  );
};
