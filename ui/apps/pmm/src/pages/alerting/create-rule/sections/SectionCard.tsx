import { useState, type FC, type PropsWithChildren } from 'react';
import Avatar from '@mui/material/Avatar';
import ButtonBase from '@mui/material/ButtonBase';
import Collapse from '@mui/material/Collapse';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';

interface Props extends PropsWithChildren {
  step: number;
  title: string;
  subtitle?: string;
  // A collapsible card starts closed and opens from its header.
  collapsible?: boolean;
  'data-testid'?: string;
}

const StepHeader: FC<Pick<Props, 'step' | 'title' | 'subtitle'>> = ({
  step,
  title,
  subtitle,
}) => (
  <Stack direction="row" alignItems="center" gap={1.5} minWidth={0}>
    <Avatar
      sx={{
        width: 28,
        height: 28,
        fontSize: 14,
        bgcolor: 'primary.main',
        color: 'primary.contrastText',
      }}
    >
      {step}
    </Avatar>
    <Stack minWidth={0} alignItems="flex-start">
      <Typography variant="h6">{title}</Typography>
      {subtitle && (
        <Typography variant="body2" color="text.secondary" textAlign="left">
          {subtitle}
        </Typography>
      )}
    </Stack>
  </Stack>
);

// One numbered step of the create-rule form.
export const SectionCard: FC<Props> = ({
  step,
  title,
  subtitle,
  collapsible = false,
  'data-testid': testId,
  children,
}) => {
  const [open, setOpen] = useState(!collapsible);

  return (
    <Paper variant="outlined" sx={{ p: 3 }} data-testid={testId}>
      {collapsible ? (
        <ButtonBase
          aria-expanded={open}
          onClick={() => setOpen((value) => !value)}
          sx={{ width: '100%', justifyContent: 'space-between', gap: 2 }}
        >
          <StepHeader step={step} title={title} subtitle={subtitle} />
          <ExpandMoreIcon
            sx={{
              transform: open ? 'rotate(180deg)' : 'none',
              transition: 'transform 150ms',
            }}
          />
        </ButtonBase>
      ) : (
        <StepHeader step={step} title={title} subtitle={subtitle} />
      )}
      <Collapse in={open} unmountOnExit>
        <Stack gap={2} mt={2}>
          {children}
        </Stack>
      </Collapse>
    </Paper>
  );
};

export default SectionCard;
