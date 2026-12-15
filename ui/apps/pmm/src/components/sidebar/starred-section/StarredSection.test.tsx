import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { ThemeContextProvider, pmmThemeOptions } from '@percona/peak-ui';
import type { NavItem } from 'types/navigation.types';
import { wrapWithRouter } from 'utils/testUtils';
import StarredSection from './StarredSection';

const { enqueueSnackbar } = vi.hoisted(() => ({ enqueueSnackbar: vi.fn() }));

vi.mock('notistack', () => ({ enqueueSnackbar }));

const ITEMS: NavItem[] = [
  { id: 'first', text: 'First', url: '/first' },
  { id: 'second', text: 'Second', url: '/second' },
  { id: 'third', text: 'Third', url: '/third' },
];

const FOURTH: NavItem = { id: 'fourth', text: 'Fourth', url: '/fourth' };

const section = (
  items = ITEMS,
  {
    drawerOpen = true,
    onReorder = vi.fn(),
    onRemove = vi.fn().mockResolvedValue(undefined),
  } = {}
) => (
  <ThemeContextProvider themeOptions={pmmThemeOptions}>
    {wrapWithRouter(
      <StarredSection
        items={items}
        onReorder={onReorder}
        onRemove={onRemove}
        drawerOpen={drawerOpen}
      />
    )}
  </ThemeContextProvider>
);

const entryNames = () =>
  within(screen.getByRole('list', { name: 'Starred' }))
    .getAllByRole('link')
    .map((link) => link.textContent);

const startEditing = () =>
  fireEvent.click(
    screen.getByRole('button', { name: 'Edit starred dashboards' })
  );

const ROW_HEIGHT = 40;

// jsdom lays nothing out, so the entries' rows are stacked by hand.
const layOutRows = () =>
  vi
    .spyOn(Element.prototype, 'getBoundingClientRect')
    .mockImplementation(function (this: Element) {
      const index = Array.from(
        document.querySelectorAll('[data-item-id]')
      ).indexOf(this);
      const top = Math.max(index, 0) * ROW_HEIGHT;
      const height = index === -1 ? 0 : ROW_HEIGHT;

      return DOMRect.fromRect({ x: 0, y: top, width: 200, height });
    });

const drag = (id: string, x: number, y: number) => {
  fireEvent.pointerDown(screen.getByTestId(`navitem-${id}`), {
    isPrimary: true,
    button: 0,
    clientX: 10,
    clientY: 20,
  });
  // The first move past the threshold picks the row up, the next one moves it.
  fireEvent.pointerMove(document, { clientX: 10, clientY: 30 });
  fireEvent.pointerMove(document, { clientX: 10 + x, clientY: 20 + y });
};

describe('StarredSection', () => {
  it('lists the entries as links under a Starred heading', () => {
    render(section());

    expect(
      screen.getByTestId('navitem-section-starred-section')
    ).toHaveTextContent('Starred');
    expect(entryNames()).toEqual(['First', 'Second', 'Third']);
    expect(screen.getByRole('link', { name: 'First' })).not.toHaveAttribute(
      'aria-disabled'
    );
    expect(
      screen.queryByRole('button', { name: /^Reorder/ })
    ).not.toBeInTheDocument();
  });

  it('turns the entries into rows to reorder or remove, and back with the same button', () => {
    render(section());
    const toggle = screen.getByRole('button', {
      name: 'Edit starred dashboards',
    });

    fireEvent.click(toggle);

    expect(toggle).toHaveAccessibleName('Done editing');
    expect(screen.getAllByRole('button', { name: /^Reorder/ })).toHaveLength(3);
    expect(screen.getAllByRole('button', { name: /^Remove/ })).toHaveLength(3);
    expect(screen.getByTestId('navitem-first')).toHaveAttribute(
      'aria-disabled',
      'true'
    );

    fireEvent.click(toggle);

    expect(toggle).toHaveAccessibleName('Edit starred dashboards');
    expect(
      screen.queryByRole('button', { name: /^Reorder/ })
    ).not.toBeInTheDocument();
  });

  describe('dragged with the pointer', () => {
    // dnd-kit stops clicks for 50ms after a drop, which would eat the next
    // test's first click.
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => {
      vi.runOnlyPendingTimers();
      vi.useRealTimers();
      vi.restoreAllMocks();
    });

    it('moves an entry to where it is dropped, and announces it', () => {
      const onReorder = vi.fn();
      render(section(ITEMS, { onReorder }));
      startEditing();
      layOutRows();

      drag('first', 0, 50);
      fireEvent.pointerUp(document);

      expect(entryNames()).toEqual(['Second', 'First', 'Third']);
      expect(onReorder).toHaveBeenCalledWith(['second', 'first', 'third']);
      expect(
        screen.getByText('First moved to position 2 of 3.')
      ).toBeInTheDocument();
    });

    it('keeps the row upright and within the first and last rows', () => {
      render(section());
      startEditing();
      layOutRows();

      drag('first', 30, 500);

      expect(
        screen.getByTestId('navitem-first-list-item').style.transform
      ).toBe('translate3d(0px, 80px, 0)');

      fireEvent.pointerUp(document);

      expect(entryNames()).toEqual(['Second', 'Third', 'First']);
    });

    it('puts the row back on Escape, and keeps editing', () => {
      const onReorder = vi.fn();
      render(section(ITEMS, { onReorder }));
      startEditing();
      layOutRows();

      drag('first', 0, 50);
      fireEvent.keyDown(screen.getByRole('button', { name: 'Reorder First' }), {
        key: 'Escape',
        code: 'Escape',
      });
      fireEvent.pointerUp(document);

      expect(entryNames()).toEqual(['First', 'Second', 'Third']);
      expect(onReorder).not.toHaveBeenCalled();
      expect(
        screen.getByRole('button', { name: 'Done editing' })
      ).toBeInTheDocument();
    });

    it('does nothing while the section is not being edited', () => {
      const onReorder = vi.fn();
      render(section(ITEMS, { onReorder }));
      layOutRows();

      drag('first', 0, 50);
      fireEvent.pointerUp(document);

      expect(entryNames()).toEqual(['First', 'Second', 'Third']);
      expect(onReorder).not.toHaveBeenCalled();
    });
  });

  it('moves an entry with the arrow keys, keeping focus on it, and announces it', async () => {
    render(section());
    startEditing();
    const handle = screen.getByRole('button', { name: 'Reorder First' });

    fireEvent.keyDown(handle, { key: 'ArrowDown' });

    expect(entryNames()).toEqual(['Second', 'First', 'Third']);
    expect(
      screen.getByText('First moved to position 2 of 3.')
    ).toBeInTheDocument();
    await waitFor(() => expect(handle).toHaveFocus());
  });

  it('keeps an entry at either end from moving past it', () => {
    render(section());
    startEditing();

    fireEvent.keyDown(screen.getByRole('button', { name: 'Reorder First' }), {
      key: 'ArrowUp',
    });
    fireEvent.keyDown(screen.getByRole('button', { name: 'Reorder Third' }), {
      key: 'ArrowDown',
    });

    expect(entryNames()).toEqual(['First', 'Second', 'Third']);
  });

  it('moves an entry from the handle menu without dragging', async () => {
    render(section());
    startEditing();
    const handle = screen.getByRole('button', { name: 'Reorder Third' });

    fireEvent.click(handle);

    expect(screen.getByRole('menuitem', { name: 'Move down' })).toHaveAttribute(
      'aria-disabled',
      'true'
    );

    fireEvent.click(screen.getByRole('menuitem', { name: 'Move up' }));

    expect(entryNames()).toEqual(['First', 'Third', 'Second']);
    await waitFor(() => expect(handle).toHaveFocus());
  });

  it('explains a handle on hover, and hides that once it is pressed', async () => {
    render(section());
    startEditing();
    const handle = screen.getByRole('button', { name: 'Reorder First' });

    fireEvent.mouseOver(handle);

    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      'Drag or click to reorder'
    );

    fireEvent.pointerDown(handle);

    await waitFor(() =>
      expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
    );
  });

  it('stops editing on Escape and hands focus back to the button', () => {
    render(section());
    startEditing();

    fireEvent.keyDown(screen.getByRole('button', { name: 'Reorder Second' }), {
      key: 'Escape',
    });

    expect(
      screen.getByRole('button', { name: 'Edit starred dashboards' })
    ).toHaveFocus();
    expect(
      screen.queryByRole('button', { name: /^Reorder/ })
    ).not.toBeInTheDocument();
  });

  it('stops editing when the drawer collapses', () => {
    const { rerender } = render(section());
    startEditing();

    rerender(section(ITEMS, { drawerOpen: false }));
    rerender(section(ITEMS));

    expect(
      screen.getByRole('button', { name: 'Edit starred dashboards' })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^Reorder/ })
    ).not.toBeInTheDocument();
  });

  it('hands each move on to be saved, with the ids in their new order', () => {
    const onReorder = vi.fn();
    render(section(ITEMS, { onReorder }));
    startEditing();

    fireEvent.keyDown(screen.getByRole('button', { name: 'Reorder Third' }), {
      key: 'ArrowUp',
    });

    expect(onReorder).toHaveBeenCalledExactlyOnceWith([
      'first',
      'third',
      'second',
    ]);
  });

  it('takes the order that comes in over its own moves', async () => {
    const { rerender } = render(section());
    startEditing();
    const handle = screen.getByRole('button', { name: 'Reorder Third' });
    fireEvent.keyDown(handle, { key: 'ArrowUp' });
    await waitFor(() => expect(handle).toHaveFocus());

    rerender(section([FOURTH, ...ITEMS]));

    expect(entryNames()).toEqual(['Fourth', 'First', 'Second', 'Third']);
  });

  it('offers to remove a lone entry, with nothing to reorder', () => {
    render(section(ITEMS.slice(0, 1)));
    startEditing();

    expect(
      screen.getByRole('button', { name: 'Remove First from Starred' })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^Reorder/ })
    ).not.toBeInTheDocument();
  });

  it('hands a removed entry on by its id, and announces it', () => {
    const onRemove = vi.fn().mockResolvedValue(undefined);
    render(section(ITEMS, { onRemove }));
    startEditing();

    fireEvent.click(
      screen.getByRole('button', { name: 'Remove Second from Starred' })
    );

    expect(onRemove).toHaveBeenCalledExactlyOnceWith('second');
    expect(
      screen.getByText('Second removed from Starred.')
    ).toBeInTheDocument();
  });

  it('shows an error when removing an entry fails', async () => {
    render(
      section(ITEMS, { onRemove: vi.fn().mockRejectedValue(new Error('down')) })
    );
    startEditing();

    fireEvent.click(
      screen.getByRole('button', { name: 'Remove Second from Starred' })
    );

    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledExactlyOnceWith(
        'Failed to remove Second from Starred',
        { variant: 'error' }
      )
    );
  });

  it('moves the focus to the next remove button, or the one before at the end', async () => {
    const { rerender } = render(section());
    startEditing();

    fireEvent.click(
      screen.getByRole('button', { name: 'Remove Second from Starred' })
    );
    rerender(section([ITEMS[0], ITEMS[2]]));

    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Remove Third from Starred' })
      ).toHaveFocus()
    );

    fireEvent.click(
      screen.getByRole('button', { name: 'Remove Third from Starred' })
    );
    rerender(section([ITEMS[0]]));

    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Remove First from Starred' })
      ).toHaveFocus()
    );
  });

  it('moves the focus to the empty note once the last entry is removed', () => {
    const { rerender } = render(section(ITEMS.slice(0, 1)));
    startEditing();

    fireEvent.click(
      screen.getByRole('button', { name: 'Remove First from Starred' })
    );
    rerender(section([]));

    expect(screen.getByTestId('starred-empty-note')).toHaveFocus();
  });

  it('stops editing once the last entry is gone', () => {
    const { rerender } = render(section(ITEMS.slice(0, 1)));
    startEditing();

    rerender(section([]));
    rerender(section(ITEMS.slice(0, 1)));

    expect(
      screen.getByRole('button', { name: 'Edit starred dashboards' })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^Remove/ })
    ).not.toBeInTheDocument();
  });

  it('offers no editing in the collapsed rail', () => {
    render(section(ITEMS, { drawerOpen: false }));

    expect(
      screen.queryByRole('button', { name: 'Edit starred dashboards' })
    ).not.toBeInTheDocument();
  });

  it('says how to star a dashboard while there is none, and folds away in the rail', async () => {
    const { rerender } = render(section([]));

    expect(screen.getByTestId('starred-empty')).toHaveTextContent(
      'Click the star on a dashboard to add it here.'
    );
    expect(
      screen.queryByRole('button', { name: 'Edit starred dashboards' })
    ).not.toBeInTheDocument();

    rerender(section([], { drawerOpen: false }));

    // In the rail its heading would be a second divider.
    await waitFor(() =>
      expect(
        screen.queryByRole('list', { name: 'Starred' })
      ).not.toBeInTheDocument()
    );
    expect(screen.getByTestId('starred-section')).toHaveAttribute(
      'role',
      'none'
    );
  });
});
