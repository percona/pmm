import { act, render } from '@testing-library/react';
import { Outlet, RouterProvider, createMemoryRouter } from 'react-router-dom';
import { PageScroll } from './PageScroll';

const setup = () => {
  const router = createMemoryRouter(
    [
      {
        element: (
          <>
            <PageScroll />
            <Outlet />
          </>
        ),
        children: [
          { path: '/fleet', element: <div /> },
          { path: '/cluster', element: <div /> },
        ],
      },
    ],
    { initialEntries: ['/fleet'] }
  );
  render(<RouterProvider router={router} />);
  window.scrollY = 800;
  vi.mocked(window.scrollTo).mockClear();
  return router;
};

describe('PageScroll', () => {
  beforeEach(() => {
    vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
  });

  afterEach(() => {
    vi.restoreAllMocks();
    window.scrollY = 0;
  });

  it('opens a new page at the top', async () => {
    const router = setup();

    await act(() => router.navigate('/cluster'));

    expect(window.scrollTo).toHaveBeenLastCalledWith(0, 0);
  });

  it('keeps the position when only the query string changes', async () => {
    const router = setup();

    await act(() => router.navigate('/fleet?sort=name'));

    expect(window.scrollTo).toHaveBeenLastCalledWith(0, 800);
  });
});
