import { render, screen, waitFor, within } from '@testing-library/react';
import { ThemeContextProvider, pmmThemeOptions } from '@percona/peak-ui';
import type { NavItem } from 'types/navigation.types';
import { wrapWithRouter } from 'utils/testUtils';
import StarredSection from './StarredSection';

const ITEMS: NavItem[] = [
  { id: 'first', text: 'First', url: '/first' },
  { id: 'second', text: 'Second', url: '/second' },
  { id: 'third', text: 'Third', url: '/third' },
];

const section = (items = ITEMS, drawerOpen = true) => (
  <ThemeContextProvider themeOptions={pmmThemeOptions}>
    {wrapWithRouter(<StarredSection items={items} drawerOpen={drawerOpen} />)}
  </ThemeContextProvider>
);

const entryNames = () =>
  within(screen.getByRole('list', { name: 'Starred' }))
    .getAllByRole('link')
    .map((link) => link.textContent);

describe('StarredSection', () => {
  it('lists the entries as links under a Starred heading', () => {
    render(section());

    expect(
      screen.getByTestId('navitem-section-starred-section')
    ).toHaveTextContent('Starred');
    expect(entryNames()).toEqual(['First', 'Second', 'Third']);
  });

  it('says how to star a dashboard while there is none, and folds away in the rail', async () => {
    const { rerender } = render(section([]));

    expect(screen.getByTestId('starred-empty')).toHaveTextContent(
      'Click the star on a dashboard to add it here.'
    );

    rerender(section([], false));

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
