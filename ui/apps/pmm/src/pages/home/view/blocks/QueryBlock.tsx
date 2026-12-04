import { FC } from 'react';
import Box from '@mui/material/Box';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useQueryDetail } from 'hooks/api/useQan';
import { formatValue, qanQueryUrl } from '../../home.utils';
import { BlockFrame } from './BlockFrame';
import { BlockProps } from './blocks.types';

const mono = { fontFamily: 'monospace', whiteSpace: 'pre-wrap', m: 0 };

export const QueryBlock: FC<BlockProps> = ({
  block,
  window,
  shared,
  onEmptyChange,
}) => {
  const serviceName = block.serviceName ?? '';
  const queryid = block.queryid ?? '';
  const { data, isLoading, error } = useQueryDetail(
    serviceName,
    queryid,
    window
  );

  // QAN answers with an empty result when nothing matches, as when LBAC hides the service.
  const empty = !data?.fingerprint || data.count === 0;
  const facts: [string, string][] = [];
  if (data) {
    facts.push(
      ['Avg latency', formatValue(data.avgLatency, 's')],
      ['Count', formatValue(data.count)]
    );
    if (data.rowsExamined !== undefined) {
      facts.push(['Rows examined', formatValue(data.rowsExamined)]);
    }
    if (data.rowsSent !== undefined) {
      facts.push(['Rows sent', formatValue(data.rowsSent)]);
    }
  }

  return (
    <BlockFrame
      id={block.id}
      title={block.title}
      loading={isLoading}
      error={error}
      empty={empty}
      shared={shared}
      onEmptyChange={onEmptyChange}
    >
      {data && (
        <Stack spacing={1}>
          <Typography variant="body2" sx={mono}>
            {data.fingerprint}
          </Typography>
          {data.example && (
            <Typography variant="body2" color="text.secondary" sx={mono}>
              {data.example}
            </Typography>
          )}
          <Stack direction="row" spacing={3} useFlexGap flexWrap="wrap">
            {facts.map(([label, value]) => (
              <Box key={label}>
                <Typography variant="caption" color="text.secondary">
                  {label}
                </Typography>
                <Typography variant="body2">{value}</Typography>
              </Box>
            ))}
          </Stack>
          {data.plan && (
            <Typography component="pre" variant="body2" sx={mono}>
              {data.plan}
            </Typography>
          )}
          <Link href={qanQueryUrl(serviceName, queryid, window, 'explain')}>
            Open EXPLAIN in QAN
          </Link>
        </Stack>
      )}
    </BlockFrame>
  );
};
