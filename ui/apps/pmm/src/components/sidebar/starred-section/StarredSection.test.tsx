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

const ITEMS: NavItem[] = [
  { id: 'first', text: 'First', url: '/first' },
  { id: 'second', text: 'Second', url: '/second' },
  { id: 'third', text: 'Third', url: '/third' },
];

const FOURTH: NavItem = { id: 'fourth', text: 'Fourth', url: '/fourth' };

const section = (
  items = ITEMS,
  { drawerOpen = true, onReorder = vi.fn(), onRemove = vi.fn() } = {}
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
    const onRemove = vi.fn();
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
