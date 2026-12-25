import { render, screen } from '@testing-library/react';
import { useAuth } from '@pmm-extensions/api';
import { User } from 'types/user.types';
import { ExtensionsAuthProvider } from './ExtensionsAuthProvider';

const useUserMock = vi.fn();

vi.mock('contexts/user', () => ({
  useUser: () => useUserMock(),
}));

/** Surfaces the capability the PMM Extensions framework and plugins read. */
const Probe = () => {
  const { isAdmin, isEditor, canMutate } = useAuth();
  return (
    <div>
      <span data-testid="admin">{isAdmin ? 'yes' : 'no'}</span>
      <span data-testid="editor">{isEditor ? 'yes' : 'no'}</span>
      <span data-testid="can-mutate">{canMutate ? 'yes' : 'no'}</span>
    </div>
  );
};

const renderProbe = () =>
  render(
    <ExtensionsAuthProvider>
      <Probe />
    </ExtensionsAuthProvider>
  );

beforeEach(() => {
  useUserMock.mockReset();
});

describe('ExtensionsAuthProvider', () => {
  it('grants mutation to a PMM admin', () => {
    useUserMock.mockReturnValue({ user: { isPMMAdmin: true } as User });

    renderProbe();

    expect(screen.getByTestId('admin')).toHaveTextContent('yes');
    expect(screen.getByTestId('can-mutate')).toHaveTextContent('yes');
  });

  it('withholds mutation from a non-admin', () => {
    useUserMock.mockReturnValue({ user: { isPMMAdmin: false } as User });

    renderProbe();

    expect(screen.getByTestId('admin')).toHaveTextContent('no');
    expect(screen.getByTestId('can-mutate')).toHaveTextContent('no');
  });

  it('passes on whether the PMM user is an Editor, for advisor results', () => {
    useUserMock.mockReturnValue({
      user: { isPMMAdmin: false, isEditor: true } as User,
    });
    const { unmount } = renderProbe();
    expect(screen.getByTestId('editor')).toHaveTextContent('yes');
    expect(screen.getByTestId('can-mutate')).toHaveTextContent('no');
    unmount();

    useUserMock.mockReturnValue({ user: { isEditor: false } as User });
    renderProbe();
    expect(screen.getByTestId('editor')).toHaveTextContent('no');
  });

  it('counts a Grafana server admin as an Editor whatever their org role', () => {
    useUserMock.mockReturnValue({
      user: { isPMMAdmin: true, isEditor: false } as User,
    });

    renderProbe();

    expect(screen.getByTestId('editor')).toHaveTextContent('yes');
  });

  it('withholds mutation while the PMM user is still loading', () => {
    useUserMock.mockReturnValue({ user: undefined });

    renderProbe();

    expect(screen.getByTestId('can-mutate')).toHaveTextContent('no');
  });
});

describe('useAuth outside a provider', () => {
  it('resolves to a non-admin session rather than throwing', () => {
    render(<Probe />);

    expect(screen.getByTestId('admin')).toHaveTextContent('no');
    expect(screen.getByTestId('editor')).toHaveTextContent('no');
    expect(screen.getByTestId('can-mutate')).toHaveTextContent('no');
  });
});
