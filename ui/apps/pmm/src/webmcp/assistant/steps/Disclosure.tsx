import ExpandMore from '@mui/icons-material/ExpandMore';
import Box from '@mui/material/Box';
import Link from '@mui/material/Link';
import { useMessageContentTabIndex } from '@mui/x-chat/headless';
import { type FC, type PropsWithChildren, useId, useState } from 'react';

// A closed line of a message that opens what it names. The content only renders once it is open.
export const Disclosure: FC<PropsWithChildren<{ label: string }>> = ({
  label,
  children,
}) => {
  const id = useId();
  const tabIndex = useMessageContentTabIndex();
  const [open, setOpen] = useState(false);

  return (
    <Box sx={{ minWidth: 0 }}>
      <Link
        component="button"
        type="button"
        variant="caption"
        color="text.secondary"
        underline="hover"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        tabIndex={tabIndex}
        onClick={() => setOpen(!open)}
        sx={{
          display: 'inline-flex',
          alignItems: 'center',
          textAlign: 'start',
        }}
      >
        {label}
        <ExpandMore
          fontSize="small"
          sx={{ transform: open ? 'rotate(180deg)' : undefined }}
        />
      </Link>
      {open && (
        <Box id={id} sx={{ mt: 0.5 }}>
          {children}
        </Box>
      )}
    </Box>
  );
};
