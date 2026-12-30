import PushPin from '@mui/icons-material/PushPin';
import PushPinOutlined from '@mui/icons-material/PushPinOutlined';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';
import { useCreatePin, useDeletePin, usePins } from 'hooks/api/useAssistant';
import { enqueueSnackbar } from 'notistack';
import { type FC, useMemo } from 'react';
import { Messages } from './blocks.messages';
import type { BlockSnapshot } from './blocks.types';
import { toBlockInput } from './toBlockInput';

// Keeps what a block shows, not its data, on the assistant's page; pressed again, it takes the pin away.
export const PinButton: FC<{ snapshot: BlockSnapshot; tabIndex?: number }> = ({
  snapshot,
  tabIndex,
}) => {
  const block = useMemo(
    () => JSON.stringify(toBlockInput(snapshot)),
    [snapshot]
  );
  const { data: pins } = usePins();
  const { mutate: createPin, isPending: isCreating } = useCreatePin();
  const { mutate: deletePin, isPending: isDeleting } = useDeletePin();
  const pin = pins?.find((pin) => pin.block === block);
  const label = pin ? Messages.unpin : Messages.pin;

  const toggle = () => {
    if (isCreating || isDeleting) {
      return;
    }
    if (pin) {
      deletePin(pin.pinId);
    } else {
      createPin(
        { title: snapshot.title, block },
        {
          onSuccess: () =>
            enqueueSnackbar(Messages.pinned, { variant: 'success' }),
        }
      );
    }
  };

  return (
    <Tooltip title={label}>
      <IconButton
        size="small"
        aria-label={label}
        tabIndex={tabIndex}
        color={pin ? 'primary' : 'default'}
        onClick={toggle}
      >
        {pin ? (
          <PushPin fontSize="inherit" />
        ) : (
          <PushPinOutlined fontSize="inherit" />
        )}
      </IconButton>
    </Tooltip>
  );
};
