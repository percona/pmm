import { Chip } from '@percona/peak-ui';
import type { FC } from 'react';
import type { CatalogApp } from '../Apps.data';
import { Messages } from '../Apps.messages';

export const AppStatusChip: FC<{ app: CatalogApp }> = ({ app }) => {
  if (app.state === 'enabled') {
    return app.update ? (
      <Chip size="small" color="info" label={Messages.status.update} />
    ) : (
      <Chip size="small" color="success" label={Messages.status.enabled} />
    );
  }

  if (app.state === 'disabled') {
    return <Chip size="small" label={Messages.status.disabled} />;
  }

  if (app.state === 'incompatible') {
    return (
      <Chip
        size="small"
        color="error"
        label={Messages.status.needs(app.requires)}
      />
    );
  }

  return null;
};
