import { SxProps, Theme } from '@mui/material/styles';

export const mergeSx = (
  sx: (SxProps<Theme> | undefined)[]
): NonNullable<SxProps<Theme>> =>
  sx
    .filter((item): item is NonNullable<typeof item> => item !== undefined)
    .reduce((acc, curr) => ({ ...acc, ...curr }), {});

export const visuallyHidden = {
  border: 0,
  clip: 'rect(0 0 0 0)',
  height: '1px',
  margin: '-1px',
  overflow: 'hidden',
  padding: 0,
  position: 'absolute',
  whiteSpace: 'nowrap',
  width: '1px',
} as const;
