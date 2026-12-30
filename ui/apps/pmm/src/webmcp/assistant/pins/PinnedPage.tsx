import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { TimeSeriesChart } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import { ASSISTANT_PAGES_PATH } from 'lib/constants';
import { type FC, type ReactNode, useMemo } from 'react';
import { Link } from 'react-router-dom';
import type { AssistantPage } from 'types/assistant.types';
import { BarsBlock } from '../blocks/BarsBlock';
import { BlockCard } from '../blocks/BlockCard';
import type { BlockSnapshot } from '../blocks/blocks.types';
import {
  formatPeriod,
  formatValue,
  toChartPoints,
} from '../blocks/blocks.utils';
import { StatBlock } from '../blocks/StatBlock';
import {
  isPageText,
  type PageContent,
  parsePageContent,
  toLoadInput,
} from '../pages/pageContent';
import { firstSentence } from './firstSentence';
import type { PinPeriod } from './loadPin';
import { Messages } from './pins.messages';
import { PinState } from './PinState';
import { usePinnedData } from './usePinnedData';

const PREVIEW_TYPES = ['timeseries', 'stat', 'bars'];
const PREVIEW_HEIGHT = 96;
const PREVIEW_BARS = 3;

const PreviewBody: FC<{ snapshot: BlockSnapshot }> = ({ snapshot }) => {
  const timeZone = useTimezone();

  switch (snapshot.type) {
    case 'timeseries':
      return (
        <TimeSeriesChart
          series={snapshot.data.series.map(({ name, points }) => ({
            label: name,
            data: toChartPoints(points),
          }))}
          step={snapshot.data.step * 1000}
          from={Date.parse(snapshot.from)}
          to={Date.parse(snapshot.to)}
          height={PREVIEW_HEIGHT}
          valueFormatter={(value) => formatValue(value, snapshot.unit)}
          timeZone={timeZone}
          ariaLabel={snapshot.title}
          // The page has room for the names of the series.
          sx={{ '& ul': { display: 'none' } }}
        />
      );
    case 'stat':
      return <StatBlock snapshot={snapshot} />;
    case 'bars': {
      const { bars, leftOut } = snapshot.data;
      const shown = bars.slice(0, PREVIEW_BARS);
      return (
        <BarsBlock
          snapshot={{
            ...snapshot,
            data: {
              bars: shown,
              leftOut: leftOut + bars.length - shown.length,
            },
          }}
        />
      );
    }
    default:
      return null;
  }
};

interface PreviewProps {
  title: string;
  block: string;
  period: PinPeriod;
}

const Preview: FC<PreviewProps> = ({ title, block, period }) => {
  const timezone = useTimezone();
  const { data, error } = usePinnedData(block, period);

  return (
    <Stack gap={0.5} sx={{ minWidth: 0 }}>
      <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
        {title}
      </Typography>
      {data && !error ? (
        <>
          <Typography variant="caption" color="text.secondary" component="p">
            {formatPeriod(data.snapshot, timezone, new Date())}
          </Typography>
          {data.hasFixedPeriod && (
            <Typography variant="caption" color="text.secondary" component="p">
              {Messages.fixedPeriod}
            </Typography>
          )}
          <PreviewBody snapshot={data.snapshot} />
        </>
      ) : (
        <PinState title={title} error={error} height={PREVIEW_HEIGHT} />
      )}
    </Stack>
  );
};

const PageSummary: FC<{ content: PageContent; period: PinPeriod }> = ({
  content: { range, blocks },
  period,
}) => {
  const text = blocks.find(isPageText)?.text;
  const sentence = text && firstSentence(text);
  const preview = blocks
    .filter((block) => !isPageText(block))
    .find(({ type }) => PREVIEW_TYPES.includes(type));
  const input = preview && toLoadInput(preview, range);

  return (
    <>
      {sentence && (
        <Typography
          variant="body2"
          color="text.secondary"
          sx={{ overflowWrap: 'anywhere' }}
        >
          {sentence}
        </Typography>
      )}
      {input && (
        <Preview
          title={String(input.title ?? '')}
          block={JSON.stringify(input)}
          period={period}
        />
      )}
    </>
  );
};

const readContent = (json: string): PageContent | undefined => {
  try {
    return parsePageContent(json);
  } catch {
    return undefined;
  }
};

interface PinnedPageProps extends PinPeriod {
  page: AssistantPage;
  actions: ReactNode;
}

// A pinned page in short, with the data of the period.
export const PinnedPage: FC<PinnedPageProps> = ({
  page: { pageId, title, content: json },
  actions,
  ...period
}) => {
  const content = useMemo(() => readContent(json), [json]);

  return (
    <BlockCard title={title} note={Messages.page} actions={actions}>
      {content ? (
        <PageSummary content={content} period={period} />
      ) : (
        <Alert severity="error">{Messages.pageUnreadable}</Alert>
      )}
      <Button
        size="small"
        component={Link}
        to={`${ASSISTANT_PAGES_PATH}/${pageId}`}
        aria-label={Messages.openPage(title)}
        sx={{ alignSelf: 'flex-start' }}
      >
        {Messages.open}
      </Button>
    </BlockCard>
  );
};
