import type { FC } from 'react';
import {
  CodeBlock,
  DetailsPane,
  type DetailsPaneNavigation,
} from '@percona/peak-ui';
import ShareOutlinedIcon from '@mui/icons-material/ShareOutlined';
import type { Template } from 'types/alert-templates.types';
import { useCopyWithToast } from 'hooks/utils/useCopyWithToast';
import { Messages } from './TemplateDetailsPane.messages';
import {
  TemplateDetailsTab,
  type TemplateDetailsActions,
} from './TemplateDetailsTab';

interface Props extends TemplateDetailsActions {
  template?: Template;
  onClose: () => void;
  navigation: DetailsPaneNavigation;
}

export const TemplateDetailsPane: FC<Props> = ({
  template,
  onClose,
  navigation,
  ...actions
}) => {
  const copyWithToast = useCopyWithToast();

  return (
    <DetailsPane
      open={!!template}
      onClose={onClose}
      navigation={navigation}
      labels={Messages.labels}
      actions={[
        {
          label: Messages.actions.copyLink,
          icon: <ShareOutlinedIcon />,
          onClick: () =>
            copyWithToast(
              window.location.href,
              Messages.copyLink.success,
              Messages.copyLink.error
            ),
          buttonProps: { 'data-testid': 'template-details-copy-link' },
        },
      ]}
      data-testid="template-details-pane"
      previousButtonProps={{ 'data-testid': 'template-details-previous' }}
      nextButtonProps={{ 'data-testid': 'template-details-next' }}
      closeButtonProps={{ 'data-testid': 'template-details-close' }}
      tabs={
        template
          ? [
              {
                value: 'details',
                label: Messages.tabs.details,
                content: (
                  <TemplateDetailsTab template={template} {...actions} />
                ),
                tabProps: { 'data-testid': 'template-details-tab-details' },
              },
              {
                value: 'raw-data',
                label: Messages.tabs.rawData,
                content: (
                  <CodeBlock
                    content={template.yaml}
                    language="yaml"
                    copyable
                    data-testid="template-details-yaml"
                  />
                ),
                tabProps: { 'data-testid': 'template-details-tab-raw-data' },
              },
            ]
          : []
      }
    />
  );
};

export default TemplateDetailsPane;
