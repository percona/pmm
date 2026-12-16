import { enqueueSnackbar } from 'notistack';
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { PMM_APPS_PATH } from 'lib/constants';
import { useAppsCatalog } from './Apps.context';
import type { CatalogApp } from './Apps.data';
import { Messages } from './Apps.messages';
import { EnableAppDialog } from './components/EnableAppDialog';

// Stand-in for the download, signature check and enable round trip.
const FAKE_LATENCY_MS = 1200;

export const useAppActions = () => {
  const navigate = useNavigate();
  const { setState, applyUpdate } = useAppsCatalog();
  const [pending, setPending] = useState<CatalogApp>();
  const [busy, setBusy] = useState(false);

  const confirm = (app: CatalogApp) => {
    setBusy(true);
    setTimeout(() => {
      setState(app.slug, 'enabled');
      setBusy(false);
      setPending(undefined);
      enqueueSnackbar(
        app.state === 'available'
          ? Messages.toast.added(app.name)
          : Messages.toast.enabled(app.name),
        { variant: 'success' }
      );
    }, FAKE_LATENCY_MS);
  };

  return {
    open: (app: CatalogApp) => navigate(`${PMM_APPS_PATH}/${app.slug}`),
    requestEnable: setPending,
    disable: (app: CatalogApp) => {
      setState(app.slug, app.source === 'included' ? 'disabled' : 'available');
      enqueueSnackbar(Messages.toast.disabled(app.name), { variant: 'info' });
    },
    update: (app: CatalogApp) => {
      applyUpdate(app.slug);
      enqueueSnackbar(Messages.toast.updated(app.name), { variant: 'success' });
    },
    dialog: (
      <EnableAppDialog
        app={pending}
        busy={busy}
        onCancel={() => setPending(undefined)}
        onConfirm={confirm}
      />
    ),
  };
};
