import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { wrapWithRouter } from 'utils/testUtils';
import SidebarNavItem from './SidebarNavItem';
import { NavItemProps } from './SidebarNavItem.types';
import { NavItem as NavTreeItem } from 'types/navigation.types';
import { collapseClasses } from '@mui/material/Collapse';
import { listItemTextClasses } from '@mui/material/ListItemText';
import { MemoryRouterProps } from 'react-router-dom';
import { ThemeContextProvider, pmmThemeOptions } from '@percona/peak-ui';
import { PreviewChip } from 'components/preview-chip';
import { NAV_INVENTORY } from 'contexts/navigation/navigation.constants';
import { PMM_INVENTORY_SERVICES_PATH } from 'lib/constants';

const TEST_NAV_TREE: NavTreeItem = {
  id: 'level-0',
  text: 'level-0',
  url: '/0',
  children: [
    {
      id: 'level-10',
      text: 'level-10',
      url: '/0/10',
    },
    {
      id: 'level-1',
      text: 'level-1',
      url: '/0/1',
      children: [
        {
          id: 'level-2',
          text: 'level-2',
          url: '/0/1/2',
        },
      ],
    },
  ],
};

const TEST_ALWAYS_VISIBLE_BADGE_ITEM: NavTreeItem = {
  id: 'always-badge',
  icon: 'pmm-rounded',
  text: 'always-badge',
  badge: <PreviewChip level="tech" />,
  badgeAlwaysVisible: true,
  children: [
    {
      id: 'always-badge-child',
      text: 'always-badge-child',
      url: '/always-badge/child',
    },
  ],
};

const TEST_LEAF_ITEM: NavTreeItem = {
  id: 'leaf',
  icon: 'pmm-rounded',
  text: 'leaf',
  url: '/leaf',
};

const getLabel = (item: NavTreeItem) =>
  screen
    .getByTestId(`navitem-${item.id}`)
    .querySelector(`.${listItemTextClasses.root}`)!;

const renderNavItem = ({
  props,
  routerProps,
  activeItem = {
    id: 'not-found',
    url: '/not-found',
  },
}: {
  props?: Partial<NavItemProps>;
  routerProps?: Partial<MemoryRouterProps>;
  activeItem?: NavTreeItem;
} = {}) =>
  render(
    <ThemeContextProvider themeOptions={pmmThemeOptions}>
      {wrapWithRouter(
        <SidebarNavItem
          activeItem={activeItem}
          item={TEST_NAV_TREE}
          drawerOpen={true}
          level={0}
          {...props}
        />,
        routerProps
      )}
    </ThemeContextProvider>
  );

describe('SidebarNavItem', () => {
  it('inner levels are closed by default', () => {
    renderNavItem();

    const level0Collapse = screen.queryByTestId('navitem-level-0-collapse');
    const level1Collapse = screen.queryByTestId('navitem-level-1-collapse');

    expect(level0Collapse).toHaveClass(collapseClasses.hidden);
    expect(level1Collapse).toHaveClass(collapseClasses.hidden);
  });

  it('opens level when item is clicked', async () => {
    renderNavItem();

    const level0 = screen.queryByTestId('navitem-level-0');
    const level0Collapse = screen.queryByTestId('navitem-level-0-collapse');
    const level1Collapse = screen.queryByTestId('navitem-level-1-collapse');

    fireEvent.click(level0!);

    expect(level0Collapse).not.toHaveClass(collapseClasses.hidden);
    expect(level1Collapse).toHaveClass(collapseClasses.hidden);
  });

  it('opens inner level when previous one are clicked', async () => {
    renderNavItem();

    const level0 = screen.queryByTestId('navitem-level-0');
    const level1 = screen.queryByTestId('navitem-level-1');

    const level0Collapse = screen.queryByTestId('navitem-level-0-collapse');
    const level1Collapse = screen.queryByTestId('navitem-level-1-collapse');

    fireEvent.click(level0!);

    fireEvent.click(level1!);

    expect(level0Collapse).not.toHaveClass(collapseClasses.hidden);
    expect(level1Collapse).not.toHaveClass(collapseClasses.hidden);
  });

  it('leaves the entries to the panel when sidebar is closed', () => {
    renderNavItem({
      props: {
        drawerOpen: false,
      },
    });

    expect(
      screen.queryByTestId('navitem-level-0-collapse')
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId('navitem-level-0'));

    expect(screen.getAllByTestId('navitem-level-10')).toHaveLength(1);
  });

  it.each([TEST_NAV_TREE, TEST_LEAF_ITEM])(
    'hides the $id label while the sidebar is closed',
    (item) => {
      renderNavItem({ props: { item, drawerOpen: false } });

      expect(getComputedStyle(getLabel(item)).opacity).toBe('0');
    }
  );

  it.each([TEST_NAV_TREE, TEST_LEAF_ITEM])(
    'shows the $id label while the sidebar is open',
    (item) => {
      renderNavItem({ props: { item } });

      expect(getComputedStyle(getLabel(item)).opacity).not.toBe('0');
    }
  );

  it('opens root if child is active', () => {
    renderNavItem({
      activeItem: TEST_NAV_TREE.children![0],
    });

    const level0Collapse = screen.queryByTestId('navitem-level-0-collapse');
    const level1Collapse = screen.queryByTestId('navitem-level-1-collapse');

    expect(level0Collapse).not.toHaveClass(collapseClasses.hidden);
    expect(level1Collapse).toHaveClass(collapseClasses.hidden);
  });

  it('opens root when a rebuilt copy of its child is active', () => {
    renderNavItem({
      activeItem: { id: 'level-10', text: 'level-10', url: '/0/10' },
    });

    expect(screen.getByTestId('navitem-level-0-collapse')).not.toHaveClass(
      collapseClasses.hidden
    );
  });

  it('opens root and parent when child is active', () => {
    renderNavItem({
      activeItem: TEST_NAV_TREE.children![1].children![0],
    });

    const level0Collapse = screen.queryByTestId('navitem-level-0-collapse');
    const level1Collapse = screen.queryByTestId('navitem-level-1-collapse');

    expect(level0Collapse).not.toHaveClass(collapseClasses.hidden);
    expect(level1Collapse).not.toHaveClass(collapseClasses.hidden);
  });

  it('links a collapsible item to its first child by default', () => {
    renderNavItem();

    expect(screen.getByTestId('navitem-level-0')).toHaveAttribute(
      'href',
      '/0/10'
    );
  });

  it('links a collapsible item to its new first child when its children change', () => {
    const tree = (item: NavTreeItem) => (
      <ThemeContextProvider themeOptions={pmmThemeOptions}>
        {wrapWithRouter(
          <SidebarNavItem
            activeItem={{ id: 'not-found', url: '/not-found' }}
            item={item}
            drawerOpen={true}
            level={0}
          />
        )}
      </ThemeContextProvider>
    );
    const { rerender } = render(tree(TEST_NAV_TREE));

    rerender(
      tree({
        ...TEST_NAV_TREE,
        children: [{ id: 'level-11', text: 'level-11', url: '/0/11' }],
      })
    );

    expect(screen.getByTestId('navitem-level-0')).toHaveAttribute(
      'href',
      '/0/11'
    );
  });

  it('links Inventory to the Services list', () => {
    renderNavItem({ props: { item: NAV_INVENTORY } });

    expect(screen.getByTestId('navitem-inventory')).toHaveAttribute(
      'href',
      PMM_INVENTORY_SERVICES_PATH
    );
  });

  it('renders badge if item has badge', () => {
    renderNavItem({
      props: {
        item: { id: 'with-badge', badge: { label: 'badge-label' } },
      },
    });

    const badge = screen.getByText('badge-label');
    expect(badge).toBeInTheDocument();
  });

  it('shows dot on root if children has a badge and is hidden', async () => {
    const item: NavTreeItem = {
      id: 'with-badge',
      icon: 'pmm-rounded',
      url: '/root',
      children: [
        {
          id: 'with-badge-child',
          url: '/root/child',
          badge: { label: 'badge-label' },
        },
      ],
    };
    const { container } = renderNavItem({
      activeItem: item,
      props: { item },
    });

    fireEvent.click(screen.getByTestId('navitem-with-badge-toggle'));

    expect(container.querySelector('.MuiBadge-dot')).toBeInTheDocument();
  });

  it('shows an always-visible badge on a collapsible item while the drawer is open', () => {
    renderNavItem({ props: { item: TEST_ALWAYS_VISIBLE_BADGE_ITEM } });

    expect(screen.getByText('Preview')).toBeInTheDocument();

    fireEvent.click(screen.getByTestId('navitem-always-badge-toggle'));

    expect(screen.getByTestId('navitem-always-badge-collapse')).not.toHaveClass(
      collapseClasses.hidden
    );
    expect(screen.getByText('Preview')).toBeInTheDocument();
  });

  it('renders neither an always-visible badge nor a dot when the drawer is closed', () => {
    const { container } = renderNavItem({
      props: { item: TEST_ALWAYS_VISIBLE_BADGE_ITEM, drawerOpen: false },
    });

    expect(screen.queryByText('Preview')).not.toBeInTheDocument();
    expect(container.querySelector('.MuiBadge-dot')).not.toBeInTheDocument();
  });

  it('leaves the badge of an entry out of the collapsed rail', () => {
    renderNavItem({
      props: {
        item: { ...TEST_LEAF_ITEM, badge: <PreviewChip level="tech" /> },
        drawerOpen: false,
      },
    });

    expect(screen.queryByText('Preview')).not.toBeInTheDocument();
  });

  it('renders text item if item has type "menu-text"', () => {
    renderNavItem({
      props: {
        item: {
          id: 'desc',
          type: 'menu-text',
          text: 'description',
          secondaryText: 'secondary text',
        },
      },
    });

    expect(screen.queryByTestId('navitem-desc-text-item')).toBeInTheDocument();
    expect(screen.getByText('description')).toBeInTheDocument();
    expect(screen.getByText('secondary text')).toBeInTheDocument();
  });

  it('links a group without a page to its first child', () => {
    renderNavItem({ props: { item: { ...TEST_NAV_TREE, url: undefined } } });

    expect(screen.getByTestId('navitem-level-0')).toHaveAttribute(
      'href',
      '/0/10'
    );
  });

  it('renders a quick action beside a leaf, outside its link', () => {
    renderNavItem({
      props: {
        item: {
          id: 'services',
          text: 'Services',
          url: '/services',
          action: { label: 'Add service', url: '/add' },
        },
      },
    });

    const action = screen.getByTestId('navitem-services-action');

    expect(action).toHaveAttribute('href', '/add');
    expect(action).toHaveAccessibleName('Add service');
    expect(screen.getByTestId('navitem-services')).not.toContainElement(action);
  });

  it('reports a click on the quick action', () => {
    const onClick = vi.fn();
    renderNavItem({
      props: {
        onClick,
        item: {
          id: 'services',
          text: 'Services',
          url: '/services',
          action: { label: 'Add service', url: '/add' },
        },
      },
    });

    fireEvent.click(screen.getByTestId('navitem-services-action'));

    expect(onClick).toHaveBeenCalled();
  });

  it('hides the quick action when the sidebar is collapsed', () => {
    renderNavItem({
      props: {
        drawerOpen: false,
        item: {
          id: 'services',
          text: 'Services',
          url: '/services',
          action: { label: 'Add service', url: '/add' },
        },
      },
    });

    expect(
      screen.queryByTestId('navitem-services-action')
    ).not.toBeInTheDocument();
  });

  it('renders a heading if item has type "menu-section"', () => {
    renderNavItem({
      props: {
        item: { id: 'browse', type: 'menu-section', text: 'Browse' },
      },
    });

    expect(screen.getByTestId('navitem-browse-section')).toBeInTheDocument();
    expect(screen.getByText('Browse')).toBeInTheDocument();
  });

  it('renders a section as a divider when the sidebar is collapsed', () => {
    renderNavItem({
      props: {
        item: { id: 'browse', type: 'menu-section', text: 'Browse' },
        drawerOpen: false,
      },
    });

    expect(screen.getByTestId('navitem-browse-divider')).toBeInTheDocument();
    expect(
      screen.getByText('Browse').closest('[aria-hidden="true"]')
    ).not.toBeNull();
  });

  describe.each<[string, NavTreeItem]>([
    [
      'a section heading',
      { id: 'browse', type: 'menu-section', text: 'Browse' },
    ],
    ['an entry', TEST_LEAF_ITEM],
  ])('with a trailing control on %s', (_, item) => {
    const trailingControl = <button type="button">Edit</button>;

    it('shows it while the drawer is open', () => {
      renderNavItem({ props: { item, trailingControl } });

      expect(screen.getByRole('button', { name: 'Edit' })).toBeInTheDocument();
    });

    it('leaves it out of the collapsed rail', () => {
      renderNavItem({ props: { item, trailingControl, drawerOpen: false } });

      expect(
        screen.queryByRole('button', { name: 'Edit' })
      ).not.toBeInTheDocument();
    });
  });

  it('keeps a disabled link from navigating or taking focus', () => {
    const onClick = vi.fn();
    renderNavItem({
      props: { item: TEST_LEAF_ITEM, disableLink: true, onClick },
    });
    const link = screen.getByTestId('navitem-leaf');

    expect(fireEvent.click(link)).toBe(false);
    expect(onClick).not.toHaveBeenCalled();
    expect(link).toHaveAttribute('aria-disabled', 'true');
    expect(link).toHaveAttribute('tabindex', '-1');
  });

  it('names the group toggle and reports whether the group is open', () => {
    renderNavItem();

    const toggle = screen.getByRole('button', { name: 'level-0 submenu' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(toggle).toHaveAttribute('aria-controls', 'navitem-level-0-children');

    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
  });

  it('keeps the toggle of a group inside a closed one out of reach', () => {
    renderNavItem();

    const nestedToggle = screen.getByTestId('navitem-level-1-toggle');

    expect(getComputedStyle(nestedToggle).visibility).toBe('hidden');

    fireEvent.click(screen.getByTestId('navitem-level-0-toggle'));

    expect(getComputedStyle(nestedToggle).visibility).toBe('visible');
  });

  it('leaves the selected state to an active child in view', () => {
    const child = TEST_NAV_TREE.children![0];
    renderNavItem({ activeItem: child });

    const group = screen.getByTestId('navitem-level-0');
    expect(screen.getByTestId('navitem-level-10')).toHaveClass('Mui-selected');
    expect(group).not.toHaveClass('Mui-selected');
    expect(group).not.toHaveAttribute('aria-current');
  });

  it('selects the group as the current section when its active child is hidden', () => {
    const child = TEST_NAV_TREE.children![0];
    renderNavItem({ activeItem: child, props: { drawerOpen: false } });

    const group = screen.getByTestId('navitem-level-0');
    expect(group).toHaveClass('Mui-selected');
    expect(group).toHaveAttribute('aria-current', 'true');
  });

  describe('in the collapsed rail', () => {
    it('opens a group in a panel beside it instead of following its link', () => {
      renderNavItem({ props: { drawerOpen: false } });
      const trigger = screen.getByTestId('navitem-level-0');

      expect(trigger).toHaveAttribute('role', 'button');
      expect(trigger).toHaveAttribute('aria-expanded', 'false');

      fireEvent.click(trigger);

      expect(trigger).toHaveAttribute('aria-expanded', 'true');
      const panel = screen.getByRole('navigation', { name: 'level-0' });
      expect(trigger).toHaveAttribute(
        'aria-controls',
        panel.closest('.MuiPopover-root')?.id
      );
      expect(
        within(panel).getByRole('link', { name: 'level-10' })
      ).toBeInTheDocument();
    });

    it('marks the current page in the panel', () => {
      const child = TEST_NAV_TREE.children![0];
      renderNavItem({ props: { drawerOpen: false }, activeItem: child });

      fireEvent.click(screen.getByTestId('navitem-level-0'));

      const panel = screen.getByRole('navigation', { name: 'level-0' });
      expect(within(panel).getByRole('link', { name: 'level-10' })).toHaveClass(
        'Mui-selected'
      );
    });

    it('opens on Space and closes on Escape', async () => {
      renderNavItem({ props: { drawerOpen: false } });
      const trigger = screen.getByTestId('navitem-level-0');

      fireEvent.keyDown(trigger, { key: ' ' });
      const panel = screen.getByRole('navigation', { name: 'level-0' });

      fireEvent.keyDown(panel, { key: 'Escape' });

      await waitFor(() =>
        expect(
          screen.queryByRole('navigation', { name: 'level-0' })
        ).not.toBeInTheDocument()
      );
      expect(trigger).toHaveAttribute('aria-expanded', 'false');
    });

    it('closes the panel when a quick action inside it is used', async () => {
      renderNavItem({
        props: {
          drawerOpen: false,
          item: {
            id: 'inventory',
            text: 'Inventory',
            children: [
              {
                id: 'services',
                text: 'Services',
                url: '/services',
                action: { label: 'Add service', url: '/add' },
              },
            ],
          },
        },
      });

      fireEvent.click(screen.getByTestId('navitem-inventory'));
      fireEvent.click(screen.getByTestId('navitem-services-action'));

      await waitFor(() =>
        expect(
          screen.queryByRole('navigation', { name: 'Inventory' })
        ).not.toBeInTheDocument()
      );
    });

    it('moves between entries with the arrow keys, Home and End', () => {
      renderNavItem({ props: { drawerOpen: false } });
      fireEvent.click(screen.getByTestId('navitem-level-0'));
      const panel = screen.getByRole('navigation', { name: 'level-0' });
      const first = within(panel).getByRole('link', { name: 'level-10' });
      const group = within(panel).getByRole('link', { name: 'level-1' });

      first.focus();
      fireEvent.keyDown(first, { key: 'ArrowDown' });
      expect(group).toHaveFocus();

      // What the closed group holds is skipped, so Down wraps round.
      fireEvent.keyDown(group, { key: 'ArrowDown' });
      expect(first).toHaveFocus();

      fireEvent.keyDown(first, { key: 'ArrowUp' });
      expect(group).toHaveFocus();

      fireEvent.keyDown(group, { key: 'Home' });
      expect(first).toHaveFocus();

      fireEvent.keyDown(first, { key: 'End' });
      expect(group).toHaveFocus();
    });

    it('moves on from the row of a focused action', () => {
      renderNavItem({ props: { drawerOpen: false } });
      fireEvent.click(screen.getByTestId('navitem-level-0'));
      const panel = screen.getByRole('navigation', { name: 'level-0' });
      const toggle = within(panel).getByRole('button', {
        name: 'level-1 submenu',
      });

      toggle.focus();
      fireEvent.keyDown(toggle, { key: 'ArrowUp' });

      expect(
        within(panel).getByRole('link', { name: 'level-10' })
      ).toHaveFocus();
    });

    it('keeps groups opening in place in the expanded sidebar', () => {
      renderNavItem();
      const group = screen.getByTestId('navitem-level-0');

      expect(group).not.toHaveAttribute('role');

      fireEvent.click(group);

      expect(
        screen.queryByRole('navigation', { name: 'level-0' })
      ).not.toBeInTheDocument();
      expect(screen.getByTestId('navitem-level-0-collapse')).not.toHaveClass(
        collapseClasses.hidden
      );
    });
  });
});
