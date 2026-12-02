import React, {
  FC, useCallback, useEffect, useState,
} from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2, PanelProps, dateTimeFormatTimeAgo } from '@grafana/data';
import { locationService } from '@grafana/runtime';
import { LoadingPlaceholder, useStyles2, useTheme2 } from '@grafana/ui';
import { getProblems } from './problems.service';
import { Problem, ProblemsResponse } from './problems.types';

const REFRESH_MS = 30000;

export const LOADING_TEXT = 'Checking alerts, health, Advisors and QAN…';
const GRAFANA_PREFIX = '/graph';

const SOURCE_LABELS: Record<Problem['source'], string> = {
  alert: 'Alert',
  health: 'Health',
  advisor: 'Advisor',
  qan: 'QAN',
};

const getStyles = (theme: GrafanaTheme2) => {
  const { colors } = theme.v1;
  const secondaryText = colors.textWeak;
  const weakBorder = colors.border2;
  const hoverBackground = colors.bg3;
  const smallFont = '12px';
  const mediumWeight = '500';
  const cellPadding = '4px 8px';
  const messagePadding = '8px';

  return {
    scroll: css`
    box-sizing: border-box;
    overflow-y: auto;
  `,
    table: css`
    width: 100%;
    border-collapse: collapse;
    font-size: ${smallFont};
    th {
      text-align: left;
      color: ${secondaryText};
      font-weight: ${mediumWeight};
      padding: ${cellPadding};
    }
    td {
      padding: ${cellPadding};
      border-top: 1px solid ${weakBorder};
    }
  `,
    row: css`
    cursor: pointer;
    &:hover {
      background: ${hoverBackground};
    }
  `,
    message: css`
    color: ${secondaryText};
    padding: ${messagePadding};
  `,
    footnote: css`
    color: ${secondaryText};
    font-size: ${smallFont};
    padding: ${messagePadding};
  `,
    dot: css`
    display: inline-block;
    width: 10px;
    height: 10px;
    border-radius: 50%;
  `,
  };
};

const severityColor = (theme: GrafanaTheme2, severity: Problem['severity']): string => {
  const { palette } = theme.v1;

  switch (severity) {
    case 'critical':
      return palette.redBase;
    case 'error':
      return palette.orange;
    case 'warning':
      return palette.yellow;
    default:
      return palette.blue80;
  }
};

const openProblem = (url: string) => {
  const target = new URL(url, window.location.origin);

  if (target.origin === window.location.origin && target.pathname.startsWith(`${GRAFANA_PREFIX}/`)) {
    locationService.push(target.pathname.slice(GRAFANA_PREFIX.length) + target.search);

    return;
  }

  window.open(url, '_top');
};

export const ProblemsPanel: FC<PanelProps> = ({ height }) => {
  const styles = useStyles2(getStyles);
  const theme = useTheme2();
  const [data, setData] = useState<ProblemsResponse | null>(null);
  const [failed, setFailed] = useState(false);

  const load = useCallback(async () => {
    try {
      setData(await getProblems());
      setFailed(false);
    } catch (e) {
      setFailed(true);
    }
  }, []);

  useEffect(() => {
    load();
    const timer = setInterval(load, REFRESH_MS);

    return () => clearInterval(timer);
  }, [load]);

  if (failed && !data) {
    return <div className={styles.message}>Couldn&apos;t load problems</div>;
  }

  if (!data) {
    return <LoadingPlaceholder className={styles.message} text={LOADING_TEXT} />;
  }

  const skipped = data.skipped ?? [];

  return (
    <div className={styles.scroll} style={{ height }}>
      {failed && <div className={styles.footnote}>Couldn&apos;t load problems</div>}
      {data.problems.length === 0 ? (
        <div className={styles.message}>Nothing needs attention</div>
      ) : (
        <table className={styles.table}>
          <thead>
            <tr>
              <th aria-label="Severity" />
              <th>Service</th>
              <th>What</th>
              <th>Source</th>
              <th>Since</th>
            </tr>
          </thead>
          <tbody>
            {data.problems.map((problem, i) => (
              <tr
                key={i}
                className={problem.url ? styles.row : undefined}
                onClick={problem.url ? () => openProblem(problem.url as string) : undefined}
                onKeyDown={(e) => {
                  if (problem.url && e.key === 'Enter') {
                    openProblem(problem.url);
                  }
                }}
                tabIndex={problem.url ? 0 : undefined}
              >
                <td>
                  <span
                    role="img"
                    aria-label={problem.severity}
                    className={styles.dot}
                    style={{ background: severityColor(theme, problem.severity) }}
                  />
                </td>
                <td>{problem.service ?? problem.node}</td>
                <td>{problem.what}</td>
                <td>{SOURCE_LABELS[problem.source]}</td>
                <td>{problem.since ? dateTimeFormatTimeAgo(problem.since) : '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {skipped.length > 0 && (
      <div className={styles.footnote}>{`Not checked: ${skipped.join(', ')}`}</div>
      )}
    </div>
  );
};
