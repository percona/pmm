import { Typography } from '@mui/material';
import { FC, useEffect, useState } from 'react';

const elapsed = (ms: number) => {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
};

/** What a running answer shows until HolmesGPT sends it, which it does in one piece at the end. */
export const AdreWorkingStatus: FC<{ startedAt: number; steps: number }> = ({
  startedAt,
  steps,
}) => {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, []);
  const time = elapsed(now - startedAt);
  return (
    <Typography role="status" sx={{ fontSize: 14, color: '#A9A7B0' }}>
      {steps > 0
        ? `Working… ${time} · ${steps} ${steps === 1 ? 'step' : 'steps'}`
        : `Thinking… ${time}`}
    </Typography>
  );
};
