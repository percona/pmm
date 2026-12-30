import { useMessage, useMessageIds } from '@mui/x-chat/headless';
import type { ComponentPropsWithRef, FC } from 'react';
import { isToolStep, sourcesFromParts } from './steps';
import { Messages } from './steps.messages';
import { useToolTitles } from './useToolTitles';

interface StepsStatusProps extends ComponentPropsWithRef<'div'> {
  // The chat passes it to every slot; it is no attribute.
  ownerState?: object;
}

// The chat's status for screen readers, which also names the current step: the message itself stays silent while it is busy.
export const StepsStatus: FC<StepsStatusProps> = ({
  ownerState: _,
  children,
  ...props
}) => {
  const message = useMessage(useMessageIds().at(-1) ?? '');
  const titles = useToolTitles();
  const step =
    message?.status === 'streaming'
      ? sourcesFromParts(message.parts, { streaming: true, titles })
          .filter(isToolStep)
          .at(-1)
      : undefined;

  if (!step) {
    return <div {...props}>{children}</div>;
  }
  const [doing] = step.label;
  return (
    <div {...props}>
      {step.state === 'failed'
        ? Messages.withReason(doing, Messages.states.failed)
        : doing}
    </div>
  );
};
