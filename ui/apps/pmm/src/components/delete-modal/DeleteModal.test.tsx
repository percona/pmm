import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { type ComponentProps, type FC, useState } from 'react';
import { TestWrapper } from 'utils/testWrapper';
import { DeleteModal } from './DeleteModal';

const renderModal = (props: Partial<ComponentProps<typeof DeleteModal>>) => {
  const onConfirm = vi.fn().mockResolvedValue(undefined);

  render(
    <TestWrapper>
      <DeleteModal
        open
        title="Delete it?"
        message="It goes away."
        confirmLabel="Delete"
        testId="x"
        onConfirm={onConfirm}
        onClose={vi.fn()}
        {...props}
      />
    </TestWrapper>
  );

  return { onConfirm };
};

const deferred = () => {
  let resolve: () => void = () => {};
  const promise = new Promise<void>((res) => {
    resolve = res;
  });
  return { promise, resolve };
};

// Mirrors the inventory pages: the dialog closes once its delete settles
const Harness: FC<{
  onConfirm: (force: boolean) => Promise<void>;
  onClose?: () => void;
}> = ({ onConfirm, onClose }) => {
  const [open, setOpen] = useState(true);

  return (
    <TestWrapper>
      <button data-testid="open-delete-modal" onClick={() => setOpen(true)} />
      <DeleteModal
        open={open}
        title="Delete service"
        message="By deleting service “mysql-1”"
        forceDescription="Force description"
        confirmLabel="Delete"
        testId="inventory-delete-modal"
        onConfirm={async (force) => {
          await onConfirm(force);
          setOpen(false);
        }}
        onClose={() => {
          onClose?.();
          setOpen(false);
        }}
      />
    </TestWrapper>
  );
};

const getModal = () => screen.getByTestId('inventory-delete-modal');
const queryModal = () => screen.queryByTestId('inventory-delete-modal');

const clickBackdrop = () => {
  const container = getModal().querySelector(
    '.MuiDialog-container'
  ) as HTMLElement;
  fireEvent.mouseDown(container);
  fireEvent.click(container);
};

describe('DeleteModal', () => {
  it('renders the force checkbox only with a force description', () => {
    const { unmount } = render(
      <TestWrapper>
        <DeleteModal
          open
          title="Delete it?"
          message="It goes away."
          confirmLabel="Delete"
          testId="x"
          onConfirm={vi.fn()}
          onClose={vi.fn()}
        />
      </TestWrapper>
    );

    expect(screen.queryByTestId('x-force')).not.toBeInTheDocument();
    unmount();

    renderModal({ forceDescription: 'Also removes the agents.' });

    expect(screen.getByTestId('x-force')).toBeInTheDocument();
    expect(screen.getByText('Also removes the agents.')).toBeVisible();
  });

  it('renders children under the message', () => {
    renderModal({ children: <li>item-1</li> });

    expect(screen.getByText('item-1')).toBeVisible();
  });

  it('passes the force choice to onConfirm', async () => {
    const { onConfirm } = renderModal({ forceDescription: 'Force it.' });

    fireEvent.click(screen.getByTestId('x-force'));
    fireEvent.click(screen.getByTestId('x-confirm'));

    await waitFor(() => expect(onConfirm).toHaveBeenCalledWith(true));
  });

  it('builds test ids from testId', () => {
    renderModal({});

    ['x', 'x-title', 'x-message', 'x-cancel', 'x-confirm'].forEach((id) =>
      expect(screen.getByTestId(id)).toBeInTheDocument()
    );
  });

  it('closes on Cancel, Escape, the close icon and the backdrop while idle', () => {
    const onClose = vi.fn();
    render(<Harness onConfirm={vi.fn()} onClose={onClose} />);

    fireEvent.click(screen.getByTestId('inventory-delete-modal-cancel'));
    fireEvent.click(screen.getByTestId('open-delete-modal'));
    fireEvent.keyDown(getModal(), { key: 'Escape' });
    fireEvent.click(screen.getByTestId('open-delete-modal'));
    fireEvent.click(within(getModal()).getByTestId('close-dialog-icon'));
    fireEvent.click(screen.getByTestId('open-delete-modal'));
    clickBackdrop();

    expect(onClose).toHaveBeenCalledTimes(4);
  });

  it('cannot be dismissed while its delete runs', async () => {
    const { promise, resolve } = deferred();
    const onClose = vi.fn();
    render(<Harness onConfirm={() => promise} onClose={onClose} />);

    fireEvent.click(screen.getByTestId('inventory-delete-modal-confirm'));

    const modal = getModal();
    expect(within(modal).getByRole('progressbar')).toBeInTheDocument();
    expect(
      within(modal).getByTestId('inventory-delete-modal-cancel')
    ).toBeDisabled();
    expect(
      within(modal).getByTestId('inventory-delete-modal-confirm')
    ).toBeDisabled();
    expect(within(modal).getByRole('checkbox')).toBeDisabled();

    fireEvent.click(within(modal).getByTestId('inventory-delete-modal-cancel'));
    fireEvent.keyDown(modal, { key: 'Escape' });
    fireEvent.click(within(modal).getByTestId('close-dialog-icon'));
    clickBackdrop();

    expect(onClose).not.toHaveBeenCalled();
    expect(queryModal()).toBeInTheDocument();

    await act(async () => resolve());

    await waitFor(() => expect(queryModal()).not.toBeInTheDocument());
    expect(onClose).not.toHaveBeenCalled();
  });

  it('resets Force mode after a delete', async () => {
    const { promise, resolve } = deferred();
    render(<Harness onConfirm={() => promise} />);

    fireEvent.click(within(getModal()).getByRole('checkbox'));
    fireEvent.click(screen.getByTestId('inventory-delete-modal-confirm'));
    await act(async () => resolve());
    fireEvent.click(screen.getByTestId('open-delete-modal'));

    const modal = getModal();
    expect(within(modal).queryByRole('progressbar')).not.toBeInTheDocument();
    expect(
      within(modal).getByTestId('inventory-delete-modal-confirm')
    ).toBeEnabled();
    expect(
      within(modal).getByTestId('inventory-delete-modal-cancel')
    ).toBeEnabled();
    expect(within(modal).getByRole('checkbox')).not.toBeChecked();
  });
});
