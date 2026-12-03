import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { addAlerting } from 'contexts/navigation/navigation.utils';
import { User } from 'types/user.types';
import { NavItem } from 'types/navigation.types';
import { NAV_QAN } from 'contexts/navigation/navigation.constants';
import { TourProvider } from './tour.provider';
import { useTour } from './tour.hooks';

const mocks = vi.hoisted(() => ({
  user: undefined as User | undefined,
  navAbove: [] as NavItem[],
  updateUserInfo: vi.fn(),
}));

vi.mock('contexts/user', () => ({
  useUser: () => ({ user: mocks.user }),
}));

vi.mock('contexts/settings', () => ({
  useSettings: () => ({ settings: {} }),
}));

vi.mock('contexts/navigation', () => ({
  useNavigation: () => ({
    navTree: [...mocks.navAbove, addAlerting(true, true, mocks.user)],
    navOpen: true,
    setNavOpen: vi.fn(),
  }),
}));

vi.mock('hooks/api/useUser', () => ({
  useUpdateUserInfo: () => ({ mutateAsync: mocks.updateUserInfo }),
}));

vi.mock('utils/dom.utils', () => ({
  waitForVisible: () => Promise.resolve(true),
}));

const renderAtAlerting = (user: User | undefined) => {
  mocks.user = user;

  return render(
    <MemoryRouter initialEntries={['/alerting/status']}>
      <TourProvider />
    </MemoryRouter>
  );
};

const ProductTourButton = () => {
  const { startTour } = useTour();

  return <button onClick={() => startTour('product')}>Start tour</button>;
};

// The menu entries of the product tour's first tip, with Analyze between them.
const MENU_ROWS: Record<string, [number, number]> = {
  'navitem-mongo-list-item': [100, 140],
  'navitem-system-list-item': [140, 180],
  'navitem-qan-list-item': [220, 260],
  'navitem-dashboards-list-item': [400, 440],
};

const renderProductTour = () => {
  mocks.user = TEST_USER_ADMIN;
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(
    function (this: Element) {
      const [top, bottom] = MENU_ROWS[
        (this as HTMLElement).dataset.testid ?? ''
      ] ?? [0, 0];

      return {
        top,
        bottom,
        left: 0,
        right: 256,
        height: bottom - top,
        width: 256,
      } as DOMRect;
    }
  );

  return render(
    <MemoryRouter initialEntries={['/help']}>
      <TourProvider>
        {Object.keys(MENU_ROWS).map((testId) => (
          <div key={testId} data-testid={testId} />
        ))}
        <ProductTourButton />
      </TourProvider>
    </MemoryRouter>
  );
};

describe('TourProvider', () => {
  beforeEach(() => {
    mocks.navAbove = [];
    mocks.updateUserInfo.mockReset();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('masks Analyze between the two highlights of the first product tip', async () => {
    renderProductTour();

    fireEvent.click(screen.getByText('Start tour'));

    expect(await screen.findByTestId('tour-highlight-gap')).toBeInTheDocument();

    fireEvent.click(screen.getByTestId('tour-next-step-button'));

    await waitFor(() =>
      expect(screen.queryByTestId('tour-highlight-gap')).not.toBeInTheDocument()
    );
  });

  it('ends the tour on Escape, so its masked gaps go and it can start again', async () => {
    mocks.updateUserInfo.mockResolvedValue({});
    renderProductTour();
    fireEvent.click(screen.getByText('Start tour'));
    await screen.findByTestId('tour-highlight-gap');

    fireEvent.keyDown(window, { key: 'Escape', keyCode: 27 });

    await waitFor(() =>
      expect(screen.queryByTestId('tour-highlight-gap')).not.toBeInTheDocument()
    );
    expect(mocks.updateUserInfo).toHaveBeenCalledWith({
      productTourCompleted: true,
    });

    fireEvent.click(screen.getByText('Start tour'));

    expect(await screen.findByTestId('tour-highlight-gap')).toBeInTheDocument();
  });

  it('moves between tips with the arrow keys', async () => {
    renderProductTour();
    fireEvent.click(screen.getByText('Start tour'));
    await screen.findByTestId('tour-highlight-gap');

    fireEvent.keyDown(window, { key: 'ArrowRight', keyCode: 39 });

    await waitFor(() =>
      expect(screen.queryByTestId('tour-highlight-gap')).not.toBeInTheDocument()
    );

    fireEvent.keyDown(window, { key: 'ArrowLeft', keyCode: 37 });

    expect(await screen.findByTestId('tour-highlight-gap')).toBeInTheDocument();
  });

  it('starts the alerting tour on an alerting page', async () => {
    renderAtAlerting(TEST_USER_ADMIN);

    expect(await screen.findByTestId('tour-step-title')).toHaveTextContent(
      'Alert rules'
    );
  });

  it('does not start the alerting tour for anonymous users', async () => {
    renderAtAlerting(undefined);

    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(screen.queryByTestId('tour-step-title')).not.toBeInTheDocument();
  });

  it('stays closed while the saved completion has not reached user info yet', async () => {
    mocks.updateUserInfo.mockResolvedValue({});
    renderAtAlerting(TEST_USER_ADMIN);

    fireEvent.click(await screen.findByTestId('tour-close-button'));

    await waitFor(() =>
      expect(screen.queryByTestId('tour-step-title')).not.toBeInTheDocument()
    );
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(screen.queryByTestId('tour-step-title')).not.toBeInTheDocument();
  });

  it('re-measures the highlight when the menu changes while open', async () => {
    const { rerender } = renderAtAlerting(TEST_USER_ADMIN);
    await screen.findByTestId('tour-step-title');
    const resize = vi.fn();
    window.addEventListener('resize', resize);

    mocks.navAbove = [NAV_QAN];
    rerender(
      <MemoryRouter initialEntries={['/alerting/status']}>
        <TourProvider />
      </MemoryRouter>
    );

    await waitFor(() => expect(resize).toHaveBeenCalled());
    window.removeEventListener('resize', resize);
  });

  it('closes the tour when saving completion fails', async () => {
    mocks.updateUserInfo.mockRejectedValue(new Error('401'));
    renderAtAlerting(TEST_USER_ADMIN);

    fireEvent.click(await screen.findByTestId('tour-close-button'));

    await waitFor(() =>
      expect(screen.queryByTestId('tour-step-title')).not.toBeInTheDocument()
    );
    expect(mocks.updateUserInfo).toHaveBeenCalledWith({
      alertingTourCompleted: true,
    });
  });
});
